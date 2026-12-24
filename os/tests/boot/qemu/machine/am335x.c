/*
 * SPDX-License-Identifier: GPL-2.0-or-later
 * SPDX-FileCopyrightText: 2026 SoundTap contributors
 *
 * TI AM335x (Sitara) machine: what the speaker's U-Boot needs to find its
 * board, read a slot from NAND and start Linux.
 *
 * The SoundTouch 10/20 is an AM3352 board. QEMU models no TI Sitara, so this
 * file does, block by block:
 *   - DDR at 0x80000000 (SPL normally brings it up; here it just exists)
 *   - OCMC SRAM at 0x40300000, where SPL lives
 *   - the four 16550 UARTs, ttyO0 and ttyO3 being the ones boards use
 *   - AM335x INTC and DMTIMER1/2, enough for kernel timer interrupts
 *   - the GPMC with the speaker's NAND chip on CS0, its prefetch engine and
 *     its BCH8 code, and the ELM that locates the errors BCH8 finds
 *   - the ADC, one fixed sample: the resistor that names an SCM board
 *   - the four GPIO banks, with Bose's keypad between GPIO1 and GPIO0
 *   - the USB0 wrapper around QEMU's MUSB core, with nothing plugged in
 *   - I2C, SPI, PRCM and the control module as fixed register values, and
 *     the RTC as plain storage
 * The rest of the L3/L4 window answers as an unimplemented device, so a
 * poke at anything not listed is absorbed instead of aborting.
 *
 * The environment says which speaker it is (slot_boot/machine.py sets all four):
 *   AM335X_NAND    the chip's file, page then OOB as `nanddump --oob` writes
 *                  it (patches/nand-image-mapped.patch); unset, an erased chip
 *   AM335X_ADC     the ADC's sample, 12 bits; unset, 0x800
 *   AM335X_MODULE  SCM for an SCM module; anything else, or unset, is an SM2
 *   AM335X_KEYS    the keys held down, one bit per key; unset, none
 *
 * A warm reset (PRM_RSTCTRL) restarts the machine with RAM and the RTC's scratch
 * registers kept, as on the chip: U-Boot's boot count lives in SCRATCH2. A power
 * cut is a new QEMU process on the same NAND file.
 */

#include "qemu/osdep.h"
#include "qemu/units.h"
#include "qapi/error.h"
#include "qemu/error-report.h"
#include "hw/boards.h"
#include "hw/arm/boot.h"
#include "hw/char/serial.h"
#include "hw/misc/unimp.h"
#include "hw/loader.h"
#include "hw/irq.h"
#include "hw/sysbus.h"
#include "sysemu/sysemu.h"
#include "sysemu/reset.h"
#include "sysemu/runstate.h"
#include "exec/address-spaces.h"
#include "qemu/timer.h"
#include "qom/object.h"
#include "target/arm/cpu.h"
#include "hw/block/flash.h"
#include "hw/usb/hcd-musb.h"
#include "sysemu/block-backend.h"

#define AM335X_DDR_BASE     0x80000000
#define AM335X_OCMC_BASE    0x40300000
#define AM335X_OCMC_SIZE    (64 * KiB)
#define AM335X_L4_BASE      0x44000000
#define AM335X_L4_SIZE      0x0C000000

#define AM335X_UART0_BASE   0x44E09000
#define AM335X_UART1_BASE   0x48022000
#define AM335X_UART2_BASE   0x48024000
#define AM335X_UART3_BASE   0x481A6000

#define AM335X_TIMER2_BASE  0x48040000
#define AM335X_TIMER1_BASE  0x44e31000
#define AM335X_TIMER_SIZE   0x1000
#define AM335X_INTC_BASE    0x48200000
#define AM335X_INTC_SIZE    0x1000
#define AM335X_INTC_IRQS    128
#define AM335X_TIMER1_IRQ   67
#define AM335X_TIMER2_IRQ   68
#define AM335X_ELM_IRQ      4

#define AM335X_GPIO0_BASE   0x44e07000
#define AM335X_GPIO1_BASE   0x4804c000
#define AM335X_GPIO2_BASE   0x481ac000
#define AM335X_GPIO3_BASE   0x481ae000
#define AM335X_GPIO_SIZE    0x1000
#define AM335X_USB0_BASE    0x47401000
#define AM335X_USB_SIZE     0x800

#define INTC_SIR_IRQ        0x40
#define INTC_SIR_FIQ        0x44
#define INTC_SYSSTATUS       0x14
#define INTC_MIR            0x84
#define INTC_MIR_CLEAR      0x88
#define INTC_MIR_SET        0x8c
#define INTC_PENDING_IRQ    0x98
#define INTC_PENDING_FIQ    0xa0
#define INTC_ILR            0x100

#define TIMER_IRQSTATUS_RAW 0x24
#define TIMER_IRQSTATUS     0x28
#define TIMER_IRQENABLE_SET 0x2c
#define TIMER_IRQENABLE_CLR 0x30
#define TIMER_TIDR          0x00
#define TIMER_TISTAT         0x14
#define TIMER_TCLR          0x38
#define TIMER_TCRR          0x3c
#define TIMER_TLDR          0x40
#define TIMER_OVF_IT_FLAG   0x2
#define AM335X_DMTIMER_TIDR 0x4fff0100

#define AM335X_TIMER1_HZ    24000000
#define AM335X_TIMER2_HZ    24000000

/* Micron MT29F2G08: 256 MiB, 2 KiB page, 128 KiB block, 64 B OOB. */
#define AM335X_NAND_MANF    0x2c
#define AM335X_NAND_CHIP    0xda

/* U-Boot proper links at 0x80800000 on OMAP2+ — the default when the image
 * carries no header to say otherwise. Bose's own build links at 0x80100000,
 * and says so in the uImage header its u-boot.img is wrapped in. */
#define AM335X_UBOOT_ADDR   0x80800000
#define UIMAGE_MAGIC        0x27051956
#define UIMAGE_HEADER       64

typedef struct AM335xINTC {
    SysBusDevice parent_obj;
    MemoryRegion iomem;
    qemu_irq irq;
    uint32_t level[AM335X_INTC_IRQS / 32];
    uint32_t mask[AM335X_INTC_IRQS / 32];
    uint32_t ilr[AM335X_INTC_IRQS];
} AM335xINTC;

#define TYPE_AM335X_INTC "am335x-intc"
OBJECT_DECLARE_SIMPLE_TYPE(AM335xINTC, AM335X_INTC)

static int am335x_intc_active(const AM335xINTC *i, bool fiq)
{
    int irq;

    for (irq = 0; irq < AM335X_INTC_IRQS; irq++) {
        uint32_t bit = 1u << (irq % 32);

        if ((i->level[irq / 32] & bit) && !(i->mask[irq / 32] & bit) &&
            !!(i->ilr[irq] & 1) == fiq) {
            return irq;
        }
    }
    return -1;
}

static void am335x_intc_update(AM335xINTC *i)
{
    qemu_set_irq(i->irq, am335x_intc_active(i, false) >= 0);
}

static void am335x_intc_set_irq(void *opaque, int n, int level)
{
    AM335xINTC *i = opaque;
    uint32_t bit = 1u << (n % 32);

    if (level) {
        i->level[n / 32] |= bit;
    } else {
        i->level[n / 32] &= ~bit;
    }
    am335x_intc_update(i);
}

static uint64_t am335x_intc_read(void *opaque, hwaddr off, unsigned size)
{
    AM335xINTC *i = opaque;
    int bank = off >= INTC_MIR ? (off - INTC_MIR) / 0x20 : -1;
    int irq;

    switch (off) {
    case INTC_SYSSTATUS:
        return 1;
    case INTC_SIR_IRQ:
        irq = am335x_intc_active(i, false);
        return irq < 0 ? 0x7f : irq;
    case INTC_SIR_FIQ:
        irq = am335x_intc_active(i, true);
        return irq < 0 ? 0x7f : irq;
    default:
        break;
    }
    if (bank >= 0 && bank < AM335X_INTC_IRQS / 32) {
        switch (off % 0x20) {
        case 0x04:
            return i->mask[bank];
        case 0x18:
            return i->level[bank] & ~i->mask[bank];
        default:
            break;
        }
    }
    if (off >= INTC_ILR && off < INTC_ILR + AM335X_INTC_IRQS * 4) {
        return i->ilr[(off - INTC_ILR) / 4];
    }
    return 0;
}

