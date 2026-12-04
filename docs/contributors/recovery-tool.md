# soundtap-recovery: contributor note

`soundtap-recovery` is the host tool of the `recovery/` component. `detect`, `backup` and
`verify` write nothing; `restore` and `install` erase and write the Wireless Link's NAND and no
other speaker's. The owner page for backups is
[Backing up a speaker over USB](../owners/usb-backup.md).

## Shape

- `recovery/loader/` is the C/libusb program that does the USB work: RNDIS, BOOTP and TFTP in
  userspace, the SPL to the ROM, a RAM U-Boot to the SPL, and files the board uploads. The tool
  runs it as a child; it does not reimplement any of it.
- `recovery/soundtap_recovery/` is the Python package. It loads `scripts/rom-usb-restore.py` by
  path for the partition table, the SPL checks and the checksum reader, and does not copy them.
  `usb.py` finds `0451:6141` and `0451:d022` with pyusb, `/sys/bus/usb` or `system_profiler`,
  whichever answers; `plan.py` is the dump plan and the parsing of the board's console;
  `session.py` is one power cycle; `commands.py` is detect, backup and verify; `write.py` is restore and install.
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

## restore and install

Both boot the bundle's one **generic RAM U-Boot** (`restore/` in the bundle, built with
`SOUNDTAP_UBOOT_NAND_BLOB=1`) and hand it a blob. The blob starts with a 32-byte header: `SRB1`, its
total length, the length of its body, a reserved word and the body's crc32 as eight hex digits.
The U-Boot sources the script at the front of the body only when the transfer is exactly the
total the header gives, the lengths add up, the total is at most 16 MiB and the crc32 of the body
is the one in the header. So one U-Boot serves every blob, where `SOUNDTAP_UBOOT_NAND_SCRIPT` makes
a U-Boot per blob; the older build and `rom-usb-restore.py` without `--generic-uboot` keep
working the old way. The script is the one `scripts/rom-usb-restore.py` plans: it checks every block it will
program for a bad-block marker, erases and writes block by block, reads each back, reads all of
it once more, and ends in `RU-complete` and a reset. The U-Boot's `bootcmd` has no `&&` to use,
so the checks nest, and `itest` reads a bare hex number as decimal, so each operand carries
its `0x`.

Before anything is erased the tool reads the board again (`detect`), refuses any model but the
Wireless Link, and for `restore` checks the backup with `verify`, that its manifest is a Wireless
Link's and that it is the board the speaker reports. Every Wireless Link has the same board code, so `restore` also compares the manufacturing data the speaker reports (MAC, serial) with the same bytes in the backup, and refuses a backup of another unit. `--other-board` writes other partitions of such a backup on purpose; `NAND.Manufacturing-Data` of another unit is never written. The person types `write`, after the plan
lists every range. A session counts only when the board says `RU-complete`; no marker is
unconfirmed, never done, and the message says to run the same command again or to back the board up.

```
sudo recovery/soundtap-recovery restore BACKUP --partition Kernel-Ping [--partition ...]
sudo recovery/soundtap-recovery install --images DIR | --stu FILE [--erase-env]
```

`restore` writes the named partitions back from a `soundtap-recovery backup` folder, which
includes the boot chain (that is the full way back to the board's own NAND). `install` writes
the release's boot chain: the SPL copies and the U-Boot.

## Tests

`recovery/tests/test_soundtap_recovery.py` runs the whole path against `fake_rom_usb_loader.py`,
which plays the loader's command line and the RAM U-Boot's bootcmd against a fake NAND: all
four models, every refusal, a lost piece and the resume, a corrupt transfer, damage `verify`
must name, the bundle checks, and for restore and install the model gate, the typed word, the
blob the loader is given and a board that refuses, fails or says nothing. It never opens USB.
`recovery/tests/test_rom_usb_restore.py` runs the built generic bootcmd itself through a small
model of U-Boot's `hush`, `setexpr`, `itest` and `crc32` and shows that a blob that holds writes
what the one-blob build writes and that every broken header is refused with nothing written. They run in
`make test-python` and so in `ck`. What they cannot show is that `nand read.raw` returns the same
OOB bytes `nanddump -o` does on every board, or that U-Boot itself behaves as the model does;
those take a speaker.

## Open

Neither command has written a speaker yet. The first run is on the Wireless Link, with a
backup of it in hand, and ST10 and ST300 follow only after it passes. The ST20 needs its SPL
proven through this loader first.
