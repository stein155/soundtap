# 0009. Mainline Linux and SoundTap's own SPL and U-Boot

Status: accepted — 2026-11-20

## Context

SoundTap's userland on Bose's 3.14 kernel could only ever be as maintainable as a vendor kernel nobody
updates, and the package would have to carry Bose's kernel, which neither the repository nor the
STU may hold ([ADR 0049](0049-no-stock-bytes.md)).

A separate boot chain per model means every boot fix is made more than once, and the model whose
chain differs is the least tested. The project asked for the ST20 to differ from the ST10 only in
its BCO firmware. The ST10 and the Wireless Link ship byte-identical stock SPL and U-Boot (the same
sm2 module), so the WLA's DDR setup applies to the ST10 unchanged. The ST20 mask ROM boots NAND
before USB, and its owner's way back is the USB stick in U-Boot
([ADR 0130](0130-usb-stick-recovery.md)), not the ROM. The WLA ROM loads at
most 0x7428 bytes of SPL, so anything shared must fit there.

Stock has one SPL in mtd0 and one U-Boot in mtd4. A power cut while mtd4 is written leaves a valid
SPL in front of a torn U-Boot: the ROM never looks further, and the USB-stick update lives in the
U-Boot that was just lost. On the ST20 only the busy pad, inside the speaker, gets the ROM to USB,
and the project ruled that out as a recovery for owners.

## Decision

### Mainline Linux, SoundTap's own bootloaders, one chain on every model

Speakers run mainline Linux (6.12 line) with SoundTap's own device trees and drivers (`os/bootloader/`,
`os/drivers/`). The bootloader is mainline U-Boot and its SPL, built by the project. Every model ends in the
same shape: SoundTap's own SPL, U-Boot, kernel and rootfs, and no Bose boot code kept as a fallback.

- One SPL (`spl`) for all models, as stock has one: NAND only, at most 0x7428 bytes, the size
  every SM2 ROM has taken. It enables the clocks, starts a 120 s watchdog and locks the MPU at
  600 MHz on every model. It tells the two modules apart by the chip package in `EFUSE_SMA`
  (bits 17:16): ZCE is the SM2 of the ST10, WLA and ST300, anything else the SCM of the ST20, as
  Bose's SPL does; before, only the ST300's recovery combo read them, after the board was chosen.
  The ST20 reads 1 there (`0x00011faf`, 2026-12-02); every speaker is read before its first
  install of this SPL. Only on the SCM does it
  restart the BCO. Until 0.1.0-alpha.14 the ST20 had an SPL of its own (`st20-spl`, 0xfc00) that
  asked USB ether for U-Boot before NAND; only the ROM-USB tool and a bench DHCP server answered
  that ask, and the ST20's owner-facing recovery is the USB stick
  ([ADR 0130](0130-usb-stick-recovery.md)), so the ask went and the ST20 takes the same SPL.
- One U-Boot (`uboot`) for all models at `NAND.U-Boot`+0, with the redundant environment in
  NAND, `bootcmd` selecting the slot and the boot count falling back to the other one
  ([ADR 0010](0010-ab-slots-boot-confirm-rollback.md)). The board code sets the model (`rt_v`,
  `rt_m`), so the default recipe loads that model's device tree and kernel; the model choice lives
  in C rather than in `bootcmd`, which keeps the default environment small.
- U-Boot never waits at its console. That console is UART0 (`CONFIG_CONS_INDEX=1`), and on no
  model is anyone at the other end: it is the ST300's soundbar processor link
  ([ADR 0109](0109-st300-soundbar-processor-link.md)), the SoundTouch adapter's host link, the
  infrared receiver's line on the ST10 and ST20, and the WLA brings no serial port out. With
  `bootdelay` at 0 or more one byte there stops autoboot at a prompt; U-Boot leaves the SPL's
  watchdog running, so 120 s later the board resets and U-Boot counts a failed boot. So every
  install writes `bootdelay=-2`, which boots without reading the console, into the environment
  on every model: soundtapd with the slot recipes, the installer on stock firmware with the
  rollback entries. That is an environment entry, written to `mtd5` and its redundant copy like
  every install's selection; the U-Boot binary, and so the `mtd0`-`mtd4` write set, is
  unchanged. Its built-in default stays `CONFIG_BOOTDELAY=0`, which an environment rebuilt
  without the entry falls back to, and its board code still sets -2 at run time on the ST300,
  the Lifestyle 650 and the adapter. The way back to Bose puts Bose's `bootdelay=1` back, through
  the Updates page and on the USB stick.