static void am335x_intc_write(void *opaque, hwaddr off, uint64_t val,
                              unsigned size)
{
    AM335xINTC *i = opaque;
    int bank = off >= INTC_MIR ? (off - INTC_MIR) / 0x20 : -1;

    if (bank >= 0 && bank < AM335X_INTC_IRQS / 32) {
        switch (off % 0x20) {
        case 0x08:
            i->mask[bank] &= ~(uint32_t)val;
            am335x_intc_update(i);
            return;
        case 0x0c:
            i->mask[bank] |= val;
            am335x_intc_update(i);
            return;
        default:
            break;
        }
    }
    if (off >= INTC_ILR && off < INTC_ILR + AM335X_INTC_IRQS * 4) {
        i->ilr[(off - INTC_ILR) / 4] = val & 0xfd;
        am335x_intc_update(i);
    }
}

static const MemoryRegionOps am335x_intc_ops = {
    .read = am335x_intc_read,
    .write = am335x_intc_write,
    .endianness = DEVICE_LITTLE_ENDIAN,
};

static void am335x_intc_init(Object *obj)
{
    AM335xINTC *i = AM335X_INTC(obj);

    memory_region_init_io(&i->iomem, obj, &am335x_intc_ops, i, "am335x-intc",
                          AM335X_INTC_SIZE);
    sysbus_init_mmio(SYS_BUS_DEVICE(obj), &i->iomem);
    sysbus_init_irq(SYS_BUS_DEVICE(obj), &i->irq);
    qdev_init_gpio_in(DEVICE(obj), am335x_intc_set_irq, AM335X_INTC_IRQS);
    memset(i->mask, 0xff, sizeof(i->mask));
}

static const TypeInfo am335x_intc_info = {
    .name = TYPE_AM335X_INTC,
    .parent = TYPE_SYS_BUS_DEVICE,
    .instance_size = sizeof(AM335xINTC),
    .instance_init = am335x_intc_init,
};

typedef struct AM335xTimer {
    SysBusDevice parent_obj;
    MemoryRegion iomem;
    qemu_irq irq;
    QEMUTimer *timer;
    uint32_t tclr;
    uint32_t tldr;
    uint32_t irqstatus;
    uint32_t irqenable;
    uint32_t hz;
    int64_t start_ns;
} AM335xTimer;

#define TYPE_AM335X_TIMER "am335x-timer"
OBJECT_DECLARE_SIMPLE_TYPE(AM335xTimer, AM335X_TIMER)

static uint32_t am335x_timer_hz(const AM335xTimer *t)
{
    if (t->tclr & (1 << 5)) {
        return t->hz / (2 << ((t->tclr >> 2) & 7));
    }
    return t->hz;
}

static void am335x_timer_update_irq(AM335xTimer *t)
{
    qemu_set_irq(t->irq, !!(t->irqstatus & t->irqenable & TIMER_OVF_IT_FLAG));
}

static void am335x_timer_schedule(AM335xTimer *t)
{
    uint64_t ticks = (uint64_t)UINT32_MAX + 1 - t->tldr;
    int64_t ns = muldiv64(ticks, 1000000000, am335x_timer_hz(t));

    timer_mod_ns(t->timer, qemu_clock_get_ns(QEMU_CLOCK_VIRTUAL) + ns);
}

static void am335x_timer_expire(void *opaque)
{
    AM335xTimer *t = opaque;

    t->irqstatus |= TIMER_OVF_IT_FLAG;
    am335x_timer_update_irq(t);
    if (t->tclr & 1) {
        t->start_ns = qemu_clock_get_ns(QEMU_CLOCK_VIRTUAL);
        if (t->tclr & 2) {
            am335x_timer_schedule(t);
        } else {
            t->tclr &= ~1;
        }
    }
}

static uint64_t am335x_timer_read(void *opaque, hwaddr off, unsigned size)
{
    AM335xTimer *t = opaque;

    switch (off) {
    case TIMER_TIDR:
        /* v2 selects the AM335x IRQSTATUS/IRQENABLE_SET register layout. */
        return AM335X_DMTIMER_TIDR;
    case TIMER_TISTAT:
        return 1;
    case TIMER_IRQSTATUS_RAW:
        return t->irqstatus;
    case TIMER_TCLR:
        return t->tclr;
    case TIMER_IRQSTATUS:
        return t->irqstatus;
    case TIMER_IRQENABLE_SET:
        return t->irqenable;
    case TIMER_TLDR:
        return t->tldr;
    case TIMER_TCRR: {
        /*
         * Free-running, whether or not ST was ever written. A real DMTIMER
         * only counts once started, but a bootloader that spins on this
         * register having set it up some other way — as the stock Bose one
         * does — would wait forever, and nothing here cares to see a counter
         * standing still.
         */
        int64_t ns = qemu_clock_get_ns(QEMU_CLOCK_VIRTUAL) - t->start_ns;

        return (uint32_t)(t->tldr + muldiv64(ns, am335x_timer_hz(t), 1000000000));
    }
    default:
        return 0;
    }
}

static void am335x_timer_write(void *opaque, hwaddr off, uint64_t val,
                               unsigned size)
{
    AM335xTimer *t = opaque;
    uint32_t old;

    switch (off) {
    case TIMER_IRQSTATUS:
        t->irqstatus &= ~(uint32_t)val;
        am335x_timer_update_irq(t);
        break;
    case TIMER_IRQENABLE_SET:
        t->irqenable |= val;
        am335x_timer_update_irq(t);
        break;
    case TIMER_IRQENABLE_CLR:
        t->irqenable &= ~(uint32_t)val;
        am335x_timer_update_irq(t);
        break;
    case TIMER_TCLR:
        old = t->tclr;
        t->tclr = val;
        if ((val & 1) && !(old & 1)) {
            t->start_ns = qemu_clock_get_ns(QEMU_CLOCK_VIRTUAL);
            am335x_timer_schedule(t);
        } else if (!(val & 1)) {
            timer_del(t->timer);
        } else {
            am335x_timer_schedule(t);
        }
        break;
    case TIMER_TLDR:
        t->tldr = val;
        break;
    case TIMER_TCRR:
        t->tldr = val;
        t->start_ns = qemu_clock_get_ns(QEMU_CLOCK_VIRTUAL);
        if (t->tclr & 1) {
            am335x_timer_schedule(t);
        }
        break;
    default:
        break;
    }
}

static const MemoryRegionOps am335x_timer_ops = {
    .read = am335x_timer_read,
    .write = am335x_timer_write,
    .endianness = DEVICE_LITTLE_ENDIAN,
};

static void am335x_timer_init(Object *obj)
{
    AM335xTimer *t = AM335X_TIMER(obj);

    memory_region_init_io(&t->iomem, obj, &am335x_timer_ops, t,
                          "am335x-timer", AM335X_TIMER_SIZE);
    sysbus_init_mmio(SYS_BUS_DEVICE(obj), &t->iomem);
    sysbus_init_irq(SYS_BUS_DEVICE(obj), &t->irq);
    t->timer = timer_new_ns(QEMU_CLOCK_VIRTUAL, am335x_timer_expire, t);
    t->hz = AM335X_TIMER2_HZ;
}

static const TypeInfo am335x_timer_info = {
    .name = TYPE_AM335X_TIMER,
    .parent = TYPE_SYS_BUS_DEVICE,
    .instance_size = sizeof(AM335xTimer),
    .instance_init = am335x_timer_init,
};

/*
 * GPMC, as far as a NAND chip select needs it.
 *
 * The interesting registers are three bytes wide in spirit: writing
 * CS0.nand_cmd latches a command, CS0.nand_adr an address byte, and
 * CS0.nand_dat moves data. CS0's window can also drain a synchronous 64-byte
 * read-prefetch FIFO and synchronous postwrites. DMA and prefetch IRQs are
 * not modelled.
 *
 * Two registers come up pre-set, because on hardware SPL configures the chip
 * select before U-Boot proper looks at it, and this machine has no SPL:
 * CONFIG1 says "this chip select is NAND", which is how the driver finds it,
 * and CONFIG7 maps it at 0x08000000.
 *
 * BCH8 uses GF(2^13), t=8 and primitive polynomial 0x201b.  GPMC's raw
 * 104-bit remainder is exposed here: 512 data bytes yield ECC for writes;
 * appending its 13 ECC bytes yields zero for a clean read.  This is format
 * compatible with NAND dumped from hardware using the stock BCH8/ELM driver.
 */
