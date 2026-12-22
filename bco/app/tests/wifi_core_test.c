/* SPDX-License-Identifier: GPL-3.0-only */
/* SPDX-FileCopyrightText: 2026 SoundTap contributors */

/* The WiLD core's bring-up and rings (src/wifi.c core_bring_up and wifi_init, src/wifi_core.c,
 * src/wifi_frames.c) with the real wifi.c on the host, built with the shipped image's -DWILD_OWN:
 *
 * - a core that never answers fails the bring-up with -2, one without the MIB descriptors with -3;
 * - a core that answers comes up on rings linked to its descriptors, with the RX buffers published
 *   on the supply ring, every TX buffer free, the device MAC in dot11StationID and the four pre-scan
 *   class commands queued, in UMR0's uncached alias when the probe word shows through there;
 * - wifi_init records the embedded core's ready message for HELLO, then boots it again;
 * - a runtime core image (WILD_WRITE, WILD_BOOT) is checked by its CRC-32 and size, boots when the
 *   core answers it, and falls back once to the embedded image when it does not;
 * - on the linked rings: a beacon on the supply ring reaches the scan table and its buffer goes back
 *   to the core, a completion naming no pool buffer is dropped; the event ring counts BSS-up events
 *   and skips kind-2 and malformed records; a failed TX comes back to the pool and is counted by
 *   its kind.
 *
 * A second thread stands in for the core's mailbox: once the core is released (clock register
 * 0x24 = 2) it answers a clear mailbox with the ready type 4, for the images it accepts. The core's
 * side of the rings is written here as the core writes it: the record in the host's slot, then
 * the shared limit moved. The core's addresses are fixed (SRAM 0x30000000, UMR0 0x400000 and its
 * alias 0x500000), so the test is linked without PIE and with its own code above them. Nothing
 * here talks to a speaker. */
#define _GNU_SOURCE
#include <assert.h>
#include <pthread.h>
#include <sched.h>
#include <stdint.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <sys/mman.h>
#include <unistd.h>

#include "wifi_host.h"

/* wild_own.S's embedded core image, as the linker places it: wild_own_end right after it */
__asm__(".section .rodata\n.globl wild_own, wild_own_end\n"
        "wild_own: .byte 0xe5, 0x01, 0x02, 0x03, 0x04, 0x05, 0x06, 0x07\nwild_own_end:\n.previous");

void netcard_from_port(unsigned ch, const unsigned char *f, unsigned n)
{
    (void)ch, (void)f, (void)n;
}

#define UMR_LEN 0xb000u
#define TABLE 0x1d6bcu /* the descriptor table's SRAM offset, as our core reports it */
static int umr_fd;

static void map_at(unsigned long at, unsigned long len, int fd)
{
    void *p = mmap((void *)at, len, PROT_READ | PROT_WRITE,
                   fd < 0 ? MAP_PRIVATE | MAP_ANONYMOUS | MAP_FIXED : MAP_SHARED | MAP_FIXED, fd, 0);
    if (p != (void *)at) {
        perror("wifi_core: map the core's address space");
        exit(2);
    }
}

/* UMR0 at 0x400000 and 0x500000: one memory (the uncached alias) or two */
static void umr(int alias)
{
    map_at(0x400000, UMR_LEN, umr_fd);
    map_at(0x500000, UMR_LEN, alias ? umr_fd : -1);
    memset((void *)0x400000, 0, UMR_LEN);
    memset((void *)0x500000, 0, UMR_LEN);
}

__attribute__((constructor)) static void map_pages(void)
{
    static int probe;
    if ((uintptr_t)&probe >> 32 || (uintptr_t)&probe < 0x1000000) {
        fputs("wifi_core: globals below 16 MiB or above 4 GiB; build with -no-pie -Wl,-Ttext-segment\n", stderr);
        exit(2);
    }
    umr_fd = memfd_create("umr0", 0);
    if (umr_fd < 0 || ftruncate(umr_fd, UMR_LEN)) {
        perror("wifi_core: UMR0");
        exit(2);
    }
    map_at(0x30000000, 0x40000, -1);     /* the core's SRAM, the mailbox in it */
    map_at((unsigned long)WREG, 0x1000, -1);
    map_at((unsigned long)CLK, 0x1000, -1);
    map_at(0xe0013000, 0x1000, -1);
    map_at(0xb1001000, 0x1000, -1);      /* the UART page say() writes */
    map_at((unsigned long)WILD_RAM, WILD_RAM_MAX, -1);
    umr(0);
}