- The installer and soundtapd treat every model alike: the same slot selection, recipes, boot
  confirmation and way back to stock (a stock package through `/api/firmware`, or on a stick).
- SoundTap's U-Boot carries the owner's recovery, a USB stick at power-on
  ([ADR 0130](0130-usb-stick-recovery.md)). With Bose's file on it, SoundTap's U-Boot writes Bose's SPL
  and U-Boot itself, in the order below; on the ST20 it also paints
  the first boot frame ([ADR 0131](0131-st20-boot-frame.md)).

### A spare U-Boot, and the first copy written last

mtd4 holds two copies of u-boot.img, at offset 0 and at `SecondUBootOffset` (block 8 of 15). Its
last block, 14, holds the redundant environment copy, so the first copy has blocks 0-7 and the
spare blocks 8-13. That limits u-boot.img to 0xc0000 bytes (`maxUBootSize`), and every write of a
U-Boot copy erases its own blocks and nothing past them.

The SPL loads the first copy and falls back to the spare. A CRC mismatch of the loaded data counts
as a load failure, because a cut leaves a good header in front of bad data. The SPL also prefers
the spare when the first copy checks out but is not SoundTap's (its uImage name is not SoundTap's) and the
spare is, so SoundTap's SPL never runs Bose's U-Boot, a pairing nobody has proven. A first copy that is
not SoundTap's still boots when there is no SoundTap spare.