#define GPMC_BASE           0x50000000
#define GPMC_SIZE           0x1000
#define GPMC_REVISION       0x00
#define GPMC_SYSCONFIG      0x10
#define GPMC_SYSSTATUS      0x14
#define GPMC_SYSSTATUS_RESETDONE 0x1
#define GPMC_STATUS         0x54
#define GPMC_STATUS_WAIT0   (1 << 8)
#define GPMC_CS0            0x60
#define GPMC_CS_CONFIG1     (GPMC_CS0 + 0x00)
#define GPMC_CS_CONFIG7     (GPMC_CS0 + 0x18)
#define GPMC_CS_NAND_CMD    (GPMC_CS0 + 0x1c)
#define GPMC_CS_NAND_ADR    (GPMC_CS0 + 0x20)
#define GPMC_CS_NAND_DAT    (GPMC_CS0 + 0x24)
#define GPMC_PREFETCH_CONFIG1 0x1e0
#define GPMC_PREFETCH_CONFIG2 0x1e4
#define GPMC_PREFETCH_CONTROL 0x1ec
#define GPMC_PREFETCH_STATUS  0x1f0
#define GPMC_PREFETCH_ENABLE  0x80

/*
 * The chip select's own window. Commands and addresses go through the GPMC
 * registers above, but the data phase is a plain access to the window the
 * chip select is mapped at — that is what the driver uses as IO_ADDR_R/W.
 */
#define GPMC_CS0_WINDOW     0x08000000
#define GPMC_CS0_WINDOW_SZ  (16 * MiB)

#define GPMC_ECC_CONFIG     0x1f4
#define GPMC_ECC_CONTROL    0x1f8
#define GPMC_ECC_SIZE_CFG   0x1fc
#define GPMC_BCH_RESULT0    0x240       /* sector 0; 4 words, then per sector */
#define GPMC_BCH_RESULT_END 0x2bf

#define ECC_CONFIG_ENABLE   0x1
#define ECC_CONTROL_CLEAR   0x100

#define BCH8_DATA_BYTES     512
#define BCH8_ECC_BYTES      13

#define GPMC_CONFIG1_NAND   0x800       /* bits 11:10 = 0b10 */
#define GPMC_CONFIG7_NAND   0x00000f48  /* CSVALID, 16 MiB at 0x08000000 */

typedef struct AM335xGPMC {
    SysBusDevice parent_obj;
    MemoryRegion iomem;
    MemoryRegion window;
    DeviceState *nand;
    bool ecc_on;
    uint8_t ecc[8][BCH8_ECC_BYTES]; /* Independent 104-bit remainders, MSB first */
    unsigned int ecc_bytes;
    unsigned ecc_nibbles;
    unsigned ecc_pointer;
    uint8_t fifo[64];
    unsigned fifo_count;
    unsigned prefetch_count;
    bool prefetch_running;
    uint32_t regs[GPMC_SIZE / 4];
} AM335xGPMC;

#define TYPE_AM335X_GPMC "am335x-gpmc"
OBJECT_DECLARE_SIMPLE_TYPE(AM335xGPMC, AM335X_GPMC)

/* BCH(8191, 8087), generator polynomial for m=13, t=8, p(x)=0x201b. */
static const uint8_t bch8_generator[BCH8_ECC_BYTES] = {
    0x15, 0xf9, 0x14, 0xe0, 0x7b, 0x0c, 0x13,
    0x87, 0x41, 0xc5, 0xc4, 0xfb, 0x23,
};

static uint8_t bch8_table[16][BCH8_ECC_BYTES];

static void gpmc_ecc_init_table(void)
{
    unsigned value;

    for (value = 0; value < ARRAY_SIZE(bch8_table); value++) {
        uint8_t *e = bch8_table[value];
        int bit, i;

        e[0] = value << 4;
        for (bit = 0; bit < 4; bit++) {
            bool feedback = e[0] >> 7;

            for (i = 0; i < BCH8_ECC_BYTES - 1; i++) {
                e[i] = (e[i] << 1) | (e[i + 1] >> 7);
            }
            e[BCH8_ECC_BYTES - 1] <<= 1;
            if (feedback) {
                for (i = 0; i < BCH8_ECC_BYTES; i++) {
                    e[i] ^= bch8_generator[i];
                }
            }
        }
    }
}

/* SPRUH73Q 7.1.2.3.12.3.2: routing is in nibbles, high nibble first.
 * Return a BCH bank, -1 for an unprotected section, -2 past the sequence.
 * The NAND command/address ports never call this path: seeking over a marker
 * therefore does not insert that marker into the ECC byte stream.
 */
static int gpmc_ecc_bank(AM335xGPMC *g, unsigned pos)
{
    uint32_t cfg = g->regs[GPMC_ECC_CONFIG / 4];
    uint32_t sizes = g->regs[GPMC_ECC_SIZE_CFG / 4];
    unsigned sectors = ((cfg >> 4) & 7) + 1;
    unsigned mode = (cfg >> 8) & 15;
    unsigned a = (sizes >> 12) & 255;
    unsigned b = (sizes >> 22) & 255;
    unsigned pad = mode >= 8;
    unsigned bank, slot;

    if (mode == 0) {
        return pos < a ? (int)g->ecc_pointer - 1 :
               pos < a + b ? -1 : -2;
    }
    if (mode > 11) {
        return -2; /* Reserved mode, not an invented BCH8 calculation. */
    }
    if (pos < sectors * 1024) {
        return pos / 1024;
    }
    pos -= sectors * 1024;
    switch (mode) {
    case 1:
    case 2:
    case 10:
        slot = a + b + (mode == 10);
        if (!slot || pos >= sectors * slot) {
            return -2;
        }
        bank = pos / slot;
        pos %= slot;
        return (mode == 2 ? pos >= a : pos < a) ? (int)bank : -1;
    case 3:
    case 4:
    case 7:
    case 8:
    case 9:
        if (pos < a) {
            return mode == 4 || mode == 9 ? -1 : 0;
        }
        pos -= a;
        slot = b + pad;
        if (!slot || pos >= sectors * slot) {
            return -2;
        }
        return mode == 7 || pos % slot < pad ? -1 : (int)(pos / slot);
    case 5:
    case 6:
    case 11:
        if (pos < sectors * a) {
            return pos / a;
        }
        pos -= sectors * a;
        slot = b + (mode == 11);
        if (!slot || pos >= sectors * slot) {
            return -2;
        }
        return mode == 6 || pos % slot < (mode == 11) ?
               -1 : (int)(pos / slot);
    default:
        return -2;
    }
}

static void gpmc_ecc_byte(AM335xGPMC *g, uint8_t b)
{
    uint32_t cfg = g->regs[GPMC_ECC_CONFIG / 4];
    int half;

    /* This machine supplies CS0 8-bit NAND. Other algorithms and 16-column
     * ECC are not implemented; never mislabel their data as BCH8 results.
     */
    if (!g->ecc_on || (cfg & 0x1308e) != 0x11000 ||
        !g->ecc_pointer || g->ecc_pointer > 8 ||
        gpmc_ecc_bank(g, g->ecc_nibbles) == -2) {
        return;
    }
    g->ecc_bytes++;
    for (half = 1; half >= 0; half--) {
        int bank = gpmc_ecc_bank(g, g->ecc_nibbles);
        uint8_t *e;
        const uint8_t *t;
        unsigned i;

        if (bank == -2) {
            break;
        }
        g->ecc_nibbles++;
        if (bank < 0) {
            continue;
        }
        e = g->ecc[bank];
        t = bch8_table[(e[0] >> 4) ^ ((b >> (half * 4)) & 15)];
        for (i = 0; i < BCH8_ECC_BYTES - 1; i++) {
            e[i] = (e[i] << 4) ^ (e[i + 1] >> 4) ^ t[i];
        }
        e[BCH8_ECC_BYTES - 1] = (e[BCH8_ECC_BYTES - 1] << 4) ^ t[BCH8_ECC_BYTES - 1];
    }
}

