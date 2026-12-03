# soundtap-recovery: contributor note

`soundtap-recovery` is the host tool of the `recovery/` component. Phase 1 has `detect`,
`backup` and `verify`; it writes no NAND. The owner page is
[Backing up a speaker over USB](../owners/usb-backup.md).

## Shape

- `recovery/loader/` is the C/libusb program that does the USB work: RNDIS, BOOTP and TFTP in
  userspace, the SPL to the ROM, a RAM U-Boot to the SPL, and files the board uploads. The tool
  runs it as a child; it does not reimplement any of it.
- `recovery/soundtap_recovery/` is the Python package. It loads `scripts/rom-usb-restore.py` by
  path for the partition table, the SPL checks and the checksum reader, and does not copy them.
  `usb.py` finds `0451:6141` and `0451:d022` with pyusb, `/sys/bus/usb` or `system_profiler`,
  whichever answers; `plan.py` is the dump plan and the parsing of the board's console;
  `session.py` is one power cycle; `commands.py` is detect, backup and verify.
- A **bundle** is a folder of the RAM SPLs and RAM U-Boots, with `SHA256SUMS` and `bundle.json`.
  `recovery/scripts/build-bundle.sh` makes it (Docker, on the build host); the tool refuses a
  bundle whose files differ from its sums or that was built for another dump plan or tool
  version. With `--standalone` the folder carries the tool too, so it runs on a host with no
  checkout and no Docker.

## The dump plan

The RAM U-Boot's bootcmd is fixed at build time, so the plan is too: every partition is cut into
pieces of at most 16 MiB, and consecutive pieces are packed into sessions of at most 64 MiB
(the SPL's watchdog is 120 s, and a session that is not done by then is lost). The build gets
`SOUNDTAP_UBOOT_NAND_DUMP_OOB=1` and the pieces as `name:offset:length`; it reads each piece with
`nand read.raw` (page and OOB interleaved, 2112 bytes per page) and uploads it with `tftpput`.
Before the first piece it prints `rt_b`, `rt_m` and the SYSBOOT word. The `detect` image reads
only `NAND.Manufacturing-Data`. `python3 recovery/soundtap-recovery bundle-spec` prints every
session; `os/support/check_uboot_ram.py` checks each built image against the same bootcmd.

Two things found on a Wireless Link. Every `tftpput` halts U-Boot's Ethernet gadget, which
returns as a new USB device; the loader's netconsole watch attaches to the next generation and
keeps going to one deadline, so a session of several pieces works. And each session's RAM SPL
differs from the others (it carries the boot command), so the bundle holds one `MLO` per session.
The loader only runs as root: on the Pi the bench runs it in a container with the USB bus
mounted, using a loader built for that container's Debian release.

Model by board: `rhino` is the ST10, `binky` the WLA, `ginger` the ST300 (all on module `sm2`,
SYSBOOT low bits `01011b`) and `spotty` the ST20 (module `scm`, `10010b`). Anything else is
refused, and so is a board whose parts disagree.

## Tests

`recovery/tests/test_soundtap_recovery.py` runs the whole path against `fake_rom_usb_loader.py`,
which plays the loader's command line and the RAM U-Boot's bootcmd against a fake NAND: all
four models, every refusal, a lost piece and the resume, a corrupt transfer, damage `verify`
must name, and the bundle checks. It never opens USB. It runs in `make test-python` and so in
`ck`. What it cannot show is that `nand read.raw` returns the same OOB bytes `nanddump -o` does
on every board; the read-only hardware run compares them.

## Open for phase 2

Restore and the bootchain install reuse the same bundle, session and plan code. They need the
generic RAM U-Boot of the proposal (a blob that carries its own length and checksum, no build
per run), the ST20 SPL proven through this loader, and a WLA write proof before any other model.
