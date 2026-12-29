# Backing up a speaker over USB

`soundtap-recovery` reads a SoundTouch's whole flash memory (NAND) over its micro-USB port and
saves it to a folder on your computer. It works on a speaker that no longer starts, on one that
never ran SoundTap, and on one with no SSH. It tells you which model it found, so a backup is
never labelled with a guess.

`detect`, `backup` and `verify` write nothing to the speaker. Putting a backup back and
installing over USB are described under [Writing a backup back](#writing-a-backup-back). For the
USB-stick route and going back to Bose, see
[Installing SoundTap](install.md).

> [!WARNING]
> A backup holds the speaker's own Bose software and its settings. Keep it on your own computer.
> Never post it, attach it to an issue or upload it anywhere.

## What you need

- A Linux computer with Python 3.11 or newer: a PC (x64) or a Raspberry Pi or other 64-bit ARM
  computer (arm64) on Debian 12, Raspberry Pi OS bookworm, Ubuntu 24.04 or newer. A 32-bit
  Raspberry Pi OS does not work.
- The rescue bundle from the release (see [Getting the tool](#getting-the-tool)). It needs no
  Docker and no copy of the SoundTap source.
- libusb 1.0 and OpenSSL 3 on the computer: `sudo apt install libusb-1.0-0 libssl3` on Debian
  and Raspberry Pi OS (`libssl3t64` on Ubuntu 24.04). Most systems have both already.
- A plain micro-USB data cable. **Not** an OTG adapter: the speaker has to be the device, the computer the host.
- About 300 MB of free disk space for the backup, and a few minutes per power cycle: the whole
  flash takes five rounds of switching the speaker on.

## Getting the tool

Every SoundTap release from 1.0.0 on, and every alpha made since 2026-12-30, has these files under **Assets** on its
[release page](https://github.com/stein155/soundtap/releases), where `X.Y.Z` is the version:

| File | What it is |
| --- | --- |
| `SoundTap-X.Y.Z-recovery-linux-x64.tar` | the tool for a Linux PC |
| `SoundTap-X.Y.Z-recovery-linux-arm64.tar` | the tool for a Raspberry Pi or other 64-bit ARM Linux computer |
| `SoundTap-X.Y.Z-recovery.SHA256SUMS` | the checksums of the files of the bundle |
| `SoundTap-X.Y.Z-recovery-sources.tar` | the source of the tool and of the U-Boot images in it |
| `SoundTap-X.Y.Z-recovery.cdx.json` | the list of what the bundle is made of (an SBOM) |

Download the tar for your computer and the `.SHA256SUMS` file into one folder (`uname -m` prints
`x86_64` on a PC and `aarch64` on a 64-bit Pi), then check the download and unpack it:

```sh
sha256sum -c --ignore-missing SoundTap-X.Y.Z-recovery.SHA256SUMS
tar -xf SoundTap-X.Y.Z-recovery-linux-arm64.tar
cd soundtap-recovery
```

`sha256sum` has to print `OK` for the tar; stop if it prints `FAILED`. With the
[GitHub CLI](https://cli.github.com) you can also check that the tar was built by SoundTap's own
release workflow:
`gh attestation verify SoundTap-X.Y.Z-recovery-linux-arm64.tar -R stein155/soundtap --signer-workflow stein155/soundtap/.github/workflows/release.yml`.
The folder `soundtap-recovery` is the whole tool. Every command below runs in it, as
`./soundtap-recovery`. The tool checks its own images against the folder's `SHA256SUMS` before
it uses them, and `SOURCE` in the folder names the commit it was built from.

On macOS there is no ready-made bundle. Build the loader from the release's
`SoundTap-X.Y.Z-recovery-sources.tar`: `brew install libusb pkg-config`, unpack it with
`tar -xf`, run `make -C SoundTap-X.Y.Z-recovery-sources/recovery/loader`, and copy the
`rom-usb-loader` it made over the one in the `soundtap-recovery` folder from the x64 or arm64 tar.

The loader has to open the speaker's USB device, so run the commands with `sudo`. To run them
without it, install the folder's udev rule once, which gives the members of the group
`soundtap-usb` access, then log out and in again:

```sh
getent group soundtap-usb >/dev/null || sudo groupadd --system soundtap-usb
sudo usermod -aG soundtap-usb "$USER"
sudo install -m 0644 70-soundtap-rom-usb.rules /etc/udev/rules.d/70-soundtap-rom-usb.rules
sudo udevadm control --reload-rules
```

## Getting the speaker into ROM USB mode

Every speaker has a mask ROM in its processor that can take software over USB. It only does so
at power-on, and how you get there depends on the model. `soundtap-recovery entry <model>`
prints these steps again.

| Model | How |
| --- | --- |
| **SoundTouch 10** | Plug the cable into the micro-B service port and into the computer, then power the speaker on. |
| **Wireless Link** | Plug the cable into its USB port and into the computer, then power it on. |
| **SoundTouch 300** | Plug the cable into the micro-USB port and into the computer, then power the bar on. Unplug the cable for a normal restart, or the bar stays in ROM USB mode. |
| **SoundTouch 20** | The ST20 asks its flash first, so the BUSY pad has to be held. **This means opening the speaker and probing a test pad; it is not an everyday job.** See below. |

### SoundTouch 20: the BUSY pad

1. Open the speaker. Keep the flat cable J607 to the amplifier board connected: without it the Wi-Fi module gets no power.
2. On the back of the Wi-Fi module (412568), behind the flash chip U402, there is a field of round test pads. Pad 9 is the BUSY line (R/B#).
3. Set a multimeter to its 2000 µA range. Black lead on the shield frame, red lead on pad 9. The meter limits the current if the probe slips.
4. Plug the cable into the computer, power the speaker on and keep the probe on pad 9 for about 3 seconds. After that nobody has to hold anything.
5. Run the commands below as for any other speaker.

> [!WARNING]
> **Never connect pad 4 to ground.** It is the flash chip's 1.8 V supply, and pad 9 is pulled up to it.

The computer sees the speaker as `0451:6141` ("AM335x USB"). The tool waits for it.

## The three commands

```sh
sudo ./soundtap-recovery detect
sudo ./soundtap-recovery backup ~/soundtouch-backup
./soundtap-recovery verify ~/soundtouch-backup
```

**detect** brings the speaker up far enough to ask it what it is, and prints the model:
Wireless Link, SoundTouch 10, SoundTouch 20 or SoundTouch 300. It decides from the speaker's own
board code, its boot straps and its manufacturing data, and stops if they disagree or if the
board is one the tool does not know. It never takes your word for the model.

**backup** reads every partition of the flash, including the spare bytes next to each page
(the OOB area), in several sessions. You put the speaker into ROM USB mode once, at the start: after each session the speaker resets itself back into it and the tool carries on, so no further unplugging is needed. If a speaker does not come back by itself within a few minutes, the tool says so and asks for a power cycle; run the same command again. A
piece that does not arrive whole is never kept: the tool compares a checksum the speaker
computed with one it computes itself. If something goes wrong halfway, run the same command
again and it carries on where it stopped. The folder holds:

- `mtdN-<name>.oob`, one file per partition, in the form the repository's restore script reads;
- `SHA256SUMS`, a checksum per file;
- `manifest.json`: the model, the board, the bad blocks the flash reported, the tool version and
  the SHA-256 of every partition.

The ST10 needs no SSH for this, and an ST10 on Bose's own software can be backed up before
anything is installed.

**verify** checks a backup folder against its manifest without touching a speaker: sizes,
checksums, the partition table and that the model fits the board. Run it before you rely on a
backup, and again after you copy it somewhere.

Add `--power-cycle CMD` to `detect` and `backup` if a smart plug or a USB hub switch can power
the speaker: the tool then runs `CMD off` and `CMD on` itself for the first session too.

## Writing a backup back

`soundtap-recovery rescue BACKUP` writes the whole backup back to the speaker it came from, its boot chain included; `soundtap-recovery restore` writes chosen partitions of it. A rescue to a stock backup brings back Bose's software. Keep the backup. A write is many sessions of a few minutes each; the tool tries a session that the board does not confirm up to four times by itself and says so, and if it still stops, run the same command again. They read the speaker first and refuse a backup of another model or another unit, because every unit of a model has the same board code and only its own manufacturing data (the part that holds its MAC and serial) tells one from another. One limit follows: a speaker whose own manufacturing partition is damaged cannot get that partition back from its own backup, because the damaged pages no longer match and the tool refuses. A speaker never receives another unit's manufacturing data.

`soundtap-recovery install FILE.stu` puts software on a speaker that no longer starts: SoundTap from a SoundTap `.stu`, or Bose's own firmware from Bose's SoundTouch update `.stu` for that model. It reads the model from the speaker, checks the file (and its `.sig`, when there is one) and refuses a file for another model. It never writes the speaker's manufacturing data or its settings. When it is done, unplug the USB cable and the speaker starts; if it does not start within a minute, power it off and on.

## When it does not work

| What you see | What to try |
| --- | --- |
| No `0451:6141` within 60 s | A plain data cable straight into the computer, not an OTG adapter or a charge-only cable. Plug it in before you power the speaker on. On the ST20, the BUSY pad has to be held. |
| `0451:d022` is on the bus already | The speaker is still running a step of an earlier run. Switch it off and on again. |
| The loader has no permission to open the USB device | Run the command with `sudo`. |
| Unknown board | The tool refuses boards it does not know: nothing was read. Tell us the board name it printed. |
| The speaker did not get as far as telling who it is | On a speaker that might be an ST20, hold the BUSY pad first. Otherwise switch it off and try again. |
| A piece failed its checksum | Run `backup` again with the same folder. A second fail points at the cable or the port. |

## Untested and preview models

The tool also reads the models SoundTap has [not been tested on yet](compatibility.md#not-tested-yet)
and the previews: the SoundTouch 20 and 30 Series III, the SoundTouch 30, the SA-5, the Portable and
the SoundTouch adapters. It treats them alike. `detect` names the model and calls it a preview; `backup` takes its NAND as for any other speaker. `install`
refuses them, and `rescue` and `restore` write one only with `--preview-board`, and only from
that speaker's own backup.

A speaker the tool calls a SoundTouch 20 can be a SoundTouch 30, a Portable or an older adapter
that still runs Bose's software: the tool cannot always tell these apart. Before a write, check
that the speaker in front of you is a SoundTouch 20.

## Models

The four supported models share the same processor and the same ROM, and the tool works the
same on each. The SoundTouch 20 differs in one step only: its BUSY pad has to be held to reach
ROM USB mode.