/* The driver reads the state back as four words: the low three hold bits
 * 95..0, the fourth holds bits 103..96 in its lowest byte. */
static uint32_t gpmc_ecc_result(AM335xGPMC *g, int word)
{
    const uint8_t *e = g->ecc[word / 4];
    int i;
    uint32_t val = 0;

    word %= 4;
    if (word == 3) {
        return e[0];
    }
    for (i = 0; i < 4; i++) {
        val = (val << 8) | e[1 + (2 - word) * 4 + i];
    }
    return val;
}

static void gpmc_pins(AM335xGPMC *g, bool cle, bool ale)
{
    /* ce is active low, wp high means writes are allowed. */
    nand_setpins(g->nand, cle, ale, 0, 1, 0);
}

/* Register layout and synchronous FIFO behaviour follow QEMU v8.2.0
 * hw/misc/omap_gpmc.c. Only CS0 8-bit NAND is supported, without DMA/IRQ.
 * Postwrites drain synchronously to NAND: fifo_count then denotes free space.
 */
static bool gpmc_prefetch_cs0(AM335xGPMC *g)
{
    uint32_t cfg = g->regs[GPMC_PREFETCH_CONFIG1 / 4];

    return (cfg & GPMC_PREFETCH_ENABLE) && !((cfg >> 24) & 7);
}

static void gpmc_prefetch_fill(AM335xGPMC *g)
{
    unsigned threshold = (g->regs[GPMC_PREFETCH_CONFIG1 / 4] >> 8) & 0x7f;

    if (!g->prefetch_running || !gpmc_prefetch_cs0(g) || !g->nand ||
        (g->regs[GPMC_PREFETCH_CONFIG1 / 4] & 1) ||
        (g->fifo_count && sizeof(g->fifo) - g->fifo_count < threshold)) {
        return;
    }
    gpmc_pins(g, false, false);
    while (g->fifo_count < sizeof(g->fifo) && g->prefetch_count) {
        uint8_t b = nand_getio(g->nand) & 0xff;

        gpmc_ecc_byte(g, b);
        g->fifo[g->fifo_count++] = b;
        g->prefetch_count--;
    }
    if (!g->prefetch_count) {
        g->prefetch_running = false;
    }
}

static uint64_t am335x_gpmc_read(void *opaque, hwaddr off, unsigned size)
{
    AM335xGPMC *g = opaque;
    uint64_t val = 0;
    unsigned i;

    switch (off) {
    case GPMC_PREFETCH_CONTROL:
        return g->prefetch_running;
    case GPMC_PREFETCH_STATUS:
        return (g->fifo_count << 24) | g->prefetch_count |
            ((g->fifo_count >=
              ((g->regs[GPMC_PREFETCH_CONFIG1 / 4] >> 8) & 0x7f)) << 16);
    case GPMC_SYSSTATUS:
        /* ti-sysc and omap-gpmc wait for reset completion before NAND probe. */
        return GPMC_SYSSTATUS_RESETDONE;
    case GPMC_STATUS:
        return GPMC_STATUS_WAIT0;   /* the chip is never busy here */
    case GPMC_CS_NAND_DAT:
        if (!g->nand) {
            return 0;
        }
        gpmc_pins(g, false, false);
        for (i = 0; i < size; i++) {
            uint8_t b = nand_getio(g->nand) & 0xff;

            gpmc_ecc_byte(g, b);
            val |= (uint64_t)b << (i * 8);
        }
        return val;
    default:
        if (off >= GPMC_BCH_RESULT0 && off <= GPMC_BCH_RESULT_END) {
            return gpmc_ecc_result(g, (off - GPMC_BCH_RESULT0) / 4);
        }
        return g->regs[off / 4];
    }
}

static void am335x_gpmc_write(void *opaque, hwaddr off, uint64_t val,
                              unsigned size)
{
    AM335xGPMC *g = opaque;
    unsigned i;

    switch (off) {
    case GPMC_PREFETCH_CONFIG1:
        if (!g->prefetch_running) {
            g->regs[off / 4] = val & 0x7f8f7fbf;
        }
        return;
    case GPMC_PREFETCH_CONFIG2:
        if (!g->prefetch_running) {
            g->regs[off / 4] = val & 0x3fff;
        }
        return;
    case GPMC_PREFETCH_CONTROL:
        if (g->prefetch_running != (val & 1)) {
            g->prefetch_running = val & 1;
            if (g->prefetch_running) {
                g->prefetch_count = g->regs[GPMC_PREFETCH_CONFIG2 / 4];
                g->fifo_count = 0;
                if (g->regs[GPMC_PREFETCH_CONFIG1 / 4] & 1) {
                    if (gpmc_prefetch_cs0(g) && g->nand) {
                        g->fifo_count = sizeof(g->fifo);
                        if (!g->prefetch_count) {
                            g->prefetch_running = false;
                        }
                    }
                } else {
                    gpmc_prefetch_fill(g);
                }
            } else {
                /* Stop fetches; already buffered bytes can still be drained. */
                g->prefetch_count = 0;
            }
        }
        return;
    case GPMC_PREFETCH_STATUS:
        return;
    case GPMC_SYSCONFIG:
        g->regs[off / 4] = val;
        return;
    case GPMC_CS_NAND_CMD:
    case GPMC_CS_NAND_ADR:
    case GPMC_CS_NAND_DAT:
        if (!g->nand) {
            return;
        }
        gpmc_pins(g, off == GPMC_CS_NAND_CMD, off == GPMC_CS_NAND_ADR);
        for (i = 0; i < size; i++) {
            uint8_t b = (val >> (i * 8)) & 0xff;

            if (off == GPMC_CS_NAND_DAT) {
                gpmc_ecc_byte(g, b);
            }
            nand_setio(g->nand, b);
        }
        return;
    case GPMC_ECC_CONFIG:
        g->ecc_on = val & ECC_CONFIG_ENABLE;
        g->regs[off / 4] = val & 0x13fff;
        return;
    case GPMC_ECC_CONTROL:
        if (val & ECC_CONTROL_CLEAR) {
            memset(g->ecc, 0, sizeof(g->ecc));
            g->ecc_bytes = 0;
        }
        g->ecc_nibbles = 0;
        g->ecc_pointer = val & 15;
        if (!g->ecc_pointer || g->ecc_pointer > 9) {
            g->ecc_on = false;
            g->regs[GPMC_ECC_CONFIG / 4] &= ~ECC_CONFIG_ENABLE;
        }
        g->regs[off / 4] = val & 15; /* ECCCLEAR is nonpersistent. */
        return;
    case GPMC_ECC_SIZE_CFG:
        g->regs[off / 4] = val & 0x3fcff1ff;
        return;
    default:
        g->regs[off / 4] = val;
        return;
    }
}

static uint64_t am335x_nand_window_read(void *opaque, hwaddr off, unsigned size)
{
    AM335xGPMC *g = opaque;
    uint64_t val = 0;
    unsigned i;

    if (gpmc_prefetch_cs0(g)) {
        if (g->regs[GPMC_PREFETCH_CONFIG1 / 4] & 1) {
            return 0; /* Write-mode FIFO space is not readable data. */
        }
        for (i = 0; i < size; i++) {
            if (!g->fifo_count) {
                break; /* Empty FIFO never reads past the configured transfer. */
            }
            val |= (uint64_t)g->fifo[0] << (i * 8);
            g->fifo_count--;
            memmove(g->fifo, g->fifo + 1, g->fifo_count);
            gpmc_prefetch_fill(g);
        }
        return val;
    }
    if (!g->nand) {
        return 0;
    }
    gpmc_pins(g, false, false);
    for (i = 0; i < size; i++) {
        uint8_t b = nand_getio(g->nand) & 0xff;

        gpmc_ecc_byte(g, b);
        val |= (uint64_t)b << (i * 8);
    }
    return val;
}

