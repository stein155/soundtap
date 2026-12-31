# ST20 mask-ROM USB recovery

Source identity and missing provenance are listed in the
[RE source register](../../../os/stock/PROVENANCE.md#reverse-engineering-source-register).

The ST20's mask ROM goes to USB only when the NAND busy pad is held, so this is the way back from a boot chain that
hangs. It is a bench procedure, not an owner's one: the owner-facing recovery is the USB stick
([ADR 0130](../../decisions/0130-usb-stick-recovery.md)). Current boot and rollback are in
[ADR 0009](../../decisions/0009-mainline-linux-own-bootloaders.md); permission and a verified board-specific
restore plan remain mandatory under [the contract](../../../CONTRIBUTING.md#the-contract).

## Why the ST20 needs it

The ST20 straps are SYSBOOT 10010b, which gives the boot order NAND, NANDI2C, USB0, UART0. On the WLA and ST10 the ROM tries USB first. On the ST20 it never gets as far as USB while any of NAND blocks 0-3 carries a valid header. An SPL that is valid but hangs therefore bricks the speaker, and no remote path undoes that.

## Forcing the ROM to USB0

The ROM gives up on NAND when R/B# stays busy for its roughly 250 ms detection window. Holding R/B# low at power-on therefore sends the ROM on to USB0.

On the back of the Wi-Fi module (412568), behind the NAND U402, there is a field of round ICT test pads:

- Pad 9 is R/B#. It has a 10.0 kΩ pull-up, R409, to pad 4.
- Pad 4 is the NAND 1.8 V rail. Never pull it low.

The speaker has to be open. FFC J607, which goes to the PA board, must be connected, or the module gets no power.

1. Set a multimeter to its 2000 µA range. Put the black lead on the shield frame and the red lead on pad 9. The meter shunt limits the current if the probe slips.
2. Power on (the bench setup uses a smart-plug switch with a delay). Keep holding the probe for about 3 s after power-on.
3. The test computer sees `0451:6141 "AM335x USB"`. After that, nobody needs to hold anything.

## Repairing the boot chain from the repo

`recovery/scripts/rom-usb-restore.py --model st20` writes the release's SPL (the one SPL of every model) into all four
SPL copies and the shared U-Boot into both halves of `NAND.U-Boot`, in the installer's order
(spare first, first copy last), and can put back partitions from this board's own
`nand-backup-ssh.sh` backup. Hold the pad as above when the tool says to power on. The ROM
gets the RAM SPL of the U-Boot build the tool makes for that run, as on the other models; it
sets up DDR as the NAND SPL does and asks USB for that RAM U-Boot. Start with `--dry-run`: it prints every
erase and write with its flash range and touches nothing. The full description is in
[Developer recovery tools](../install-records.md#developer-recovery-tools).

The tool works on the ST20 with the pad held: by the owner's decision of 2026-12-02 the Wireless
Link's runs of 2026-12-03 and 2026-12-04 (backup, verify, boot-chain repair) count for it.
The tool still prints its warning about the ST20's RAM SPL path. The RAM SPL lacks the product SPL's clock setup
(`spl_clocks` in `uboot-2026.07-spl-board.patch`) and does not drive microbsel (gpio3_7) high. If its USB
timeouts run some hundred times too long, the timer2 clock select is the first thing to add to it, and if
the host never sees its gadget, the microbsel line.

## WP#: why the first erase changed nothing

The SCM module (ST20) routes NAND WP# to `gpmc_wpn`. The SM2 modules (ST10, WLA) use that pad for Wi-Fi. SoundTap's NAND pin mux left the pad alone, so WP# stayed low, and every erase and write "succeeded" while doing nothing. The stock mux value is `0x20` at `0x44e10874`. The fixes are:

- U-Boot: `os/bootloader/uboot/uboot-2026.07-scm-nand-wp.patch`, applied when the environment says `module_type=scm`.
- Kernel: `nand_wp_pins` in `am335x-soundtap-st20.dts`.

## The BCO needs clkout1

The BCO's reference clock is clkout1, on pad `xdma_event_intr0` (0x9b0) in mode 3. Stock U-Boot muxes it; the pad resets to GPIO. A boot that reached Linux without any stage muxing it left the BCO unenumerated and the speaker without a LAN. Measured on 2026-09-27:

| Pad 0x9b0 before the kernel | Result |
|---|---|
| mode 7 | no cdc_ether, no LAN |
| mode 7, BCO powered on, mode 3 a few seconds later | LAN in 6 s |
| the same, followed by a BCO power cycle | LAN in 6 s |

So the clock may arrive late, and no power cycle is needed. `power_control_pins` in `am335x-soundtap-st20.dts` now muxes the pad.

## A/B slots under SoundTap's chain

Since ADR 0009 the ST20 boots the same U-Boot as the ST10 and WLA, from `NAND.U-Boot`+0, with `bootcmd` selecting the slot and the RTC bootcount falling back to the other one. The way back to stock is a stock package through `/api/firmware`, or the ROM-USB rescue.

