# Recovery

`soundtap-recovery` and the developer recovery tools for a SoundTouch whose boot chain is
damaged, and for the NAND backup that must exist before any bootloader work. Owners use the USB
stick for their own recovery
([the contract, recovery invariant](../CONTRIBUTING.md#recovery-invariant)); nothing here goes
into the image or the STU.

## soundtap-recovery

One tool for Linux (the Pi included) and macOS: plain Python 3.11, libusb for the loader, no
Docker, no checkout when run from a release bundle. Each release carries that bundle for Linux
x64 and arm64 (`SoundTap-X.Y.Z-recovery-linux-<arch>.tar`); on macOS the loader is built from
source.

```sh
recovery/soundtap-recovery detect                 # boot the RAM U-Boot, read the model from the board
recovery/soundtap-recovery backup  DIR            # the whole NAND with OOB, manifest and sums
recovery/soundtap-recovery verify  DIR            # check a backup against its manifest
recovery/soundtap-recovery entry   [model]        # how to get a model into ROM USB mode
recovery/soundtap-recovery install FILE.stu     # write SoundTap or Bose's firmware from a .stu (erases NAND)
recovery/soundtap-recovery rescue  DIR            # write a whole backup back, boot chain included (erases NAND)
recovery/soundtap-recovery restore DIR --partition P   # write chosen partitions of a backup back (erases NAND)
```

detect, backup and verify write no NAND; install, rescue and restore write it, never the manufacturing data. They have been run on a Wireless Link only (2026-12-05: boot-chain install, install of a `.stu`, restore and rescue back to a SoundTap backup each ended with the speaker starting; a rescue to a stock Bose backup restored the NAND byte for byte, but a stock Bose boot was not observed); the other models are open, and a run needs several tries on a loaded host. The untested boards (Series III, SoundTouch 30) and the preview boards (SA-5, Portable, the adapters), all "preview" to this tool, are read: detect names them and reports their SYSBOOT value, which nobody has confirmed, and backup takes their NAND. Nothing is written to one unless rescue or restore is given `--preview-board`, and then only its own backup (`--other-board` is refused on a preview board, and so is one whose straps are the other module's); install never writes one. A board the tool names `spotty` is not always a SoundTouch 20: an scm board whose variant resistor was not read, and which still runs Bose's software, reports the same, so a SoundTouch 30, a Portable or an scm adapter can read as one. The tool says so before a write; go on only if the speaker is a SoundTouch 20. The owner page is
[Backing up over USB](../docs/owners/usb-backup.md), the design is in the
[contributor note](../docs/contributors/recovery-tool.md). A bundle of RAM images comes from
`scripts/build-bundle.sh`, or without a build host from the **Recovery bundle** workflow
(`.github/workflows/recovery-bundle.yml`, dispatched with a ref and an architecture; release.yml
calls it for every release).

## Layout

| Path | Reads or writes | What it is |
| --- | --- | --- |
| `soundtap-recovery`, `soundtap_recovery/` | reads; install, rescue and restore write | The commands (Python). |
| `loader/` | neither | The C/libusb ROM-USB loader the commands and scripts drive ([README](loader/README.md)). |
| `scripts/build-bundle.sh` | reads | Builds the bundle of RAM SPLs and RAM U-Boots (Docker; on the build host). |
| `scripts/nand-backup-ssh.sh` | reads | A full NAND backup including OOB over root SSH (alpha image). |
| `scripts/rom-usb-restore.py` | writes | Repairs the boot chain over mask-ROM USB, for `--model st10\|st20\|wla\|st300`; `--dry-run` first. |
| `scripts/rom-usb-read.sh` | reads | Reads one NAND range back over ROM USB (all four; the ST20 with its R/B# pad held), to check a restore. |
| `tests/` | | Tests of all of it (`make test-python`). |

What each model has proven is in
[Developer recovery tools](../docs/hardware/install-records.md#developer-recovery-tools).