static void am335x_nand_window_write(void *opaque, hwaddr off, uint64_t val,
                                     unsigned size)
{
    AM335xGPMC *g = opaque;
    unsigned i;

    if (!g->nand) {
        return;
    }
    if (gpmc_prefetch_cs0(g)) {
        if (!(g->regs[GPMC_PREFETCH_CONFIG1 / 4] & 1) ||
            !g->prefetch_running) {
            return;
        }
        /* 8-bit NAND accepts each byte immediately, as in upstream QEMU.
         * Clamp multi-byte accesses at terminal count; ECC sees real writes.
         */
        if (size > g->prefetch_count) {
            size = g->prefetch_count;
        }
        g->prefetch_count -= size;
        if (!g->prefetch_count) {
            g->prefetch_running = false;
        }
    }
    gpmc_pins(g, false, false);
    for (i = 0; i < size; i++) {
        uint8_t b = (val >> (i * 8)) & 0xff;

        gpmc_ecc_byte(g, b);
        nand_setio(g->nand, b);
    }
}

static const MemoryRegionOps am335x_nand_window_ops = {
    .read = am335x_nand_window_read,
    .write = am335x_nand_window_write,
    .endianness = DEVICE_LITTLE_ENDIAN,
    .valid.min_access_size = 1,
    .valid.max_access_size = 4,
};

static const MemoryRegionOps am335x_gpmc_ops = {
    .read = am335x_gpmc_read,
    .write = am335x_gpmc_write,
    .endianness = DEVICE_LITTLE_ENDIAN,
    .valid.min_access_size = 1,
    .valid.max_access_size = 4,
};

static void am335x_gpmc_init(Object *obj)
{
    AM335xGPMC *g = AM335X_GPMC(obj);

    g->regs[GPMC_REVISION / 4] = 0x00000060; /* AM335x GPMC revision 6.0 */
    g->regs[GPMC_PREFETCH_CONFIG1 / 4] = 0x4000;
    gpmc_ecc_init_table();
    memory_region_init_io(&g->iomem, obj, &am335x_gpmc_ops, g, "am335x-gpmc",
                          GPMC_SIZE);
    sysbus_init_mmio(SYS_BUS_DEVICE(obj), &g->iomem);
    memory_region_init_io(&g->window, obj, &am335x_nand_window_ops, g,
                          "am335x-nand-window", GPMC_CS0_WINDOW_SZ);
    sysbus_init_mmio(SYS_BUS_DEVICE(obj), &g->window);
    g->regs[GPMC_CS_CONFIG1 / 4] = GPMC_CONFIG1_NAND;
    g->regs[GPMC_CS_CONFIG7 / 4] = GPMC_CONFIG7_NAND;
}

static const TypeInfo am335x_gpmc_info = {
    .name = TYPE_AM335X_GPMC,
    .parent = TYPE_SYS_BUS_DEVICE,
    .instance_size = sizeof(AM335xGPMC),
    .instance_init = am335x_gpmc_init,
};

/*
 * ELM — the block that turns a BCH syndrome into error positions.
 *
 * A zero syndrome is a clean sector.  Nonzero syndrome is reported
 * uncorrectable: enough for stock U-Boot to read real clean dumps safely,
 * without inventing error locations for a damaged page.  A write to syndrome
 * fragment 6 with valid starts a run. Each of eight vectors has a completion
 * bit; page completion waits for all vectors selected by PAGE_CTRL.
 */
#define ELM_BASE                0x48080000
#define ELM_SIZE                0x1000
#define ELM_SYSSTATUS           0x014
#define ELM_IRQSTATUS           0x018
#define ELM_IRQENABLE           0x01c
#define ELM_PAGE_CTRL           0x080
#define ELM_SYNDROME_FRAGMENT_6 0x418
#define ELM_LOCATION_STATUS     0x800

#define ELM_RESETDONE           0x1
#define ELM_SYNDROME_VALID      0x00010000
#define ELM_ECC_CORRECTABLE     0x100

typedef struct AM335xELM {
    SysBusDevice parent_obj;
    MemoryRegion iomem;
    qemu_irq irq;
    uint32_t irqstatus;
    uint32_t regs[ELM_SIZE / 4];
} AM335xELM;

#define TYPE_AM335X_ELM "am335x-elm"
OBJECT_DECLARE_SIMPLE_TYPE(AM335xELM, AM335X_ELM)

static uint64_t am335x_elm_read(void *opaque, hwaddr off, unsigned size)
{
    AM335xELM *e = opaque;

    switch (off) {
    case ELM_SYSSTATUS:
        return ELM_RESETDONE;
    case ELM_IRQSTATUS:
        return e->irqstatus;
    default:
        return e->regs[off / 4];
    }
}

static void am335x_elm_update_irq(AM335xELM *e)
{
    qemu_set_irq(e->irq, !!(e->irqstatus & e->regs[ELM_IRQENABLE / 4]));
}

static void am335x_elm_write(void *opaque, hwaddr off, uint64_t val,
                             unsigned size)
{
    AM335xELM *e = opaque;

    switch (off) {
    case ELM_IRQSTATUS:
        e->irqstatus &= ~(uint32_t)val;     /* write one to clear */
        am335x_elm_update_irq(e);
        return;
    case ELM_IRQENABLE:
        e->regs[off / 4] = val & 0x1ff;
        am335x_elm_update_irq(e);
        return;
    case ELM_PAGE_CTRL:
        e->regs[off / 4] = val & 0xff;
        return;
    default:
        break;
    }
    if (off >= ELM_SYNDROME_FRAGMENT_6 &&
        off <= ELM_SYNDROME_FRAGMENT_6 + 7 * 0x40 &&
        (off - ELM_SYNDROME_FRAGMENT_6) % 0x40 == 0) {
        if (val & ELM_SYNDROME_VALID) {
            unsigned int vector = (off - ELM_SYNDROME_FRAGMENT_6) / 0x40;
            unsigned int status = (ELM_LOCATION_STATUS + vector * 0x100) / 4;
            unsigned int i;
            uint32_t page = e->regs[ELM_PAGE_CTRL / 4];

            e->regs[status] = ELM_ECC_CORRECTABLE;
            /* BCH8 syndrome has 104 bits: fragments 0..2 plus byte 0 of 3. */
            for (i = 0; i < BCH8_ECC_BYTES; i++) {
                if ((e->regs[(0x400 + vector * 0x40) / 4 + i / 4] >>
                     ((i % 4) * 8)) & 0xff) {
                    e->regs[status] = 0;
                    break;
                }
            }
            e->irqstatus |= 1u << vector;
            /* TRM 7.4.3.6: all selected polynomials must have completed. */
            if (page && (e->irqstatus & page) == page) {
                e->irqstatus |= 0x100;
            }
            val &= ~ELM_SYNDROME_VALID;
            am335x_elm_update_irq(e);
        }
    }
    e->regs[off / 4] = val;
}

static const MemoryRegionOps am335x_elm_ops = {
    .read = am335x_elm_read,
    .write = am335x_elm_write,
    .endianness = DEVICE_LITTLE_ENDIAN,
};

static void am335x_elm_init(Object *obj)
{
    AM335xELM *e = AM335X_ELM(obj);

    memory_region_init_io(&e->iomem, obj, &am335x_elm_ops, e, "am335x-elm",
                          ELM_SIZE);
    sysbus_init_mmio(SYS_BUS_DEVICE(obj), &e->iomem);
    sysbus_init_irq(SYS_BUS_DEVICE(obj), &e->irq);
}

static const TypeInfo am335x_elm_info = {
    .name = TYPE_AM335X_ELM,
    .parent = TYPE_SYS_BUS_DEVICE,
    .instance_size = sizeof(AM335xELM),
    .instance_init = am335x_elm_init,
};

/*
 * ADC. The Bose bootloader reads an analogue board ID through it: it enables a
 * set of steps, waits for the FIFO to fill, then drains it looking for the
 * channel it wants. Both halves matter — a count that never rises hangs the
 * wait, and a count that never falls hangs the drain.
 *
 * So the FIFO holds one sample per enabled step, each tagged with that step's
 * number where the driver looks for it, and each read takes one out. The value
 * they all carry is AM335X_ADC=<raw>, which is what decides the board this
 * firmware thinks it is running on.
 */