Both installers, soundtapd and the module that runs on stock firmware, write the spare, then SPL
copies 1, 2, 3 and 0, then the first U-Boot, and verify each by reading it back. soundtapd leaves
alone every slot that already holds its bytes. The module first checks that the U-Boot booting now
(Bose's, in the first copy) ends before the spare's blocks, counted past bad blocks from its uImage
header, and refuses the boot chain otherwise, or when the first copy holds no uImage. Each U-Boot
copy is written only into its own half of `NAND.U-Boot`: one that bad blocks leave no room for
fails at the end of its half and never reaches the other copy's blocks. An SPL partition is one
erase block, so an SPL copy whose block is marked bad can hold nothing: the ROM skips it and
tries the next copy, and soundtapd skips it too, neither counting it as changing nor writing it,
keeping the order of the rest. A board on which every SPL copy is bad is refused before anything
is written.

The way back to stock writes in its own order: the first U-Boot copy first, while SoundTap's SPL and
spare still stand behind it, then Bose's SPL (backups before mtd0), and the spare last, which
Bose's chain never reads. No step of either route runs SoundTap's SPL with Bose's U-Boot.

### The way back to Bose through `/api/firmware`

`POST /api/firmware` with Bose's file, the stock confirmation and the press writes in the USB
stick's order (`rt_bose_finish`, [ADR 0130](0130-usb-stick-recovery.md); `installStock` in
`app/internal/web/firmware/firmware_wayback.go`). Before step 1 the package has been read whole
and checked: every CRC, the module screen (only Bose's modules) and its SHA-256 logged. Its
rootfs is then in the slot that is not running, whose kernel partition was erased first, and the
environment selects the running slot (`HoldRunningSlot`).

1. Bose's SPL and U-Boot checked against this board, and which copies differ.
2. Bose's kernel into the slot's kernel partition, read back.
3. SoundTap's slot recipes in the environment. Our U-Boot boots Bose's slot through
   `slot_boot`'s `stock_args` arm (the kernel from the kernel partition, `fixsig`, the device
   tree from the slot's `/boot`). Bose's U-Boot runs these recipes too, but only with Bose's
   own `kloadaddr` in the environment: its `fixsig` ignores its argument, reads only
   `${kloadaddr}` and reports success without it, and `bootm` then refuses Bose's kernel.
4. The slot selected, without SoundTap's markers and without a fallback.
5. The environment into the single 8 KiB copy and the redundant copy erased (`UseLegacyEnv`,
   [ADR 0010](0010-ab-slots-boot-confirm-rollback.md)). An environment without Bose's own
   entries (rebuilt) gets them here already (`stockDefaults`), which our U-Boot ignores: a cut
   after step 6 leaves Bose's U-Boot on our recipes, and their `fixsig` needs `kloadaddr`. From here to the restart every environment
   write keeps that copy, whatever our U-Boot's command line says.
6. Bose's SPL and U-Boot where they differ, in the way-back order above, each read back.
7. Bose's slot recipes (`InstallStockRecipes`). An environment without Bose's own entries
   (rebuilt after it was torn) gets them first, Bose's values from every stock environment we
   hold (`stockDefaults`), as the stick's `rt_stock_env` does. Keeping ours there left the WLA
   in a boot loop on 2026-11-30. No install runs again before the restart.

Steps 5 and 7 run for every Bose package, also when the chain on NAND is Bose's already: the
U-Boot the board starts next is Bose's either way.

| Power cut | What boots |
| --- | --- |
| before step 4's save | SoundTap's running slot on our chain: the environment selects it, and a cut during a save of step 3 or 4 leaves the redundant copy before it |
| after step 4, before or during 5 | Bose's slot on our U-Boot, through `stock_args`: a cut during 5 between the erase and the write of the 8 KiB copy leaves the redundant copy, which holds the same entries |
| after step 5, before 6 | Bose's slot on our U-Boot, from the 8 KiB copy (`CONFIG_ENV_REDUNDANT_UPGRADE`) |
| during step 6: the first U-Boot copy or SPL backups 1-3 | Bose's slot: SoundTap's SPL in `mtd0` boots SoundTap's spare U-Boot, never Bose's first copy |
| during step 6: `NAND.SPL` (`mtd0`) or the spare | Bose's slot: the ROM moves on to backup 1, Bose's SPL, which boots Bose's first U-Boot copy with SoundTap's recipes |
| during step 7 | Bose's U-Boot on its built-in environment while the one block of the 8 KiB copy is erased and rewritten, the window the stick has too; any other moment, Bose's slot |
| after step 7 | Bose's slot on Bose's chain with Bose's recipes |

A failure, rather than a cut, from step 5 on leaves Bose's slot selected under the chain on
NAND; the owner sends Bose's file again in the same boot, which holds the running slot first and
writes in Bose's format (soundtapd keeps that fact in `/run/soundtap/way-back` across its own
restart). `app/internal/web/firmware/firmware_wayback_internal_test.go` cuts the power before
every NAND command of the way back and boots the fake board that is left.

### Repairing a damaged boot chain over ROM USB

The USB stick lives in SoundTap's U-Boot, so it cannot repair a damaged SPL or U-Boot. Below it is the
AM335x mask ROM, which boots over USB on every model (the ST20 only with its busy pad held) and can
never be flashed away. One development tool,
`recovery/scripts/rom-usb-restore.py --model st10|st20|wla|st300`, takes the release's images (a built `output/os/images` with its
`SHA256SUMS`, or the release STU) and:

- builds a RAM U-Boot per session bound to one blob (`SOUNDTAP_UBOOT_NAND_SCRIPT=0xLENGTH:crc32`): its
  bootcmd fetches `soundtap-rom-usb`, refuses it unless length and crc32 match, and `source`s the
  script image at its front;
- has the ROM load the RAM SPL of that build on every model; it sets up DDR as the NAND SPL does
  and asks USB for U-Boot. It starts the watchdog for 120 s first (nominal; only in builds with
  `WATCHDOG_AUTOSTART`, which then reloads it), so a session that stalls before U-Boot is up resets
  the board into the ROM instead of hanging until the power is pulled;
- writes the boot chain in the installers' order, each range erased whole, then written one block
  at a time, every block read back and checked against its crc32, and all of them once more at the
  end; the environment is left alone unless `--erase-env` erases both copies;
- refuses before the first erase when a block it would program carries a bad-block marker,
  because U-Boot's `nand write` and `nand read` skip bad blocks and would move the first copy into
  the spare;