/* ---- the core's mailbox ---- */

static volatile int core_run = 1, core_quiet, core_magic = -1;

static void *core(void *arg)
{
    (void)arg;
    while (core_run) {
        if (!core_quiet && CLK[0x24 / 4] == 2 && MB16(0x10e) == 0 && (core_magic < 0 || WSRAM[0] == core_magic))
            MB16(0x10c) = 4, MB16(0x10e) = 1;
        sched_yield();
    }
    return 0;
}

/* The descriptor table the core publishes: ids 15, 16 (command and event ring headers), 12 (the
 * four frame rings), 13 (supply ring), 6 and 7 (MIB groups 19 and 20) unless mib is 0. */
#define D15 0x1ed9cu
#define D16 0x1f988u
#define D12 0x1e000u
#define D13 0x1e400u
#define D6 0x1c000u
#define D7 0x1c400u
static void table(int mib)
{
    static const unsigned ids[][2] = {{15, D15}, {16, D16}, {12, D12}, {13, D13}, {6, D6}, {7, D7}};
    unsigned o = TABLE;
    memset((void *)(WSRAM + TABLE), 0, 8 * 8);
    for (unsigned i = 0; i < 6; i++) {
        if (!mib && (ids[i][0] == 6 || ids[i][0] == 7))
            continue;
        WSRAM[o] = (unsigned char)ids[i][0];
        *(volatile unsigned *)(WSRAM + o + 4) = ids[i][1];
        o += 8;
    }
    WSRAM[o] = 0xff;
    MB32(0x110) = TABLE;
}

static const unsigned char dev_mac[6] = {0x02, 0x11, 0x22, 0x33, 0x44, 0x55};

/* What a bring-up leaves when it worked, with UMR0 at u. */
static void check_up(unsigned u, unsigned char first)
{
    assert(WSRAM[0] == first);                                  /* that image was booted */
    assert(!memcmp((const void *)(WSRAM + D6 + MIB_STATION_ID), dev_mac, 6) && g19 == D6 && g20 == D7);
    assert(tx.peer == (void *)(WSRAM + D15) && tx.core_base == 0x508600 && tx.base == u + 0x8600);
    assert(rx.peer == (void *)(WSRAM + D16) && rx.base == u + 0x7220 && rx.size == 1250);
    for (unsigned i = 0; i < 4; i++)
        assert(frm[i].peer == (void *)(WSRAM + D12 + i * sizeof(struct wring)) &&
               frm[i].base == u + 0x9600 + i * 28 * 0x18);
    assert(sup.peer == (void *)(WSRAM + D13) && sup.base == u + 0xa080);
    /* every RX buffer published to the core (channel 1's limit moved by NRXBUF, past the wrap),
     * last one first */
    assert(nfree == 0 && sup.peer->ch[1].lim == (1 + NRXBUF) % sup.size);
    for (unsigned k = 0; k < NRXBUF; k++)
        assert(((volatile unsigned *)sup.base)[(1 + k) * 6 + 1] == u + 0x1000 + (NRXBUF - 1 - k) * RXBUF);
    assert(txnfree == NTXFBUF && txready && wifi_tx_free() == NTXFBUF - 1);
    /* the pre-scan class 0x0c, four times, after which the core rings */
    const volatile unsigned *c = (const volatile unsigned *)tx.base + 1;
    for (unsigned k = 0; k < 4; k++, c += 4)
        assert(c[0] == (1u | 10u << 16) && c[1] == 0x0c && c[2] == (0x12u | 1u << 16) && c[3] == k);
    assert(WREG[0x210 / 4] & 4);
}

static void reset_regs(void)
{
    WREG[0x210 / 4] = 0, CLK[0x24 / 4] = 0, MB16(0x10e) = 0;
    memset((void *)WSRAM, 0, 0x100);
}

/* ---- the core's side of the linked rings ---- */