#define ADC_BASE            0x44e0d000
#define ADC_SIZE            0x1000
#define ADC_STEPENABLE      0x054
#define ADC_FIFO0COUNT      0x0e4
#define ADC_FIFO1COUNT      0x0f0
#define ADC_FIFO0DATA       0x100
#define ADC_FIFO1DATA       0x200
#define ADC_STEPS           16

typedef struct AM335xADC {
    SysBusDevice parent_obj;
    MemoryRegion iomem;
    uint32_t sample;
    uint32_t queued;            /* bitmap of steps still to be read out */
    uint32_t regs[ADC_SIZE / 4];
} AM335xADC;

#define TYPE_AM335X_ADC "am335x-adc"
OBJECT_DECLARE_SIMPLE_TYPE(AM335xADC, AM335X_ADC)

static uint64_t am335x_adc_read(void *opaque, hwaddr off, unsigned size)
{
    AM335xADC *a = opaque;

    switch (off) {
    case ADC_FIFO0COUNT:
    case ADC_FIFO1COUNT:
        return ctpop32(a->queued);
    case ADC_FIFO0DATA:
    case ADC_FIFO1DATA: {
        int step;

        if (!a->queued) {
            return 0;
        }
        step = ctz32(a->queued);
        a->queued &= ~(1u << step);
        return ((uint32_t)step << 16) | (a->sample & 0xfff);
    }
    default:
        return a->regs[off / 4];
    }
}

static void am335x_adc_write(void *opaque, hwaddr off, uint64_t val,
                             unsigned size)
{
    AM335xADC *a = opaque;

    if (off == ADC_STEPENABLE) {
        a->queued = val & ((1u << ADC_STEPS) - 1);
    }
    a->regs[off / 4] = val;
}

static const MemoryRegionOps am335x_adc_ops = {
    .read = am335x_adc_read,
    .write = am335x_adc_write,
    .endianness = DEVICE_LITTLE_ENDIAN,
};

static void am335x_adc_init(Object *obj)
{
    AM335xADC *a = AM335X_ADC(obj);
    const char *env = getenv("AM335X_ADC");

    a->sample = env ? strtoul(env, NULL, 0) : 0x800;
    memory_region_init_io(&a->iomem, obj, &am335x_adc_ops, a, "am335x-adc",
                          ADC_SIZE);
    sysbus_init_mmio(SYS_BUS_DEVICE(obj), &a->iomem);
}

static const TypeInfo am335x_adc_info = {
    .name = TYPE_AM335X_ADC,
    .parent = TYPE_SYS_BUS_DEVICE,
    .instance_size = sizeof(AM335xADC),
    .instance_init = am335x_adc_init,
};

/* Bose keypad: three GPIO1 strobes select three active-low GPIO0 inputs. */
#define GPIO_OE             0x134
#define GPIO_DATAIN         0x138
#define GPIO_DATAOUT        0x13c
#define GPIO_CLEARDATAOUT   0x190
#define GPIO_SETDATAOUT     0x194

typedef struct AM335xGPIO {
    SysBusDevice parent_obj;
    MemoryRegion iomem;
    unsigned bank;
    uint32_t oe;
    uint32_t dataout;
} AM335xGPIO;

#define TYPE_AM335X_GPIO "am335x-gpio"
OBJECT_DECLARE_SIMPLE_TYPE(AM335xGPIO, AM335X_GPIO)

static AM335xGPIO *am335x_gpio_banks[4];
static const unsigned keypad_strobes[] = { 28, 12, 13 };
static const unsigned keypad_inputs[] = { 23, 26, 22 };

static uint64_t am335x_gpio_read(void *opaque, hwaddr off, unsigned size)
{
    AM335xGPIO *g = opaque;
    uint32_t value = 0xffffffff;

    switch (off) {
    case GPIO_OE:
        return g->oe;
    case GPIO_DATAOUT:
        return g->dataout;
    case GPIO_DATAIN:
        if (g->bank == 0 && am335x_gpio_banks[1]) {
            const AM335xGPIO *strobes = am335x_gpio_banks[1];
            const char *env = getenv("AM335X_KEYS");
            uint32_t keys = env ? strtoul(env, NULL, 0) : 0;
            unsigned row, col, key_bit = 0;

            for (row = 0; row < ARRAY_SIZE(keypad_strobes); row++) {
                unsigned pin = keypad_strobes[row];

                if (!(strobes->oe & BIT(pin)) &&
                    (strobes->dataout & BIT(pin))) {
                    for (col = 0; col < 3; col++) {
                        if (keys & BIT(key_bit + col)) {
                            value &= ~BIT(keypad_inputs[col]);
                        }
                    }
                }
                key_bit += 3;
            }
        }
        return value;
    default:
        return 0;
    }
}

static void am335x_gpio_write(void *opaque, hwaddr off, uint64_t val,
                              unsigned size)
{
    AM335xGPIO *g = opaque;

    switch (off) {
    case GPIO_OE:
        g->oe = val;
        break;
    case GPIO_DATAOUT:
        g->dataout = val;
        break;
    case GPIO_CLEARDATAOUT:
        g->dataout &= ~(uint32_t)val;
        break;
    case GPIO_SETDATAOUT:
        g->dataout |= val;
        break;
    }
}

static const MemoryRegionOps am335x_gpio_ops = {
    .read = am335x_gpio_read,
    .write = am335x_gpio_write,
    .endianness = DEVICE_LITTLE_ENDIAN,
};

static void am335x_gpio_init(Object *obj)
{
    AM335xGPIO *g = AM335X_GPIO(obj);

    g->oe = 0xffffffff;
    memory_region_init_io(&g->iomem, obj, &am335x_gpio_ops, g, "am335x-gpio",
                          AM335X_GPIO_SIZE);
    sysbus_init_mmio(SYS_BUS_DEVICE(obj), &g->iomem);
}

static const TypeInfo am335x_gpio_info = {
    .name = TYPE_AM335X_GPIO,
    .parent = TYPE_SYS_BUS_DEVICE,
    .instance_size = sizeof(AM335xGPIO),
    .instance_init = am335x_gpio_init,
};

/* AM335x DSPS wrapper; Mentor core starts 0x400 bytes into this window. */
typedef struct AM335xUSB {
    SysBusDevice parent_obj;
    MemoryRegion iomem;
    MUSBState *musb;
    uint32_t core_intr;
    uint32_t regs[AM335X_USB_SIZE / 4];
} AM335xUSB;

#define TYPE_AM335X_USB "am335x-usb"
OBJECT_DECLARE_SIMPLE_TYPE(AM335xUSB, AM335X_USB)

static uint64_t am335x_usb_read(void *opaque, hwaddr off, unsigned size)
{
    AM335xUSB *u = opaque;
    uint64_t value;

    if (off >= 0x400) {
        value = musb_read[size == 1 ? 0 : size == 2 ? 1 : 2](u->musb,
                                                              off - 0x400);
        goto out;
    }
    switch (off) {
    case 0x00: /* REVISION */
        value = 0x4ea20800;
        break;
    case 0x30: /* IRQSTATUS_0: TX[15:0], RX[31:16] */
        value = musb_core_intr_get(u->musb);
        value = (value & 0xffff) | ((value & 0x7fff8000) << 1);
        break;
    case 0x34: /* IRQSTATUS_1: USB core interrupts */
        value = u->core_intr;
        break;
    default:
        value = u->regs[off / 4];
        break;
    }
out:
    return value;
}

static void am335x_usb_write(void *opaque, hwaddr off, uint64_t val,
                             unsigned size)
{
    AM335xUSB *u = opaque;

    if (off >= 0x400) {
        musb_write[size == 1 ? 0 : size == 2 ? 1 : 2](u->musb, off - 0x400,
                                                       val);
    } else if (off == 0x30) {
        uint32_t clear = val & 0xffff;

        clear |= ((uint32_t)val & 0xfffe0000) >> 1;
        musb_core_intr_clear(u->musb, ~clear);
    } else if (off == 0x34) {
        u->core_intr &= ~(uint32_t)val;
    } else {
        u->regs[off / 4] = val;
    }
}

static const MemoryRegionOps am335x_usb_ops = {
    .read = am335x_usb_read,
    .write = am335x_usb_write,
    .valid.min_access_size = 1,
    .valid.max_access_size = 4,
    .endianness = DEVICE_LITTLE_ENDIAN,
};

