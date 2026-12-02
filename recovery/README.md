# Recovery

Developer recovery for a SoundTouch whose boot chain is damaged, and the NAND backup that must
exist before any bootloader work. This is not owner recovery: owners use the USB stick
([the contract, recovery invariant](../CONTRIBUTING.md#recovery-invariant)). Nothing here goes into
the image or the STU.

| Path | Reads or writes | What it is |
| --- | --- | --- |
| `scripts/nand-backup-ssh.sh` | reads | A full NAND backup including OOB over root SSH (alpha image). |
| `scripts/rom-usb-restore.py` | writes | Repairs the boot chain over mask-ROM USB, for `--model st10\|st20\|wla\|st300`; `--dry-run` first. |
| `scripts/rom-usb-read.sh` | reads | Reads one NAND range back over ROM USB (WLA; the ST10 unproven), to check a restore. |
| `loader/` | neither | The C/libusb ROM-USB loader the scripts drive ([README](loader/README.md)). |
| `tests/` | | Tests of the scripts. |

What each model has proven is in
[Developer recovery tools](../docs/hardware/install-records.md#developer-recovery-tools).