/* The core's record in the host's slot, then the shared limit of channel c moved past it */
static volatile unsigned *core_put(const volatile struct wring *r, unsigned slot)
{
    return (volatile unsigned *)(r->base + slot * r->esize);
}
static void core_commit(volatile struct wring *r, unsigned c)
{
    volatile struct wch *s = &r->peer->ch[c];
    s->lim = s->lim + 1 >= r->size ? s->lim + 1 - r->size : s->lim + 1;
}

/* One event-ring word from the core */
static void core_word(unsigned w)
{
    unsigned slot = rx.peer->ch[1].lim;
    ((volatile unsigned *)rx.base)[slot] = w;
    core_commit(&rx, 1);
}

int main(void)
{
    pthread_t th;
    assert(!pthread_create(&th, 0, core, 0));

    /* ---- CRC-32 (IEEE), as the SCM computes it for WILD_BOOT ---- */
    assert(crc32((const unsigned char *)"123456789", 9) == 0xcbf43926u);

    /* ---- the bring-up's failures ---- */
    copy(own, dev_mac, 6);
    table(1);
    core_quiet = 1;
    assert(core_bring_up(wild_own, 8) == -2);
    core_quiet = 0;
    reset_regs(), table(0);
    assert(core_bring_up(wild_own, 8) == -3);
    printf("ok: a core that never answers fails with -2, one without its MIB descriptors with -3\n");

    /* ---- a bring-up that works, without and with the UMR0 alias ---- */
    reset_regs(), table(1), umr(0);
    assert(core_bring_up(wild_own, 8) == 0);
    check_up(0x400000, 0xe5);
    reset_regs(), table(1), umr(1);
    assert(core_bring_up(wild_own, 8) == 0);
    check_up(0x500000, 0xe5);
    printf("ok: the core comes up on linked rings, RX published, TX free, MAC set, in UMR0's alias\n");

    /* ---- wifi_init: the identity probe, then the boot ---- */
    reset_regs(), table(1), umr(1);
    wild_own_type = wild_own_desc = 0;
    assert(wifi_init(dev_mac) == 0);
    assert(wild_own_type == 4 && wild_own_desc == TABLE);
    check_up(0x500000, 0xe5);
    printf("ok: wifi_init notes the core's ready message for HELLO and boots it\n");

    /* ---- a runtime core image ---- */
    static const unsigned char img[16] = {0x4a, 1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15};
    assert(wifi_wild_write(WILD_RAM_MAX + 1, img, 0) == -1);
    assert(wifi_wild_write(WILD_RAM_MAX - 8, img, 16) == -1);
    assert(wifi_wild_write(WILD_RAM_MAX - 16, img, 16) == 0 && !memcmp(WILD_RAM + WILD_RAM_MAX - 16, img, 16));
    assert(wifi_wild_write(0, img, sizeof img) == 0);
    state = WIFI_UP;
    assert(wifi_wild_boot(sizeof img, crc32(img, sizeof img) ^ 1) == -1 && state == WIFI_UP && !wild_ram_len);
    assert(wifi_wild_boot(0, crc32(img, 0)) == -1 && wifi_wild_boot(WILD_RAM_MAX + 1, 0) == -1);
    reset_regs(), table(1), umr(1);
    assert(wifi_wild_boot(sizeof img, crc32(img, sizeof img)) == 0 && wild_ram_len == sizeof img);
    assert(state == WIFI_IDLE);
    check_up(0x500000, 0x4a);
    /* the core no longer answers that image: one fallback to the embedded one, then only that */
    core_magic = 0xe5;
    reset_regs(), table(1), umr(1);
    assert(wifi_reset_core() == 0 && !wild_ram_len);
    check_up(0x500000, 0xe5);
    core_magic = -1;
    assert(wifi_wild_peek(0x40000, 4) == -1 && wifi_wild_peek(0, 0x404) == -1 && wifi_wild_peek(0x3fffc, 8) == -1);
    assert(wifi_wild_peek(0x3fffc, 4) == 0);
    printf("ok: a runtime image is checked, booted, and falls back once to the embedded one\n");

    /* ---- the supply ring: a beacon to the scan table, its buffer back to the core ---- */
    {
        unsigned buf = rxfbase + 2 * RXBUF, slot = 1, lim1 = sup.peer->ch[1].lim;
        volatile unsigned char *b = (volatile unsigned char *)(uintptr_t)buf;
        static const unsigned char ies[] = {0, 3, 'L', 'a', 'b', 3, 1, 6};
        unsigned n = 0xcc + 12 + sizeof ies;
        memset((void *)b, 0, RXBUF);
        b[0x94] = 0x18, b[0x97] = 0xc4;
        b[0xac + RXRSSI] = (unsigned char)-50;
        b[0xac] = 0x80;
        memcpy((void *)(b + 0xac + 10), "\x02\xaa\xbb\xcc\xdd\x01", 6);
        memcpy((void *)(b + 0xac + 16), "\x02\xaa\xbb\xcc\xdd\x01", 6);
        memcpy((void *)(b + 0xcc + 12), ies, sizeof ies);
        volatile unsigned *e = core_put(&sup, slot);
        e[0] = buf, e[2] = (n - 8) << 16;
        core_commit(&sup, 3);
        /* and one naming no pool buffer */
        e = core_put(&sup, slot + 1);
        e[0] = rxfbase + 1, e[2] = 100u << 16;
        core_commit(&sup, 3);
        nbss = 0, state = WIFI_IDLE, WREG[0x210 / 4] = 0;
        rx_frames();
        assert(nbss == 1 && bsstab[0].ssidlen == 3 && !memcmp(bsstab[0].ssid, "Lab", 3));
        assert(bsstab[0].chan == 6 && bsstab[0].rssi == -50);
        /* the beacon's buffer went back to the core at once, the stray one did not */
        assert(nfree == 0 && sup.peer->ch[1].lim == lim1 + 1 && (WREG[0x210 / 4] & 4));
        assert(((volatile unsigned *)sup.base)[lim1 * 6 + 1] == buf);
        assert(!wr_avail(&sup, 3));
    }
    printf("ok: a beacon reaches the scan table and its buffer goes back; a stray completion is dropped\n");

    /* ---- the event ring ---- */
    corebd = 0;
    core_word(1u | 8u << 16), core_word(0xbd), core_word(0x13);          /* BSS up */
    core_word(2u | 8u << 16), core_word(1u | 8u << 16), core_word(0xbd); /* kind 2, a BSS-up inside: skipped whole */
    core_word(1u | 4u << 16);                                            /* shorter than its header */
    core_word(1u | 12u << 16), core_word(0xbd), core_word(0x13), core_word(0); /* 0xbd with a payload */
    core_word(1u | 8u << 16), core_word(0xbd), core_word(0x13);          /* BSS up */
    rx_cmds();
    assert(corebd == 2 && !wr_avail(&rx, 1));
    printf("ok: the event ring counts BSS-up events and skips kind-2 and malformed records\n");

    /* ---- TX: a failed beacon comes back to the pool, counted by its kind ---- */
    {
        unsigned a = tx_buf(), slot = frm[2].ch[3].pos, oks = wifi_tx_ok, fails = wifi_tx_failed;
        unsigned beacons = tx_fail_beacon;
        assert(a && txnfree == NTXFBUF);
        ((volatile unsigned char *)(uintptr_t)a)[8 + 0x18] = 0x80;
        tx_push(a, 20, PEER_NONE, 0xffff);
        assert(txnfree == NTXFBUF - 1 && frm[2].peer->ch[1].lim == 2);
        volatile unsigned *e = core_put(&frm[2], slot);
        e[1] = a, e[3] = 1, e[4] = 0;                                      /* returned, failed */
        core_commit(&frm[2], 3);
        e = core_put(&frm[2], slot + 1);
        e[1] = a + 4, e[3] = 0, e[4] = 0;                                  /* no buffer of ours */
        core_commit(&frm[2], 3);
        tx_reclaim();
        assert(txnfree == NTXFBUF && !txbusy[(a - txfbase) / TXFBUF]);
        /* the same records then pass channel 4 as the TX reports: one failed, one sent */
        assert(tx_fail_beacon == beacons + 1 && wifi_tx_failed == fails + 1 && wifi_tx_ok == oks + 1);
        unsigned c[3];
        wifi_tx_counters(c);
        assert(c[0] == wifi_tx_ok && c[1] == wifi_tx_failed && c[2] == wifi_tx_drop);
    }
    printf("ok: a failed beacon's buffer comes back to the pool and counts as a beacon failure\n");

    core_run = 0;
    pthread_join(th, 0);
    printf("wifi_core: all passed\n");
    return 0;
}