static void am335x_usb_irq(void *opaque, int source, int level)
{
    AM335xUSB *u = opaque;

    if (source >= musb_irq_rx) {
        return;
    }
    if (level) {
        u->core_intr |= BIT(source);
    } else {
        u->core_intr &= ~BIT(source);
    }
}

static void am335x_usb_init(Object *obj)
{
    AM335xUSB *u = AM335X_USB(obj);

    memory_region_init_io(&u->iomem, obj, &am335x_usb_ops, u, "am335x-usb",
                          AM335X_USB_SIZE);
    sysbus_init_mmio(SYS_BUS_DEVICE(obj), &u->iomem);
    qdev_init_gpio_in(DEVICE(obj), am335x_usb_irq, musb_irq_max);
    u->musb = musb_init(DEVICE(obj), 0);
}

static const TypeInfo am335x_usb_info = {
    .name = TYPE_AM335X_USB,
    .parent = TYPE_SYS_BUS_DEVICE,
    .instance_size = sizeof(AM335xUSB),
    .instance_init = am335x_usb_init,
};

/*
 * Peripherals a bootloader only needs to hear an answer from.
 *
 * Both the I2C controllers and the SPI controller are polled: reset is a spin
 * on a "reset done" bit, and a transfer is a spin on a status bit. Neither has
 * anything to talk to here, so each answers with the bits that end the spin —
 * reset finished, transfer finished, nobody acknowledged — and the bootloader
 * reports no device and carries on. Modelling either properly only matters
 * once something on the far end has to answer.
 */
typedef struct AM335xFixedReg {
    hwaddr off;
    uint32_t val;
} AM335xFixedReg;

/* I2C: SYSS says reset is done, STAT says the transfer ended in a NAK. */
static const AM335xFixedReg am335x_i2c_regs[] = {
    { 0x90, 0x1 },
    { 0x24, 0x6 },
    { 0x28, 0x6 },
    { (hwaddr)-1, 0 },
};

/* CM_WKUP reset values read from both live SoundTouch models. */
static const AM335xFixedReg am335x_prcm_regs[] = {
    /* L3S GPMC functional clock: mainline ti-sysc reads it before touching GPMC. */
    { 0x014, 0x00000002 },
    /* Core DPLL tree: 24 MHz -> 1000 MHz -> 200 MHz L3/GPMC functional clock. */
    { 0x030, 0x00000002 },
    { 0x45c, 0x00000001 },
    { 0x468, 0x0003e817 },
    { 0x480, 0x0000000a },
    { 0x490, 0x00000007 },
    { 0x400, 0x00007606 },
    { 0x404, 0x00000002 },
    { 0x408, 0x00000002 },
    { 0x40c, 0x00000002 },
    { 0x410, 0x00000002 },
    { 0x414, 0x52500002 },
    { 0x418, 0x0000001a },
    { 0x420, 0x00000001 },
    { (hwaddr)-1, 0 },
};

/* CONTROL_STATUS[17:16]: 0 is SCM, 2 is SM2. */
static AM335xFixedReg am335x_control_regs[] = {
    { 0x600, 0x2b94402f }, /* AM335x ES2.0 TAP IDCODE */
    { 0x7fc, 0x00020000 },
    { (hwaddr)-1, 0 },
};

/*
 * McSPI: SYSSTATUS says reset is done, the channel is always ready. The
 * registers live 0x100 into the module on this SoC, but drivers differ on
 * whether they count from there or from the start of the block, so answer at
 * both.
 */
static const AM335xFixedReg am335x_spi_regs[] = {
    { 0x014, 0x1 },
    { 0x030, 0x7 },
    { 0x114, 0x1 },
    { 0x130, 0x7 },
    { (hwaddr)-1, 0 },
};

#define AM335X_I2C0_BASE    0x44e0b000
#define AM335X_I2C1_BASE    0x4802a000
#define AM335X_I2C2_BASE    0x4819c000
#define AM335X_PRCM_BASE    0x44e00000
#define AM335X_CONTROL_BASE 0x44e10000
/* Plain storage: the clock never runs, the scratch registers hold what is written. */
#define AM335X_RTC_BASE     0x44e3e000
#define AM335X_SPI0_BASE    0x48030000
#define AM335X_SPI1_BASE    0x481a0000
#define AM335X_POLLED_SIZE  0x1000

/* PRM_RSTCTRL in PRM_DEVICE: bit 0 resets warm, bit 1 cold (SPRUH73Q 8.1.13.5). */
#define PRM_RSTCTRL         0xf00
#define PRM_RSTCTRL_RESET   0x3

typedef struct AM335xPolled {
    SysBusDevice parent_obj;
    MemoryRegion iomem;
    const AM335xFixedReg *fixed;
    uint32_t regs[AM335X_POLLED_SIZE / 4];
} AM335xPolled;

#define TYPE_AM335X_POLLED "am335x-polled"
OBJECT_DECLARE_SIMPLE_TYPE(AM335xPolled, AM335X_POLLED)

static uint64_t am335x_polled_read(void *opaque, hwaddr off, unsigned size)
{
    AM335xPolled *p = opaque;
    const AM335xFixedReg *r;

    for (r = p->fixed; r && r->off != (hwaddr)-1; r++) {
        if (r->off == off) {
            return r->val;
        }
    }
    return p->regs[off / 4];
}

static void am335x_polled_write(void *opaque, hwaddr off, uint64_t val,
                                unsigned size)
{
    AM335xPolled *p = opaque;

    if (p->fixed == am335x_prcm_regs && off == PRM_RSTCTRL) {
        if (val & PRM_RSTCTRL_RESET) {
            qemu_system_reset_request(SHUTDOWN_CAUSE_GUEST_RESET);
        }
        return;     /* the bits clear themselves */
    }
    p->regs[off / 4] = val;
}

static const MemoryRegionOps am335x_polled_ops = {
    .read = am335x_polled_read,
    .write = am335x_polled_write,
    .endianness = DEVICE_LITTLE_ENDIAN,
};

static void am335x_polled_init(Object *obj)
{
    AM335xPolled *p = AM335X_POLLED(obj);

    memory_region_init_io(&p->iomem, obj, &am335x_polled_ops, p,
                          "am335x-polled", AM335X_POLLED_SIZE);
    sysbus_init_mmio(SYS_BUS_DEVICE(obj), &p->iomem);
}

static const TypeInfo am335x_polled_info = {
    .name = TYPE_AM335X_POLLED,
    .parent = TYPE_SYS_BUS_DEVICE,
    .instance_size = sizeof(AM335xPolled),
    .instance_init = am335x_polled_init,
};

static void am335x_polled_create(hwaddr base, const AM335xFixedReg *fixed)
{
    DeviceState *dev = qdev_new(TYPE_AM335X_POLLED);

    AM335X_POLLED(dev)->fixed = fixed;
    sysbus_realize_and_unref(SYS_BUS_DEVICE(dev), &error_fatal);
    sysbus_mmio_map(SYS_BUS_DEVICE(dev), 0, base);
}

typedef struct AM335xBoot {
    ARMCPU *cpu;
    hwaddr entry;
} AM335xBoot;

static void am335x_cpu_reset(void *opaque)
{
    AM335xBoot *boot = opaque;

    cpu_reset(CPU(boot->cpu));
    boot->cpu->env.cp15.c0_cpuid = boot->cpu->midr;
    cpu_set_pc(CPU(boot->cpu), boot->entry);
}

