# soundtap-recovery: contributor note

`soundtap-recovery` is the host tool of the `recovery/` component. `detect`, `backup` and
`verify` write nothing; `install`, `rescue` and `restore` erase and write a speaker's NAND. The owner page for backups is
[Backing up a speaker over USB](../owners/usb-backup.md).

## Shape

- `recovery/loader/` is the C/libusb program that does the USB work: RNDIS, BOOTP and TFTP in
  userspace, the SPL to the ROM, a RAM U-Boot to the SPL, and files the board uploads. The tool
  runs it as a child; it does not reimplement any of it.
- `recovery/soundtap_recovery/` is the Python package. It loads `scripts/rom-usb-restore.py` by
  path for the partition table, the SPL checks and the checksum reader, and does not copy them.
  `usb.py` finds `0451:6141` and `0451:d022` with pyusb, `/sys/bus/usb` or `system_profiler`,
  whichever answers; `plan.py` is the dump plan and the parsing of the board's console;
  `session.py` is one ROM session (the first needs the ROM, the later ones follow the board's own reset); `commands.py` is detect, backup and verify; `write.py` is install, rescue and restore; `stu.py`
  reads a `.stu` and `sig.py` checks its `.sig`.
- A **bundle** is a folder of the RAM SPLs and RAM U-Boots, with `SHA256SUMS` and `bundle.json`.
  `recovery/scripts/build-bundle.sh` makes it (Docker, on the build host); the tool refuses a
  bundle whose files differ from its sums or that was built for another dump plan or tool
  version. With `--standalone` the folder carries the tool too, so it runs on a host with no
  checkout and no Docker. The **Recovery bundle** workflow (`.github/workflows/recovery-bundle.yml`)
  builds that standalone folder for a ref on a hosted runner, arm64 or x64, and uploads it as an
  artifact: `soundtap-recovery-<commit>-<arch>.tar` (a tar keeps the executable bits; the folder
  holds a `SOURCE` file naming the commit) and `soundtap-recovery-<commit>-<arch>.SHA256SUMS` over
  every file in it. Its loader is linked against Ubuntu 24.04's libusb and OpenSSL 3; `SOURCE`
  also names their versions and the newest glibc symbol the loader needs. The folder carries
  `NOTICE` and the licence texts of what it holds. release.yml calls the workflow for the release
  commit, x64 and arm64, and `tools/release/recovery_bundle.py` turns the two artifacts into the
  release's `SoundTap-X.Y.Z-recovery-*` assets (RELEASING.md, Assets): it refuses a folder of
  another commit, a loader for another architecture or one that needs a glibc newer than
  Debian 12's 2.36, and a bundle the folder's own tool refuses.

## The dump plan

The RAM U-Boot's bootcmd is fixed at build time, so the plan is too: every partition is cut into
pieces of at most 16 MiB, and consecutive pieces are packed into sessions of at most 64 MiB.
That is the cap, and 60 MiB is the largest session that ran on a Wireless Link: it was done 141 s after the ROM
(the loader's time zero), and the loader watches until 240 s after the SPL's gadget, which is up about 45 s after the ROM, so the watch ends at about 285 s.
The SPL's 120 s watchdog ended none of the sessions that ran, so it is not what sizes them;
`plan.seconds` models a session as 58 s of boot plus 1.4 s per MiB plus 5 s per piece, and a test keeps every
session inside the watch. The 5 s are a pause after each upload: `tftpput` halts U-Boot's gadget, the
`DP-<piece>-sent` line brings it back, and a line printed before the loader has attached again is lost, which
on 2026-12-14 cost a Wireless Link backup its `sent` lines and a crc32. A piece the loader logged as
received whole counts as sent even when the board's line was lost; its length and crc32 still decide. Two read sessions of a later run died 81 to 91 s in, in a second
piece. The likely cause is the loader's abort on an RNDIS message that was not a packet,
which it now skips; that fix has been covered by a unit test, not run on a speaker. A layout of
nine smaller sessions was considered and never ran on hardware, so none is used. A session
that dies loses only its own pieces: the resume path keeps each piece the board said it sent
whose length and crc32 match. The build gets
`SOUNDTAP_UBOOT_NAND_DUMP_OOB=1` and the pieces as `name:offset:length`; it reads each piece with
`nand read.raw` (page and OOB interleaved, 2112 bytes per page) and uploads it with `tftpput`.
Before the first piece it prints `rt_b`, `rt_m` and the SYSBOOT word. The `detect` image reads
only `NAND.Manufacturing-Data`. `python3 recovery/soundtap-recovery bundle-spec` prints every
session; `os/support/check_uboot_ram.py` checks each built image against the same bootcmd.

Two things found on a Wireless Link. Every `tftpput` halts U-Boot's Ethernet gadget, which
returns as a new USB device; the loader's netconsole watch attaches to the next generation and
keeps going to one deadline, so a session of several pieces works. And each session's RAM SPL
differs from the others (it carries the boot command), so the bundle holds one `MLO` per session.
The loader runs as root or with the udev rule in `recovery/loader` (see its README). Run it
natively on the host the speaker is plugged into: under `docker exec` a stop of the tool ends only
the client, the loader in the container keeps the USB device, and a log that just stops cannot say why.
The tool ends every loader log with the loader's exit status.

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

## install, rescue and restore

All three boot the bundle's one **generic RAM U-Boot** (`restore/` in the bundle, built with
`SOUNDTAP_UBOOT_NAND_BLOB=1`) and hand it a blob. The blob starts with a 32-byte header: `SRB1`, its
total length, the length of its body, a reserved word and the body's crc32 as eight hex digits.
The U-Boot sources the script at the front of the body only when the transfer is exactly the
total the header gives, the lengths add up, the total is at most 16 MiB and the crc32 of the body
is the one in the header. So one U-Boot serves every blob, where `SOUNDTAP_UBOOT_NAND_SCRIPT` makes
a U-Boot per blob; the older build and `rom-usb-restore.py` without `--generic-uboot` keep
working the old way (`rom-usb-restore.py --generic-uboot` refuses a model other than the Wireless Link; `soundtap-recovery` serves the generic U-Boot for all four models, its bundle holds one). The script is the one `scripts/rom-usb-restore.py` plans: it checks every block it will
program for a bad-block marker, erases and writes block by block, reads each back, reads all of
it once more, and ends in `RU-complete` and a reset. The U-Boot's `bootcmd` has no `&&` to use,
so the checks nest, and `itest` reads a bare hex number as decimal, so each operand carries
its `0x`.

Before anything is erased the tool reads the board again (`detect`): the model, the board code
and the bad blocks are this speaker's. `rescue` and `restore` check the backup with `verify`,
that its manifest is of the same model and board as the speaker. Every unit of a model has the same board code, so it also compares the manufacturing data the speaker reports (MAC, serial) with the same bytes in the backup, and refuses a backup of another unit. `--other-board` writes other partitions of such a backup on purpose; `NAND.Manufacturing-Data` of another unit is never written. The person types `write`, after the plan
lists every range. A session counts only when the board says `RU-complete`; no marker is
unconfirmed, never done, and the message says to run the same command again or to back the board up.
`write.write_sessions` gives each session `TRIES` (4) attempts: a session erases and writes whole block ranges, so writing it once more is safe, and the sessions before it were confirmed and stay as written. A refused blob (`RU-blob-refused`) or another speaker (`RU-failed-board`) stops at once. A transfer that failed (`RU-fetch-failed`) wrote nothing and counts as an attempt like a silent board. The attempts stay inside one run: a second run starts at session 1 again, because nothing on the board says which sessions hold, and a later session may rewrite ranges the first run already wrote. `--from-session N` starts a write at session N, but only if sessions 1 to N-1 each said `RU-complete` for the same blobs on the same unit (its manufacturing pages) in an earlier run on this host, since the last run that started at session 1 (`write.STATE`, `$XDG_STATE_HOME` or `~/.local/state`, `soundtap-recovery/`); otherwise it refuses before anything is written. The loader's input check and the power command wait 300 s and 120 s, so a loaded host does not end a run with a timeout.
A session that would program a block the speaker reports bad is refused before the typed word.
Each blob's script first checks that the RAM U-Boot read the board code of the speaker the run
read at its start (`itest.s x${rt_b} == x<board>`) and otherwise stops at step `board` before
it reads or erases anything, so a later session never writes another speaker that came up on
the cable.

All four models are written. This follows the owner's ruling that a ROM-USB recovery step
proven on the Wireless Link counts for the ST10, ST20 and ST300 too, with no separate proof per
model. The ST20 differs only in its entry (the R/B# pad, held for every session); with the pad
held the tool works on it. It still prints a warning about the ST20's RAM SPL path before the
plan.

```
sudo recovery/soundtap-recovery install FILE.stu
sudo recovery/soundtap-recovery rescue BACKUP [--other-board]
sudo recovery/soundtap-recovery restore BACKUP --partition Kernel-Ping [--partition ...]
sudo recovery/soundtap-recovery install --boot-chain-only FILE.stu | --images DIR [--erase-env]
```

The SM2 models (ST10, Wireless Link, ST300) come back into ROM USB by themselves after each
session's reset while the cable stays in, so a run of many sessions needs no hands; the ST20
needs its R/B# pad held for each one. A whole install or rescue is several sessions, since a blob
holds at most about 125 distinct blocks.

The RAM U-Boot of a ROM-USB session boots at `bootdelay=-2`, so it never reads UART0, where
nobody is at the other end on any model (ADR 0009). At 0 one stray byte there stopped autoboot
at a prompt, which feeds the watchdog, and the board stayed off USB until its power was cut
(W45: about 1 start in 25 on the Wireless Link, 2026-12-22 and 23). Its gadget also only shows
on USB once it can answer: it used to pull D+ up at bind, ten seconds before anything answered,
and every such start cost the host a failed enumeration (`device descriptor read/64, error
-110`).

As a bound for whatever else might hold it, that U-Boot resets into the ROM 60 s after its gadget's
probe at board init unless a frame sent to its own MAC has come by then (the loader's first is its
ARP reply; a host's own broadcast DHCP or IPv6 traffic does not count) or a TFTP transfer has
completed. A read session also resets when a `tftpput` fails. Only first contact is timed, and the
write sessions check a blob only once its `tftpboot` has worked (RAM can still hold an earlier
boot's blob after a warm reset), so a restore that is writing NAND is never cut off. A write
session that fails (`RU-failed-*`, `RU-blob-refused`) stays in its U-Boot until the power is cut. One whose
transfer failed (`RU-fetch-failed`) wrote nothing, so it resets; the tool ends that session as soon as
it reads the line, and its next try should find the board in its ROM without a power cut (on an
SM2 board; an ST20 boots its NAND unless its pad is held). That is read from the source, not yet
seen on a speaker.

The bound covers first contact only. Once the host has answered (the loader's first ARP reply,
well before the first piece), nothing in the RAM U-Boot times the rest of the session: WDT1 is fed
by U-Boot's own polling loops, and a read session resets by itself only when a `tftpput` fails.
On 2026-12-30, in more than 40 sessions on a Wireless Link with the 1.0.0 candidate's bundle,
one backup session stopped right after a piece: the loader attached too late to U-Boot's next gadget,
that gadget went away again, and from then on the board showed nothing on USB, neither U-Boot's
gadget nor the ROM, until its power was cut. Why the U-Boot stayed silent is not known. A board
that stays silent on USB after a session needs a power cut with the cable in, so that its ROM
takes the next session. Then run the same command again: a backup resumes from the pieces it
kept, and a write writes its sessions again, which is safe because each one erases and writes
whole block ranges. A write session's console stays off until its writes and their read-back are
done, so its gadget only comes back after them; a session lost there has already written, and
the tool still counts it unconfirmed.

The loader then waits for the ROM until 90 s after it served `u-boot.img` and serves the MLO
again on the same port, up to three boots in one run, but only while the marker it waits for
(`DP-end` for a backup, `RU-complete` for a write) is missing and never once U-Boot has asked for
a restore's blob. The tool reads such a run from its last boot. An ST20 boots its NAND after
such a reset unless its pad is held, so there the run fails as before; that is read from the
source, not seen on an ST20. A watch whose U-Boot gadget never shows fails, even one without a
marker, which used to count as a pass.

A netconsole RAM SPL built without `WATCHDOG_AUTOSTART` stops the WDT1 that upstream
`spl_soc_init()` arms just before it jumps to U-Boot, so the SPL's own fetch stays bounded. Only
the ST10 kernel install and the `SOUNDTAP_UBOOT_NO_WATCHDOG=1` lab builds are such builds; detect,
backup and restore keep `WATCHDOG_AUTOSTART`, so their U-Boot feeds WDT1 itself.

Once a run is over, unplug the USB cable (or switch the port's power off): the board leaves the
ROM and starts from NAND without a power cut, as the Wireless Link did on 2026-12-16. If it does
not start within a minute, cut its power for a few seconds. The RAM U-Boot of bundles up to
0.1.0-alpha.33 counts each session as a boot in RTC SCRATCH2, which only a cold reset or a power
cut clears, and our U-Boot on NAND boots an unconfirmed slot by that count (ADR 0010). The next
release's bundle U-Boots do not count (`build-uboot.sh` turns `BOOTCOUNT_LIMIT` off in every build
without the NAND environment), and its installer clears SCRATCH2 when it writes SoundTap's boot
chain: on 2026-12-16 a Wireless Link installed it from Bose right after a rescue by an older
bundle, with no power cut, and came up on SoundTap at count 1. Installing 0.1.0-alpha.33 or older
from Bose after a run still needs the power cut first, because those installers leave the count.

### install FILE.stu

One argument. The file is read once, and every check and image comes from those bytes. The tool checks every CRC the container carries (the package header's, then each
module's header and image CRC, and that the chain ends where the file does) before it touches
the board. A `FILE.stu.sig` next to it must be a SoundTap statement over the file's sha256
that verifies with `release.PublicKey` or `release.ReservePublicKey` (ed25519 checked in plain
Python, `sig.py`); with none the plan says the package is unsigned and goes on, as the USB stick
does. Then the board is read and the package sorted the way the stick's U-Boot sorts one
(`rt_classify`, ADR 0130):

- **SoundTap** (carries `soundtap-rootfs`): the model's `soundtap-kernel.<suffix>`
  (`os/models.json` `module_suffix`) to `NAND.Kernel-Pong`, the UBI image to
  `NAND.File-System-Pong`, both environment copies erased, then the SPL
  (`soundtap-spl.binky`, or `.spotty` on the ST20) to the four SPL copies and
  `soundtap-uboot.binky` to `NAND.U-Boot` and its spare. With no environment SoundTap's U-Boot runs
  its built-in boot, which tries Pong first, and soundtapd rebuilds the environment at its first
  boot (RepairEnv).
- **Bose's update** (one of the stock module chains, and a `ubi.img` whose version tag names this
  board's module and one of its stock variants; an ST20, ST300 or a package of another model is
  refused): stock firmware into the Ping slot with Bose's own boot chain and a stock environment.
  No unit backup is needed. The mapping:

  | Module in the `.stu` | Written to | How it is taken |
  |---|---|---|
  | `MLO` | `NAND.SPL` and its three backups | whole, its declared size (as the stick takes it) |
  | `u-boot.img` | `NAND.U-Boot` +0 and the spare at +0x100000 | cut to its uImage length, CRCs checked |
  | `linuxPatched` | `NAND.Kernel-Ping` | uImage, CRCs checked (`Linub` read as `Linux`) |
  | `ubi.img` | `NAND.File-System-Ping` | the length that is whole 128 KiB blocks, `UBI#` checked |
  | (none) | `NAND.U-Boot-Env` | one 8 KiB copy: Bose's defaults and slot recipes, `bootcmd=run nand_boot` |
  | (none) | `NAND.U-Boot` block 14 | erased |
  | `SoftwareUpdateInstaller`, `ARMUpdate`, `UbootUpdate`, `SCMReset_Update`, `STP_Update`, `CC2540_Update`, `SMSC_Update`, `.bos`, `.bcd`, `.bin` | nothing | the installer and the other chips' firmware stay out |

  Bose's U-Boot sets `variant`, `ethaddr` and the rest from `NAND.Manufacturing-Data` at every
  boot, so the environment carries none of them. `write.BOSE_ENV` is held by a test to
  `rt_stock_defaults` and `rt_stock_recipes` in the stick's U-Boot patch.

The kernel and the UBI image are laid into the slot's good blocks in order, past the bad ones,
the way `nand write` and `ubiformat` lay them. The boot chain cannot move: a bad block there
refuses. The slot comes first and the boot chain last, so a run that stops halfway leaves the
old boot chain in place. `NAND.Manufacturing-Data`, `NAND.Persistent-Storage` and
`NAND.Update-Staging` are never written by `install`. `--boot-chain-only` (or `--images DIR`)
writes only SoundTap's SPL and U-Boot, as before, and `--erase-env` goes only with it. Its
`.stu` gets the same CRC and `.sig` checks first.

### rescue BACKUP

The way back to the unit's own NAND: every partition of a `soundtap-recovery backup` folder,
the boot chain included, except `NAND.Manufacturing-Data`. Blocks the backup's manifest lists
as bad when it was read are not written; a block that has gone bad since refuses before the
typed word. With `--other-board` (a backup of another unit of the same model)
`NAND.Persistent-Storage` stays the speaker's own too. `restore` is the same with a chosen set
of partitions.

## Tests

`recovery/tests/test_soundtap_recovery.py` runs the whole path against `fake_rom_usb_loader.py`,
which plays the loader's command line and the RAM U-Boot's bootcmd against a fake NAND: all
four models, every refusal, a lost piece and the resume, a corrupt transfer, damage `verify`
must name, the bundle checks, and for restore and install the model gate, the typed word, the
blob the loader is given and a board that refuses, fails or says nothing. It never opens USB.
`recovery/tests/test_install.py` builds SoundTap and Bose packages with every CRC set: each
model's kernel and SPL, a flipped byte anywhere, Bose firmware for another model, a `.sig` that
does not verify (and RFC 8032's own vectors), the bad-block placement and refusal, `rescue`
never writing the manufacturing data, and the copies of the release keys, the kernel suffixes
and Bose's environment held to their sources.
`recovery/tests/test_rom_usb_restore.py` runs the built generic bootcmd itself through a small
model of U-Boot's `hush`, `setexpr`, `itest` and `crc32` and shows that a blob that holds writes
what the one-blob build writes and that every broken header is refused with nothing written. They run in
`make test-python` and so in `ck`. What they cannot show is that `nand read.raw` returns the same
OOB bytes `nanddump -o` does on every board, or that U-Boot itself behaves as the model does;
those take a speaker.

## Preview boards

`plan.PREVIEW` holds the boards nobody here owns, `untested` and `preview` in `os/models.json`
alike, by the RAM U-Boot's board code: the tested
model whose boot chain each takes, its module, the name in its manufacturing data and its title.
They are identified, read and backed up like the four tested boards, but their SYSBOOT straps are
unknown, so `identify` reports the strap and does not hold it against a read. `writable_board`
refuses a preview board unless `--preview-board` was given, which only `rescue` and `restore`
pass on; with it, it still refuses another unit's backup (`--other-board`) and a board whose
strap is the other module's known value (an sm2 code reading 0x12, an scm code reading 0x0B).
`install` never passes it.

Two known gaps, both older than the preview rows:

- On the scm module the board code comes from the variant resistor. When no count was sampled
  and the saved environment has no `soundtap_args` (a board still on Bose's software), the RAM
  U-Boot falls back to `spotty` (`rt_scm_variant`). A SoundTouch 30, Portable or scm adapter in
  that state reads as a tested ST20 and is written without `--preview-board`. The tool cannot
  see this; `ST20_WARNING` tells the person to confirm the speaker is a SoundTouch 20.
- On the sm2 module the manufacturing name is checked only when its pages arrived
  (`check_mfg`): a write does not require it. Requiring it would change what the tool does on
  the ST10 and the Wireless Link, so it is left as it is.

## Open

The writing commands have run on a Wireless Link: `restore`, `install` of a SoundTap `.stu`
and `rescue` passed there, and on 2026-12-15 the speaker booted Bose's software after a `rescue`
to a backup of its own taken while it ran stock, and after an `install` of Bose's `.stu` (six
sessions, the cable out afterwards). What is still open:

- A `rescue` to a backup whose Bose environment lacks the NAND places (one taken after the way
  back of 2026-12-05). The backup of 2026-12-15 had them, so `write.with_layout` did not run.
  Why the earlier runs did not boot Bose: Bose's U-Boot sets `variant` and `module_type` itself (the stock environments of the WLA and
  ST300 save neither), but it reads the manufacturing data only from `${fs_manufacturing_address}`; without it the
  magic check fails and it forces `variant=mfg`. The rescue of 2026-12-05 wrote back a backup of a way back that
  predates the layout entries in the way back, whose 14 entries lack it, and the first `install` of Bose's `.stu` (2026-12-04) wrote an
  environment without the NAND places too. `BOSE_ENV` now carries them (`LAYOUT`), a test holds it to the four
  stock environments, and `rescue` and `restore` put the entries a Bose environment in the backup lacks back in
  (`write.with_layout`, only missing keys, only a crc-checked Bose environment).
- A ROM session caught after a soft reboot (`POST /api/reboot` with the USB cable in): the loader used to take SoundTap's
  own gadget, which has the ROM's `0451:6141`, for the ROM, wait 15 s for an MLO request and turn the real ROM away
  (2026-12-14). It now ignores a 6141 without the ROM's two interfaces; that route has not yet run on a speaker.
- The loader's skip of an RNDIS message that is not a packet, and so the read sessions that
  died in a second piece, have not been run on a speaker since the fix.
- The bad-block placement on a board that has a bad block in a slot.
- By the owner's ruling of 2026-12-02 the Wireless Link proof (2026-12-03 and 2026-12-04) counts
  for the ST10, ST20 and ST300, with no run of their own; the ST20 still needs its pad held for
  every session, and the tool keeps its warning about the ST20's RAM SPL path.