- restores partitions from the board's own `nand-backup-ssh.sh` backup with `--backup` and
  `--partition`; stock bytes reach the board from that backup only. A backup's `NAND.SPL*` and
  `NAND.U-Boot` go back only with `--backup-only`, U-Boot first and `NAND.SPL` last;
- prints all of it with `--dry-run` and touches nothing.

Unlike an install, the tool writes every slot even when it already holds the bytes: it repairs a
chain nobody trusts. How to run it per model is in
[`docs/hardware/install-records.md`](../hardware/install-records.md#repairing-the-boot-chain-over-rom-usb).

Alternatives that lost: keeping the Bose kernel (a dead end, and the package would carry Bose's
files); keeping stock bootloaders as a fallback (more code paths to test); a separate ST20 chain
with fixes ported to it (the drift between models this replaces); an ST20 SPL of its own that asked
the micro-B port for U-Boot first (it shipped until 0.1.0-alpha.14; its USB ether stack does not fit
the WLA ROM limit, so it was a second binary, and only the ROM-USB tool answered its ask); one
ROM-USB build per write range (a power cycle, and on the ST20 a busy-pad hold, per range); a generic RAM U-Boot that sources any script (the crc32 compiled in keeps the one build that writes NAND bound to exactly one blob).

## Consequences

- One kernel body serves every model; device trees differ. A boot fix lands once.
- Drivers Bose had as out-of-tree modules (audio, IR, keypad) are SoundTap's own and are proven per model on
  hardware.
- With no Bose fallback copy, a bad bootloader means ROM-USB recovery, so every bootloader change
  is RAM-booted first.
- At every moment of an install a whole chain is on NAND: until the SPLs are done the old first
  U-Boot is untouched, and once they are, the new SPL has the verified spare, which it boots while
  the first copy is torn or Bose's.
- A board with a bad block under the boot chain's data is refused by the ROM-USB tool rather than
  written around.
- Hardware proof is in [`docs/hardware/hardware-test.md`](../hardware/hardware-test.md): the per-model ROM-USB
  restore rows are open; the ST300's ROM was seen on USB (an `AM335x` device, 2026-11-28), its
  restore not. The SPL telling
  the two U-Boots apart, autoboot with `bootdelay=-2` riding out input on UART0 (the ST10, ST20
  and WLA rows), and a first install from stock interrupted between SoundTap's SPL and the first
  copy, have no hardware run.

## Code

- `os/bootloader/build-product-spl.sh`, `os/bootloader/build-uboot.sh`,
  `os/package/soundtap-bootloaders/build-variant.sh`: the SPL and U-Boot builds.
- `os/bootloader/uboot/uboot-2026.07-spl-board.patch`: the shared SPL (watchdog, chip-package
  check, ST20 BCO restart); `os/bootloader/uboot/uboot-2026.07-spl-second-uboot.patch`: the spare and its
  CRC check.
- `app/internal/install/bootloaders.go`: `SecondUBootOffset`, `maxUBootSize`, `bootSlots`,
  `stockBootSlots`, `withoutLostSPLs`, `install.WriteBootloaders`.
- `os/installer/module/installer.c`: the module's boot-chain order and its `bootdelay=-2`.
- `app/internal/web/firmware/firmware_wayback.go`: `installStock`, the way back's order through
  `/api/firmware`, and the environment format it keeps for the rest of the boot;
  `app/internal/flash/recipes.go`: `InstallStockRecipes`, and `noConsoleWait`, written by
  `InstallMainlineRecipes` and put back to Bose's 1 by `InstallStockRecipes`.
- `recovery/scripts/rom-usb-restore.py` and `recovery/scripts/nand-backup-ssh.sh`: the ROM-USB repair.
- `os/tests/boot/test_spl_second_uboot.py` (the SPL's choice on the host),
  `app/internal/install/bootloaders_internal_test.go` (every cut during soundtapd's order, an SPL
  copy on a bad block skipped),
  `app/internal/web/firmware/firmware_wayback_internal_test.go` (every cut of the way back through
  `/api/firmware`), `os/tests/installer/test_installer_offline.py` (every cut in the module's
  order, and `bootdelay=-2` on every model) and `app/internal/flash/install_guard_internal_test.go`
  (the same for soundtapd, and Bose's 1 back on the way back).