static void am335x_init(MachineState *machine)
{
    MemoryRegion *sysmem = get_system_memory();
    MemoryRegion *ocmc = g_new(MemoryRegion, 1);
    AM335xBoot *boot = g_new0(AM335xBoot, 1);
    DeviceState *intc, *timer, *gpmc, *elm, *adc, *dev;
    gchar *image;
    gsize len, off;

    boot->cpu = ARM_CPU(cpu_create(machine->cpu_type));
    /* AM335x ships a Cortex-A8 r3p0. r0p0 makes Linux classify it as OMAP3430. */
    boot->cpu->midr = 0x410fc083;

    memory_region_add_subregion(sysmem, AM335X_DDR_BASE, machine->ram);
    memory_region_init_ram(ocmc, NULL, "am335x.ocmc", AM335X_OCMC_SIZE,
                           &error_fatal);
    memory_region_add_subregion(sysmem, AM335X_OCMC_BASE, ocmc);

    /* Lowest priority, so the real devices below take precedence. */
    create_unimplemented_device("am335x.l4", AM335X_L4_BASE, AM335X_L4_SIZE);

    serial_mm_init(sysmem, AM335X_UART0_BASE, 2, NULL, 48000000 / 16,
                   serial_hd(0), DEVICE_LITTLE_ENDIAN);
    serial_mm_init(sysmem, AM335X_UART1_BASE, 2, NULL, 48000000 / 16,
                   serial_hd(1), DEVICE_LITTLE_ENDIAN);
    serial_mm_init(sysmem, AM335X_UART2_BASE, 2, NULL, 48000000 / 16,
                   serial_hd(2), DEVICE_LITTLE_ENDIAN);
    serial_mm_init(sysmem, AM335X_UART3_BASE, 2, NULL, 48000000 / 16,
                   serial_hd(3), DEVICE_LITTLE_ENDIAN);

    intc = qdev_new(TYPE_AM335X_INTC);
    sysbus_realize_and_unref(SYS_BUS_DEVICE(intc), &error_fatal);
    sysbus_mmio_map(SYS_BUS_DEVICE(intc), 0, AM335X_INTC_BASE);
    sysbus_connect_irq(SYS_BUS_DEVICE(intc), 0,
                       qdev_get_gpio_in(DEVICE(boot->cpu), ARM_CPU_IRQ));

    timer = qdev_new(TYPE_AM335X_TIMER);
    AM335X_TIMER(timer)->hz = AM335X_TIMER2_HZ;
    sysbus_realize_and_unref(SYS_BUS_DEVICE(timer), &error_fatal);
    sysbus_mmio_map(SYS_BUS_DEVICE(timer), 0, AM335X_TIMER2_BASE);
    sysbus_connect_irq(SYS_BUS_DEVICE(timer), 0,
                       qdev_get_gpio_in(intc, AM335X_TIMER2_IRQ));

    timer = qdev_new(TYPE_AM335X_TIMER);
    AM335X_TIMER(timer)->hz = AM335X_TIMER1_HZ;
    sysbus_realize_and_unref(SYS_BUS_DEVICE(timer), &error_fatal);
    sysbus_mmio_map(SYS_BUS_DEVICE(timer), 0, AM335X_TIMER1_BASE);
    sysbus_connect_irq(SYS_BUS_DEVICE(timer), 0,
                       qdev_get_gpio_in(intc, AM335X_TIMER1_IRQ));

    gpmc = qdev_new(TYPE_AM335X_GPMC);
    /*
     * -drive if=mtd backs the NAND. Manufacturer 0x2c chip 0xda is the
     * 256 MiB Micron the speaker has: 2 KiB pages, 128 KiB eraseblocks,
     * 64 bytes of OOB. The image is page followed by OOB, page after page,
     * which is what `nanddump --oob` writes. AM335X_NAND names its file
     * (patches/nand-image-mapped.patch); without it the chip is erased.
     */
    AM335X_GPMC(gpmc)->nand = nand_init(NULL, AM335X_NAND_MANF,
                                        AM335X_NAND_CHIP);
    sysbus_realize_and_unref(SYS_BUS_DEVICE(gpmc), &error_fatal);
    sysbus_mmio_map(SYS_BUS_DEVICE(gpmc), 0, GPMC_BASE);
    sysbus_mmio_map(SYS_BUS_DEVICE(gpmc), 1, GPMC_CS0_WINDOW);

    elm = qdev_new(TYPE_AM335X_ELM);
    sysbus_realize_and_unref(SYS_BUS_DEVICE(elm), &error_fatal);
    sysbus_mmio_map(SYS_BUS_DEVICE(elm), 0, ELM_BASE);
    sysbus_connect_irq(SYS_BUS_DEVICE(elm), 0,
                       qdev_get_gpio_in(intc, AM335X_ELM_IRQ));

    am335x_polled_create(AM335X_I2C0_BASE, am335x_i2c_regs);
    am335x_polled_create(AM335X_I2C1_BASE, am335x_i2c_regs);
    am335x_polled_create(AM335X_I2C2_BASE, am335x_i2c_regs);
    am335x_polled_create(AM335X_PRCM_BASE, am335x_prcm_regs);
    am335x_control_regs[1].val = getenv("AM335X_MODULE") &&
        !strcmp(getenv("AM335X_MODULE"), "SCM") ? 0 : 0x00020000;
    am335x_polled_create(AM335X_CONTROL_BASE, am335x_control_regs);
    am335x_polled_create(AM335X_RTC_BASE, NULL);
    am335x_polled_create(AM335X_SPI0_BASE, am335x_spi_regs);
    am335x_polled_create(AM335X_SPI1_BASE, am335x_spi_regs);

    adc = qdev_new(TYPE_AM335X_ADC);
    sysbus_realize_and_unref(SYS_BUS_DEVICE(adc), &error_fatal);
    sysbus_mmio_map(SYS_BUS_DEVICE(adc), 0, ADC_BASE);

    for (unsigned i = 0; i < ARRAY_SIZE(am335x_gpio_banks); i++) {
        static const hwaddr bases[] = { AM335X_GPIO0_BASE, AM335X_GPIO1_BASE,
                                        AM335X_GPIO2_BASE, AM335X_GPIO3_BASE };
        dev = qdev_new(TYPE_AM335X_GPIO);
        AM335X_GPIO(dev)->bank = i;
        am335x_gpio_banks[i] = AM335X_GPIO(dev);
        sysbus_realize_and_unref(SYS_BUS_DEVICE(dev), &error_fatal);
        sysbus_mmio_map(SYS_BUS_DEVICE(dev), 0, bases[i]);
    }

    dev = qdev_new(TYPE_AM335X_USB);
    sysbus_realize_and_unref(SYS_BUS_DEVICE(dev), &error_fatal);
    sysbus_mmio_map(SYS_BUS_DEVICE(dev), 0, AM335X_USB0_BASE);

    if (!machine->firmware) {
        error_report("am335x: -bios <u-boot.bin> is required");
        exit(1);
    }
    if (!g_file_get_contents(machine->firmware, &image, &len, NULL)) {
        error_report("am335x: cannot read %s", machine->firmware);
        exit(1);
    }
    /* A uImage — which is what a u-boot.img is — says where it belongs; a raw
     * u-boot.bin does not, and goes to the OMAP2+ link address. */
    if (len > UIMAGE_HEADER && (uint32_t)ldl_be_p(image) == UIMAGE_MAGIC) {
        /* ldl_be_p is signed: an address with the top bit set — every DDR
         * address on this SoC — would sign-extend into nowhere. */
        boot->entry = (uint32_t)ldl_be_p(image + 16);
        off = UIMAGE_HEADER;
    } else {
        boot->entry = AM335X_UBOOT_ADDR;
        off = 0;
    }
    rom_add_blob_fixed("u-boot", image + off, len - off, boot->entry);
    g_free(image);

    qemu_register_reset(am335x_cpu_reset, boot);
}

/* cppcheck-suppress unusedFunction ; DEFINE_MACHINE names it */
static void am335x_machine_init(MachineClass *mc)
{
    mc->desc = "TI AM335x (Sitara), minimal U-Boot host";
    mc->init = am335x_init;
    mc->default_cpu_type = ARM_CPU_TYPE_NAME("cortex-a8");
    mc->default_ram_id = "am335x.ddr";
    mc->default_ram_size = 256 * MiB;
    mc->ignore_memory_transaction_failures = true;
    mc->max_cpus = 1;
}

DEFINE_MACHINE("am335x", am335x_machine_init)

static void am335x_register_types(void)
{
    type_register_static(&am335x_intc_info);
    type_register_static(&am335x_timer_info);
    type_register_static(&am335x_gpmc_info);
    type_register_static(&am335x_elm_info);
    type_register_static(&am335x_adc_info);
    type_register_static(&am335x_gpio_info);
    type_register_static(&am335x_usb_info);
    type_register_static(&am335x_polled_info);
}

type_init(am335x_register_types)
