# Production hardware test

Mandatory per-model spare-device checklist. QEMU cannot approve a release. Test the exact
SHA-256 artifact intended for publication. A release candidate is a production image in a
closed speaker: no SSH ([ADR 0119](../decisions/0119-no-ssh-in-production.md)) and no serial
console anyone can capture. What a console would show comes from the HTTP API instead:

- the previous boot's kernel console as ramoops kept it, and how that boot ended, in the
  support archive (`GET /api/debug?download=1`, `last-boot/`), after a warm reboot; this is
  each hardware report's serial log ([RELEASING.md](../../RELEASING.md#hardware-approval));
- the running boot's slot, U-Boot boot count, confirmation, the previous boot's end and the
  SPL and U-Boot on NAND by SHA-256 in `GET /api/health` (`boot`);
- the scripts in [`tools/hil/`](../../tools/hil/), which install, reboot and roll back over
  HTTP with a key held on the speaker for each step.

On a development bench with a console attached (ST10 UART3, `ttyS3` on mainline, `ttyO3` on
stock), keep it attached through first boot as well.

## Session authorization

This document is a plan, not authorization. Start each session read-only. Before each category,
obtain explicit permission for that exact category and record it in the test notes:

1. Installing the named candidate STU through the specified route below, including its
   actual bootloader write set and, on ST20, the bundled BCO app installation.
2. Playing named audio sources or notification clips at the agreed volume.
3. Rebooting or power-cycling for the specified boot-count test.
4. Running the specified recovery route with its named SoundTap or stock input.
5. Making boots go unconfirmed for the boot-count rollback (`tools/hil/rollback-check.sh`).
6. Changing presets, settings, Wi-Fi credentials or other persistent state.

Permission for one category does not authorize another. Stop after any unexpected storage,
recovery, boot, temperature or audio result. Bootloader and BCO app writes need the explicit
permissions and proven recovery plan in [the contract](../../CONTRIBUTING.md#the-contract); on
every model each mtd0–mtd4 write needs a fresh explicit approval immediately before it. Never
write BCO memory or BFL/BSL. A test on one model cannot approve another.

## Select the install and recovery scenario

- **First install from stock:** submit the candidate to stock `:17008`. Record replacement
  of the shared SCM SPL/U-Boot as well as the inactive kernel/rootfs. On ST20 account for
  the automatic bundled BCO app install after boot and loss of the old BCO network path.
- **SoundTap update:** use the signed `/api/firmware` route. Kernel/rootfs go to the inactive
  slot; shared bootloaders are written only if different. Establish the actual write set
  before seeking permission; a version update is not necessarily a rootfs-only update.
- **SoundTap USB-stick recovery:** with working SPL/U-Boot, test the model's gesture with a
  SoundTap `Update.stu` and with Bose's `Update.stu` for that model; no `.sig` (ADR 0130). The
  U-Boot path checks every CRC and reads the file twice to the same SHA-256 before it selects
  anything. A SoundTap package writes `soundtap-rootfs` (with its `/boot` files); Bose's file
  writes Bose's kernel and rootfs, then Bose's SPL and U-Boot where they differ. The Bose run
  writes `mtd0`-`mtd4`: it needs that board's full NAND backup and its ROM-USB route checked
  first, like any bootloader change.
- **Return to stock:** use the model-specific procedure and separately approved input in
  [Going back to Bose](install-records.md#going-back-to-bose). This changes shared bootloaders;
  ST20 needs its stock BCO app restored separately. Test subsequent stock boot explicitly.
- **Damaged boot chain:** ROM-USB and the board's verified NAND backup are development
  recovery tools. Record the model-specific entry and restore plan; USB enumeration alone
  does not prove NAND restoration. Never manufacture a fault without separate permission.

## Read-only preflight

Complete this before requesting any destructive permission:

1. Confirm the spare model and immutable variant/module type; for ST10, `rhino` / `sm2`.
2. Record firmware, active Ping/Pong slot and the boot chain: on a production candidate from
   `GET /api/health` (`boot.slot`, `boot.bootloader`, `boot.ubootCount`, `boot.resetCause`) and the support
   archive (`debug.txt`, the kernel log's MTD partition table); on stock firmware from its own
   info pages. Over a serial console only on a development bench that has one.
3. Verify `Update.stu` with `stu_check.py accept` and `recovery-mainline`; record its SHA-256.
4. Verify the named recovery inputs, FAT/FAT32 stick where relevant, board backup and
   model-specific USB restore tools required by the selected scenario.
5. Save the support archive (`GET /api/debug?download=1`, one press) as the preflight record;
   its `last-boot/` holds the previous boot's kernel console and how it ended. A development
   bench with a console (ST10 UART3, 115200 baud) captures it as well. Do not reboot or
   power-cycle during preflight.
6. Back up persistent `mtd10` read-only and record its hash and restore procedure. This needs
   root SSH (`recovery/scripts/nand-backup-ssh.sh`), so it runs on a development image before
   bootloader work; a production candidate has no route to it, and its preflight relies on the
   board's earlier backup.
7. Compare candidate and installed bootloader bytes; record which shared copies would change.
   Confirm the kernel/rootfs write target is the inactive slot. Do not assume A/B protects
   the shared boot chain.

## A. Boot, storage and rollback

After explicit candidate-install permission, install through the selected route. Do not use direct
NAND writes. Obtain separate reboot/power-cycle permission before boot-count testing and separate
persistent-state permission before changing presets, settings or Wi-Fi.

1. Record the running slot immediately before installation and prove it is not the write target.
2. Confirm U-Boot loads the model's device tree (`/boot/rhino_sm2.dtb` on ST10; see
   [`flash/recipes.go`](../../app/internal/flash/recipes.go) for the other variants) and Linux
   executes `/init` without panic.
3. Confirm `mtd10` mounts as `ubi1:persistent_volume` on `/mnt/nv`; volatile fallback is a fail.
4. Save `dmesg`; no module vermagic, unknown symbol, UBI or UBIFS errors, or unexpected firmware-load errors, are allowed. Every model can log `Direct firmware load for regulatory.db failed with error -2` before the root filesystem; soundtapd reloads it. The ST10, Wireless Link and ST300 also log one expected failed load of `wl1271-nvs.bin` (no NVS file is shipped); a failed load of `wl18xx-conf.bin` is a fail.
   `/proc/sys/kernel/modules_disabled` reads `1` and the log says `module loading closed`
   ([ADR 0132](../decisions/0132-modules-locked-after-boot.md)); on the ST300 the CPSW modules are in
   `/proc/modules` and its wired port still takes a lease.
5. Cold boot three times and warm reboot three times. After each, `GET /api/health` shows
   `boot.ubootCount` 1 and no warning about it: above 1 an earlier start of that boot hung or
   was cut before its confirm and the watchdog or a power cut started it again
   ([ADR 0010](../decisions/0010-ab-slots-boot-confirm-rollback.md)). Expected: when
   soundtapd is killed (`kill $(pidof soundtapd)`) the kernel logs
   `watchdog: watchdog0: watchdog did not stop!`. soundtapd never closes the watchdog with the
   magic `V`, so a crashed or killed daemon leaves it counting and the next one takes it over
   ([ADR 0052](../decisions/0052-soundtapd-lifecycle.md)); it is not a fault.
6. Write presets/settings/Wi-Fi, boot each A/B slot, and confirm identical persistent state.
7. After separate recovery permission, exercise the selected USB-stick or stock-return
   scenario. Record the observed gesture, installed payload and subsequent boot; a stock
   chord measurement does not validate SoundTap's U-Boot implementation.
8. After separate reboot permission, prove the boot-count rollback (`bootcount-rollback`) with
   `tools/hil/rollback-check.sh <ip> <file.stu>` over HTTP (it installs the candidate into the other slot, then cuts the power on each boot before its confirm; a power cut counts only on an unconfirmed install): boots of the slot under test that never confirm
   send U-Boot to the other slot past `bootlimit` (4), soundtapd there selects it, and it stays
   selected on the next reboot (`GET /api/health`, `boot.slot`). Both slots must hold a boot
   chain-compatible SoundTap: on the alpha route install the candidate twice first; the
   production route installs it itself, so only the running slot must be SoundTap. Do not assume the other slot
   is still stock or that stock will boot under SoundTap's loaders. A U-Boot environment
   change over a serial console is development work, not a release check.

## Safety rules (every session)

- **Never exceed the current authorization.** Outside an explicitly approved install or rollback
  step: no firmware flash, STU install, partition/bootloader/NAND write or destructive sysfs.
- **Back up first, restore after.** Snapshot and put back exactly as found: volume,
  source / now-playing, `/etc/asound.conf`, SSH on/off state, and any temp files or
  processes you started. Include any writes or restarts needed for restoration in the
  session authorization; record anything that could not be restored.
- **Low volume.** Keep the speaker at 3% or less throughout — a remote tester cannot hear it.
- **SSH state.** (Alpha images only; production has no SSH.) If SSH is off, it stays off
  afterwards. Prefer on-box diagnostics over a shell: `GET http://<speaker>/api/debug` returns version, audio-arbiter state
  (source/snapcast FIFOs, `/etc/asound.conf` mode, mute GPIO, current source) and
  tailed logs — paste that instead of poking sysfs by hand.

## B. Audio arbiter

Precondition: `/api/debug` shows `source bus: … (fifo ok)`, `asound:` first
line pointing at the bus config.

1. **Single-writer sanity** — play a TuneIn preset. Confirm audio out and exclusive ownership
   of the physical playback device. On mainline, soundtapd's Mixer feeds its supervised
   `aplay`, which opens the model's ALSA card; on the WLA soundtapd opens `hw:0,0` itself and
   falls back to `aplay` only if that open fails. Source daemons and Snapclient must not open
   that card. On the legacy raw path, soundtapd itself writes `/dev/snd/snd_shelby`. Record
   the selected device, format, rate and owning process ([ADR 0012](../decisions/0012-single-dac-writer.md)).
2. **Duck + restore** — with TuneIn playing, `POST /api/speaker/notify` a short clip.
   Expect: source dips (~-14 dB), clip plays over the top, source ramps back to full. No
   click/cut, no stuck-ducked state after the clip ends.
   Repeat with a URL that returns HTTP 404. The API returns 502 and the source stays at its
   listening volume.
3. **DAC pacing and rate** — during (1), check for stutter, wrong pitch or speed and record
   the requested sink format/rate and the card's actual `hw_params`. The current ALSA sink
   is paced by blocking writes to `aplay`; the legacy raw sink uses the Mixer timer
   ([`audio_sink.go`](../../app/cmd/soundtapd/audio_sink.go)). The source bus is S16_LE at
   48 kHz; the ST10/ST20/WLA mainline `plughw:0,0` sink path selects S32_LE at 46875 Hz
   (ST20 opens `hw:0,0`). A playback fault needs investigation; it does not by itself
   identify a pacing bug or justify a configuration change during the test.
4. **No permanent silence on a gap** — play TuneIn, switch to another source and back, or
   let a source stop. Audio must resume; the bus must not go silent forever (regression
   guard for the O_RDWR feeder fix).
5. **AUX latency** — select AUX with a loopback cable or a known signal on the AUX in.
   `aux capture started` logs the sizes and the worst-case `budget`, `DAC reopened` the ring
   aplay was asked for, `/proc/asound/card0/pcm0p/sub0/hw_params` the ring the card took. Over
   10 minutes `underruns_delta` stays 0 and the log has no `aplay` underrun line (`counters` in
   `GET /api/health`: `bufferUnderruns` and `alsaUnderruns` do not move); measure the
   delay end to end on the loopback recording, and check it for a transient where the
   source switches into and out of AUX from a playing source.

## C. Source lifecycle

1. **Release** — TuneIn station playing → start AirPlay → stop AirPlay. Expect: standby;
   an ended external session must not restart an interrupted stream unexpectedly.
2. **Bluetooth link loss** — Bluetooth playing, then take the phone out of range. Expect: the
   source stays BLUETOOTH, paused; playback resumes when the phone is back, and the idle
   auto-off ends the wait. Standby from Bluetooth then wakes on Bluetooth, paused.
3. **Stale stop** — TuneIn → AirPlay → Bluetooth (selected) → AirPlay session's late
   "stop" arrives. Expect: still on Bluetooth (the stale stop is ignored).
4. **Exclusivity** — only one music source drives the amp at a time; starting a new source
   silences the previous (no two streams mixed).
5. **Bluetooth disconnect** — Bluetooth playing, then disconnect the speaker on the phone (or
   turn the phone's Bluetooth off). Expect: about 5 s later the speaker fades out and goes to
   standby as from the power key. Reconnecting within those 5 s keeps Bluetooth; a disconnect
   while another source plays, while the speaker follows a group, or during an update changes
   nothing.

## D. Snapcast multi-room

1. Confirm Snapserver, soundtapd and the local Snapclient remain supervised after killing
   each process in turn; audio and the web UI must recover without rebooting. In standby
   with no group no Snapclient runs; it starts at an invite and stops a minute after the
   group is gone (ADR 0013).
2. Confirm the leader's Mixer feeds `/run/soundtap/snapcast.pcm`. A leader's anchor Snapclient
   renders to `/dev/null`; when following another speaker, Snapclient instead writes
   S16_LE 48 kHz PCM into the source bus FIFO. Neither opens the physical card
   ([`snapclientArgs`](../../app/cmd/soundtapd/procs.go)). Source daemons may use ALSA `default`:
   in arbiter mode it must resolve to that FIFO, not the physical card
   ([bus configuration](../../os/overlay/etc/asound.conf.bus)).
3. Connect a Docker laptop client (by the leader's address: snapserver announces no mDNS
   service) and a second physical room. Verify pitch, dropouts,
   synchronization, reconnect behaviour and grouping/volume/mute in SoundTap Settings > Multiroom.
4. Capture RSS for Snapserver, local Snapclient and soundtapd during a one-hour stream.
   Hardware synchronization remains unvalidated until these checks pass.
5. Sync: on each follower `GET /api/multiroom/downstream` must stay well under 1000 ms
   (Snapcast cannot correct more), and the leader's `GET /api/multiroom` must show the same
   value as that client's `latency`. The leader logs `multiroom leader delay` when it moves
   its own delay. Underruns: `audio pcm health` lines in `/tmp/soundtap.log`, `underruns_delta`.
6. FLAC stream ([ADR 0013](../decisions/0013-multiroom-through-snapcast.md#the-stream)): an
   ST20 leader and an ST10 leader, each with two followers, 30 minutes of music each. Record
   the leader's busy share and snapserver's and the anchor snapclient's CPU
   ([Measuring CPU](#measuring-cpu)), and a follower's snapclient CPU; the bytes per second a
   follower receives (PCM was 192000 B/s); the leader's TCP retransmissions (`RetransSegs`
   against `OutSegs` in `/proc/net/snmp`, before and after); and follower dropouts
   ("Not enough frames", hard resyncs, `underruns_delta`). For the comparison, run the same
   minutes with `codec=pcm` in `/run/soundtap/snapserver.conf` and snapserver restarted (an
   alpha image; nothing is written to NAND). Then stop and restart the source three times and
   check by ear and with `GET /api/multiroom` that the followers stay in step with the leader:
   the encoder may carry up to one 24 ms block across a pause (ADR 0013).
7. Sync to the ms ([ADR 0013](../decisions/0013-multiroom-through-snapcast.md#sync-from-each-speakers-measured-audio-chain)):
   only with permission for this test and at the agreed volume. Each model
   leads once with each other model following, on music with sharp attacks. Record with a phone
   held at equal distance from leader and follower: 30 s after the follower
   logs `multiroom follower in sync`, again after 10 minutes, and again after forcing one
   follower underrun (pause the leader's network for a second). Read the offset between the
   two copies of an attack in an audio editor: within 20 ms passes. Alongside, the leader's
   client `latency` in `GET /api/multiroom` minus the follower's `GET
   /api/multiroom/downstream` is the leader's trim: within ±30 ms, and it changes when the
   leader logs `multiroom leader delay`. A steady offset the same on every pair points at
   what the meter cannot see (the Mixer's block in hand while aplay's pipe is full); record
   it here with the build, not as a constant.

### Multiroom measurements

Recorded runs behind [ADR 0013](../decisions/0013-multiroom-through-snapcast.md). Each is a
historical report of the build it ran on, not approval of a later candidate.

- 2026-10-09, WLA leading the ST10 and ST20, with the fixed offsets that preceded the measured
  chain (the leader held its output back 340 ms, followers counted their chain as zero): the
  speakers were 50 to 400 ms apart, and 2.4 s for an ST10 follower whose Mixer had
  re-prebuffered after an underrun.
- 2026-10-10, at 3 % volume: an ST20 led an ST10 on TuneIn for 60 s; the follower received
  exactly 192000 B/s, and the ST20 announced `_snapcast._tcp` and AirPlay over mDNS (snapserver
  still announced itself then). Build and hash were not recorded.
- 2026-10-23, Snapcast buffer at 600 ms: about 250 ms was left after an ST20 follower's
  latency, and it hit "Not enough frames available" 9 times in 7 minutes, each a ~1.5 s hard
  resync of silence. The buffer went to 1000 ms.
- ST10 leading two followers on Spotify/AirPlay: 89-100 % CPU for the source work and the
  snapserver encode (date not recorded).
- 2026-11-20, Wireless Link in standby, before the anchor ran only on demand: the anchor
  snapclient alone cost about 0.8 % CPU and 35 wakeups a second, all day.

### Measuring CPU

`/proc/stat`'s busy share is not trustworthy on these boards: the ST10 counted 7911 ticks in
60 s of wall time (2026-10-09), all of the excess in user and system. Measure idle against
the wall clock instead, and per process from `/proc/PID/stat` read in one pass:

```sh
set -- $(head -1 /proc/stat); i1=$5; t1=$(cut -d' ' -f1 /proc/uptime); sleep 30
set -- $(head -1 /proc/stat); t2=$(cut -d' ' -f1 /proc/uptime)
awk -v di=$(($5 - i1)) -v a=$t1 -v b=$t2 'BEGIN { printf "busy %.0f%%\n", 100 - di / (b - a) }'
```

Do not count forks while sampling with a shell loop: the loop's own `cat` and `awk` are most
of what it sees. The fork rate is the last field of `/proc/loadavg` across a plain `sleep`.

Without a shell (the production profile has none), the same figures come from `/api/debug`:
its `cpu` line gives uptime, idle seconds, soundtapd's own CPU seconds and the fork count,
all since boot. Take two bundles a known time apart and subtract; for example busy share
over the interval is `100 - 100 * Δidle / Δuptime`.

Standby record behind [ADR 0056](../decisions/0056-state-flows-by-change.md), ST20, 2026-10:
soundtapd's utime+stime over 60 s (HZ 100) was 1143 ticks with polling loops, 1030 with the loops
waiting on a state change, and 847 (−26%) with the resampler also skipping all-zero blocks. A
CPU profile before the change put 58% of the samples in resampling the silence the mixer writes
through standby. Playback CPU was not measured in that run.

### Debugging without a shell

Everything below is HTTP on :80, with no token (ADR 0055). Debug, install and reboot routes
wait for a key held on the speaker, or take the one-shot `X-SoundTap-Device-Token` from
`/run/soundtap/confirm-token` when you have root.

The bench pairs once per speaker: `POST /api/pair {"name":"bench pi"}`, one hold, and keep the
`token` it answers. From then on it sends `X-SoundTap-Client-Token: <token>` in place of the SSH
device token, also on a production image without a shell; the log says `confirmed by paired
client`. `DELETE /api/pair/{id}` with the same token unpairs it, and then requests wait for the
hold again.

| Need | Route |
| --- | --- |
| State, logs, kernel messages, installer and slot status, discovery table | `GET /api/debug` |
| The same as one redacted zip, with every log in full, the previous boot's ramoops records, version, health, mounts, interfaces and the WiLink's board configuration | `GET /api/debug?download=1` |
| Install a candidate STU into the inactive slot | `POST /api/firmware?install=1` |
| Reboot | `POST /api/reboot` with `{"confirm":true}` |
| Whether this boot needed more than one start (U-Boot's boot count, ADR 0010) | `GET /api/health`: `boot.ubootCount`, and a warning above 1 |
| What reset the SoC before this boot, `wdt1` for a start the watchdog reset (`PRM_RSTST`, ADR 0052) | `GET /api/health`: `boot.resetCause`; the raw value as `reset status: PRM_RSTST` in that boot's log |
| Which reset the last soundtapd reboot asked for | `rebooting rebootMode=` in the previous boot's log (`GET /api/debug?download=1`) |
| What the speaker plays, its volume | `GET /api/now`, `GET /api/volume` |

mDNS can be checked from any Linux host on the LAN (`avahi-browse -rpt _soundtap._tcp`), and a
power cycle is the last resort when the HTTP server itself is gone.

## E. Hardware and network

- **Buttons** — press each; confirm the firmware-derived mapping and 1750 ms preset hold.
  Hold volume up and down: the level must ramp continuously, not step once, and must stop on
  release. On the stock kernel the events come from `/dev/shelby-keypad`; on mainline Linux
  soundtapd scans the matrix itself over GPIO, so also check that a key reaches only its own
  action — a transposed matrix swaps whole rows and still feels responsive. Watch
  `/tmp/soundtap.log`, which logs every key the scanner sees.
- **Buttons vs Wi-Fi (mainline only)** — after any change to the keypad path, confirm the
  speaker still associates. In-kernel keypad drivers used to break Wi-Fi boot because they
  put interrupts on switch-in lines that share gpio0 with the WL1835 IRQ; the userspace scan
  takes no interrupts, and this check is what keeps it that way.
- **IR remote (capture first)** — record the model, kernel, receiver path and map used.
  Mainline uses rc-core raw timings at `/dev/lirc0`; stock's legacy driver uses `/dev/ir`.
  SoundTap falls back from the legacy path to `lirc0` when present. The supplied Bose map
  is a starting point; a different remote needs measured codes in `/mnt/nv/ir.map`.
  With permission for the service restart, run soundtapd with `IR_LEARN=1`: it logs decoded
  `ir learn` codes without executing their actions. Record each key, then restore normal
  operation. Map entries are `0x1a = VOLUME_UP`, one per line; `#` comments are allowed.
  Two observations must accompany the codes:
  1. Hold one key for ~3 s. Confirm that repeats decode as the same key, the application
     maintains one hold and it releases when the key is let go. Mainline synthesises
     release after 200 ms without a frame; the application adds 150 ms release grace by
     default (`IR_RELEASE_GRACE_MS`). Record actual repeat and release timings. The stock
     driver's 14-jiffy timer is a separate legacy path, not a mainline timing guarantee.
  2. If the remote sends only one frame and no repeats, report that limitation: reliable
     volume ramp and preset hold-to-store cannot be inferred from a single short press.
- **IR remote (behaviour)** — with the map in place confirm: each mapped key acts once per
  press; holding volume ramps continuously and stops on release, exactly as on the front
  panel; holding a preset for 1750 ms stores the current source and does _not_ also play the
  preset; power from the remote enters and leaves standby through the same mute/source/LED
  path as the front-panel key. Check range and line of sight, then use the remote, the front
  panel and the web UI at the same time and confirm they do not fight over the arbiter.
  Finally confirm an unmapped key (any other IR remote in the room) does nothing and logs at
  most one line per code — `/tmp/soundtap.log` must not grow while a foreign remote is used.
- **LEDs** — verify all seven lamps start off, then that each state is distinguishable:
  Wi-Fi white solid when associated, white blinking while associating, amber solid while
  hosting the setup AP (including from standby), amber solid with no link; SoundTouch white for
  network sources, Shelby white blinking while buffering, Shelby amber for error/pause;
  AUX white whenever AUX is selected (there is no play status to wait for); BT blue blinking
  while Bluetooth is selected and waiting for a device, BT white once one is playing;
  everything except the setup-AP signal off in standby.
  Reading `/sys/class/leds/*/brightness` over SSH samples the lamp directly, which
  separates "the daemon never reports buffering" from "the write never lands". A missing
  lamp no longer takes the others down: the daemon uses `/sys/class/leds` once any lamp it
  knows is there, and skips the ones the tree does not name.
- **Bluetooth** — pair, play, walk out of range, reconnect; confirm source lifecycle B holds.
  Confirm `bluetoothctl show` reports a Class ending in `0414` (Audio/Video, Loudspeaker), and
  that a phone paired fresh, with its device type left as the phone picks it, plays at normal
  level at the speaker's usual volume: with the class unset iOS took the speaker for a
  headphone and sent the stream about 22 dB down (2026-11-16).
- **AirPlay** — use an AirPlay 2 sender (iPhone or Music Assistant); start/stop several times; confirm reliable acquire/release, no orphaned amp.
  Confirm the track and artist appear in `/api/now` (this needs shairport-sync ≥ 5.2; 5.1
  dropped the DMAP `core` items soundtapd parses). Move the sender's volume slider and confirm the
  speaker's master volume follows and the web UI updates without a reload.
- **Apple Home** — in the Home app, Settings → _Allow Speaker & TV Access_ → **Anyone on the
  Same Network**, password off. Add Accessory → _More options…_ → pick the speaker under its
  SoundTap name, assign a room. Confirm: it survives a reboot without re-pairing, Siri can
  route playback to it, and the Home volume slider works. Known ceiling for a non-MFi
  receiver — the Home transport buttons and playback status will not work; do not file these.
  While testing, capture `shairport-sync` RSS during a session: v5 links ffmpeg and 128 MB is
  the tightest constraint on this box.
- **Spotify** — `librespot` connect / play / disconnect; confirm it obeys the same
  source-ownership rules (acquire on sink `running`, delayed release after `closed`).
  On each model, skip from both Spotify Connect and SoundTap, including preloaded tracks,
  rapid repeated skips and a slow next-track download. The old track must not reappear
  after the transition, and the new opening must not be clipped. Repeat in multiroom.
  Let a track end naturally: its complete tail must play. The upstream close/reopen mode
  does not promise gapless live-album transitions (ADR 0014). Record firmware/app versions,
  skip-to-cut latency and any gap; offline flush tests do not establish these on hardware.
- **Wi-Fi** — provision from clean, including spaces, quotes, `$`, backticks and UTF-8 in
  SSID/password. Confirm AP fallback, association, DHCP, credential replacement and that the setup
  AP disappears after success. During setup, confirm `iw dev` shows managed `wlan0` and AP
  `wlan1`; after joining, confirm `wlan1` is gone. Compare `iw reg get` with `/proc/country_code`.
  soundtapd logs `regulatory country requested` with the speaker's own country (its
  manufacturing data, or `country_code` in the U-Boot environment, with `EU` mapped to `DE`;
  the kernel command line's
  `country=GB region=GB` is a fixed word of the boot recipes that nothing reads). After a join
  to an access point that sends a country element, `iw reg get` shows the access point's country
  and soundtapd logs `regulatory domain after the join` with it (`from_access_point=true`); after
  the link drops it is the requested one again.
  On the setup AP, `/tmp/hostapd.conf` holds the quietest of channels 1/6/11 and, except on the
  ST20, `country_code` with `ieee80211d=1`; a WLA without a country opens no AP.
  Test a 2.4 GHz channel 12/13 network. Repeat five times and confirm one network daemon per role.
  Since soundtapd manages Wi-Fi (ADR 0063, `app/internal/wifi`): `/tmp/wpa_supplicant.conf` holds
  only `ctrl_interface=` and `pmf=1` (no key, ADR 0136), no `wpa_cli` runs, and the log names each `wpa_state` of a join under
  `comp=wifi`. A wrong password on new settings returns to the last network that worked and the
  setup page says so once. `kill $(pidof soundtapd)` while joined, and again while the setup AP
  is up, keeps the network: wpa_supplicant (or hostapd) keeps its pid and the next soundtapd logs
  `wifi already joined; keeping it` (or `setup AP already up; keeping it`). After a join the log
  says `clock synchronized after the Wi-Fi join`. On the WiLink models `dmesg` shows the board
  configuration of this speaker's region loaded, without `falling back to default config` and
  without a failed load of `wl18xx-conf.bin`; the one expected failed load is `wl1271-nvs.bin`,
  which the WL18xx never uses (it takes its MAC from the chip's fuses, ADR 0047);
  after a join, after a roam and after a kept network `iw dev wlan0 get power_save` says `off`,
  the log has no `Wi-Fi power save stays on`, and a direct mDNS query for the speaker's A and
  AAAA records (sent unicast from a LAN host to `<speaker>:5353`; multicast timing depends on the access point DTIM) is answered within about 20 ms, as on the
  ST10 and ST20.
  To read wpa_supplicant's state by hand, run `wpa_cli` as soundtapd:
  `su -s /bin/sh soundtapd -c 'wpa_cli -p /var/run/wpa_supplicant -i wlan0 status'`. As root it
  times out (`'STATUS' command timed out`): wpa_supplicant runs as soundtapd and cannot answer
  root's reply socket in `/tmp`, and its control directory stays soundtapd's.
- **Reboot persistence** — presets, settings, Wi-Fi and source recovery survive a reboot.
- **Security** — port 22 is closed; blank-password root login is impossible from LAN and setup AP.
  Production only (an alpha image loads no filter, ADR 0066, and its `/api/health` says
  `"firewall": "n/a"`): `GET /api/health` says `"firewall": "loaded"`, the web UI and AirPlay
  answer from the speaker's own subnet and on the setup AP, and the support bundle's
  `lan subnets` line lists exactly the subnet of its `ip` line (and of the setup AP's while it is
  up); from another subnet routed to the speaker, port 80 does not answer. A speaker invited to
  a group from the web UI plays with it (port 1704 opens to a follower on the same subnet once it
  answered the invite), and an ST20's BCO app install goes over TFTP on `bcoboot0` (the ST20 row
  below). The production image has no shell, so nothing here needs `nft`.
- **Factory reset** — after Preset 1 + Volume − (or the web UI's reset) and the restart, the
  health page lists no previous boot log, no last crash and no last boot, and the support
  bundle's logs start at the reset: nothing names the network or the speaker name from before.
- **IPv6** ([ADR 0134](../decisions/0134-ipv6-on-the-speaker.md)) — on a network whose router
  sends router advertisements (without them a speaker has link-local addresses only, so this check needs a router that sends them), `ip -6 addr` shows a link-local, a SLAAC and a temporary address
  on `wlan0` (and `eth0` when wired). From a LAN host: `ping -6` on the speaker's link-local and
  SLAAC addresses answers, `curl -g http://[<SLAAC address>]/api/info` returns the speaker,
  `avahi-resolve -6 -n <name>.local` gives an AAAA, and AirPlay from an Apple device and
  Spotify Connect still find and play on it. A radio station on an IPv6-only host plays.
  Production: `nft list set inet filter lan_nets6` lists `fe80::/10` and the SLAAC prefix per
  interface, port 80 answers over IPv6 from the LAN and not from a routed IPv6 host, and
  `GET /api/health` says `"firewall": "loaded"`. On a network without IPv6 nothing changes. The
  ST20's BCO network card passes IPv6 multicast (neighbour discovery, mDNS) or this row fails
  there.
- **Soak** — run 24 hours with network loss/recovery and source changes; `/tmp/soundtap.log` stays
  below 512 KiB and the daemon remains reachable.

## Codec script from the speaker (ST10/ST20, ADR 0012)

- First boot after the install: the boot log says `codec script <name> copied from mtdN`.
- `sha256sum /mnt/nv/soundtap/codec/*.cfg` matches stock: ST10 `cc4ad9f1…`, ST20 `3c65ec31…`.
- The codec still loads: `AIC3256_CONFIG_OK` (ST10) or `ST20 AIC3256 initialized over GPIO SPI`.

## ST20 candidate validation

The ST20 takes the same universal STU as the other models
([install guide](../owners/install.md)): its own kernel and SoundTap's SPL/U-Boot pair, the
`.spotty` modules, installed through stock's `:17008` like the WLA. Bose's MLO/U-Boot are
replaced, so the way back is the ST20's [mask-ROM USB route](st20/rom-usb-recovery.md)
with that board's NAND backup, and an install needs a separately authorised session.

Run the same install, reboot, persistent-state, recovery and rollback gates as above on the
ST20, with the OLED and its one Wi-Fi lamp in place of the ST10's seven lamps, and BCO
networking in place of the SCM's Wi-Fi. Record the device as
model `SoundTouch 20`, variant `spotty`, module type `scm` (what SoundTap reports), and put the
completed `hardware-st20.json` with the other reports in `releases/vX.Y.Z/`, which `sign.yml`
signs against ([RELEASING.md](../../RELEASING.md)).

Run on 2026-11-29: a SoundTouch 20 Series II (second generation) ran
`0.1.0-alpha.8`. Wi-Fi and the clock were taken over correctly from stock, as on the
first-generation ST20. Presets were not tested because stock had none saved.
This is an alpha.8 observation. Going back to Bose on this Series II was reported working on
2026-12-01, and the Series II was validated by decision of 2026-12-16.

On a cable, also check the wired port: `eth0` gets a DHCP lease at boot and again
after a BCO reset, and Wi-Fi keeps its own lease beside it.

History, not approval: on 2026-08-11/12 a one-shot RAM/USB boot of an earlier candidate,
built on the stock 13-module container with Bose's bootloaders, passed USB boot, the SoundTap
API, AIC3256 config, raw PCM/TuneIn and the OLED transport. That path is gone and those
passes approve no current STU.

## Wireless Link candidate validation

The Wireless Link (`binky`) takes the same universal STU and installs through stock's
`:17008`. Run the install, reboot, persistent-state, recovery and rollback gates of section A,
with these differences:

- It has no loudspeaker. Audio gates run on its analog output, at any volume.
- Two buttons replace the keypad, and there is no IR receiver; skip those rows of section E.
- It has no USB-stick recovery (dropped 2026-12-01): it recovers over ROM USB with
  `soundtap-recovery`, proven on this model ([install guide](../owners/install.md#usb-stick)).
- Bluetooth runs on the WL1835's UART2 through the kernel's serdev: confirm `hci0` and pairing.

Record model `SoundTouch Wireless Link Adapter`, variant `binky`.

## SoundTouch 300 candidate validation

The SoundTouch 300 (`ginger`) ships in the first release ([install records](install-records.md#soundtouch-300)).
Every hardware action on it needs a fresh explicit approval, and audio stays at 5% or below.

- Install and reboot as in section A. Installs, updates and the way back to Bose through the
  Updates page are proven on the bar, its boot chain included; the USB stick's remote combo has had no run on a bar, so do not infer it
  from a stock remote gesture or an offline GPIO-trigger implementation; the ROM-USB tool's
  Wireless Link runs count for the bar by decision of 2026-12-02, but nothing has been
  written to a bar with it ([the contract](../../CONTRIBUTING.md#soundtouch-300-ginger--sm2)).
- The soundbar processor link on UART0: the bar answers, takes the volume, and follows
  SoundTap's power and the TV input.
- On a cable: `eth0` gets a DHCP lease, the log shows `lpm radio status` with `net=4` and the
  Wi-Fi lamp goes off; pulling the cable brings `net=2` and the lamp back within about 5 s,
  and plugging it in again returns to `net=4` once the lease is back.
- ADAPTiQ and tone controls are never run on a bar.

Record model `SoundTouch 300`, variant `ginger`.

## Release checklist per model

One row per path, one column per model. A cell holds the tested artifact, as its version and the first eight hex digits of its SHA-256 (`0.1.0 sha256:1a2b3c4d`), and the date it last passed, or `open`. A cell with a date alone comes from a development build whose SHA-256 was not recorded. `n/a` means the model has no such hardware (ST300 has no AUX input). The ST20 in use here has no Bluetooth (Series I). The ST10 BCO cell is `open`.

Before a release, every cell must carry the release candidate's version and SHA-256, or carry an earlier pass forward. A pass carries forward when the cell names the build it passed on (version and SHA-256) and the code the path exercises has not changed between that build and the release candidate: compare `git diff <that build's commit> <the candidate's commit>` over the app packages, the image's packages, init scripts and bootloader patches the path runs through (documentation and tests do not count). A cell that names no build (a date alone), a path whose code changed, or `open` is rerun on the release candidate; when in doubt, rerun. A carried cell keeps its own version, hash and date and is not rewritten to the candidate's. Each speaker also gets the [smoke test](#smoke-test-per-speaker-on-the-release-candidate) on every release candidate. To update a cell, run the path on the speaker in an approved session, record the artifact's version and SHA-256, the date and the result in the test report, and replace the cell with that version, hash and date. Never fill a cell without a recorded report. A cell covers only what its comment shows (for instance Bluetooth wake, or AirPlay through Music Assistant), and the rows under [Open hardware checks](#open-hardware-checks) keep the finer assertions.

Status for 1.0 on 2026-12-23, against `main` after 0.1.0-alpha.43. Since 0.1.0-alpha.41 the
code-quality rounds touched nearly every soundtapd package, the init script was split into
sourced modules, the BCO app's Wi-Fi code was split into parts, a multiroom follower now fades
around a snapclient hard sync and walks its latency, a live source's jitter buffer follows the
DAC's clock, and the ROM-USB loader, its RAM U-Boot builds and the recovery tool were reworked
(the W45 bound: a session that loses its host or its transfer resets into the ROM). Since
0.1.0-alpha.43 soundtapd is unchanged, `bt.sh` was restructured into functions, the init
modules and `post-build.sh` got braces, and the bootloader changes are in the ROM-USB RAM
builds and in build-script quoting. So every earlier pass whose path runs through soundtapd,
the init scripts, the image's packages or the recovery tools is marked for a rerun on the
release candidate, the 0.1.0-alpha.41 results of 2026-12-22 included. These carry. The passes
on 0.1.0-alpha.43 of 2026-12-23 whose path does not run through `bt.sh`. The Wireless Link's
rollback on 0.1.0-alpha.42: since then its path changed only in form (locals and braces in
`watchdog.sh`, `storage.sh` and `early.sh`, zero-value fields removed in soundtapd's boot
confirm and firmware code, quoting in the bootloader build scripts). The ST10's way back to
Bose by USB stick on 0.1.0-alpha.35, whose path runs in U-Boot alone: the product U-Boot and
SPL are unchanged since 0.1.0-alpha.34 but for build-script quoting. The ST20's stick runs of
2026-12-14 were on a development build whose package SHA-256 is not recorded, so they rerun,
although its U-Boot differs from the candidate's only in comments, one message text and
RAM-only builds.

| Path | WLA | ST10 | ST20 | ST300 |
|---|---|---|---|---|
| Install from stock (update feed) | 0.1.0-alpha.44 sha256:fb5ea3ef 2026-12-23 (`install.sh` from Bose 27.0.6, through Bose's `:8090/swUpdateStart` and the release feed, after the way back to Bose in the row below; confirmed at U-Boot count 1 with the same SPL and U-Boot hashes in `/api/health` as before, name, presets, recents, Wi-Fi and volume kept) | open: rerun on the release candidate, its code changed since. Earlier: pass 0.1.0-alpha.34 sha256:915a0c5f 2026-12-17 (Add speaker) | open: rerun on the release candidate, its code changed since. Earlier: pass 0.1.0-alpha.34 sha256:915a0c5f 2026-12-17 (Add speaker) | open: rerun on the release candidate, its code changed since. Earlier: pass 0.1.0-alpha.34 sha256:915a0c5f 2026-12-17 (`install.sh`; Add speaker did not list the bar, its stock search accepts only the ST10, ST20 and Wireless Link) |
| Install from stock with progress during the download (`os/installer/module/installer.c`, `SOUNDTAP_STREAM_PROGRESS`): stock keeps the link through the mid-stream statuses (wire state 2, stock's downloading, 1..89 %), its log shows `StatusUpdated: state: downloading, progress: N` rising, `:8090/swUpdateQuery` (and the ST20 display) rises past 1 %, and the install completes. If the display does not move, nothing is lost; if stock drops the link mid-stream the speaker stays on Bose's software: rebuild the package with `SOUNDTAP_STREAM_PROGRESS=0` | 0.1.0-alpha.44 sha256:fb5ea3ef 2026-12-23 (`install.sh` followed `:8090/swUpdateQuery` from downloading 1 % to 86 %, then checking the package, and the install completed; stock's own log not read) | open: rerun on the release candidate, its code changed since. Earlier: pass 0.1.0-alpha.34 sha256:915a0c5f 2026-12-17: downloading through 87 %, then authenticating at 90 %, Add speaker showed the rising percentage and completed; stock's own log not read | open: rerun on the release candidate, its code changed since. Earlier: pass 0.1.0-alpha.34 sha256:915a0c5f 2026-12-17: as the ST10; the panel during the download not watched | open: rerun on the release candidate, its code changed since. Earlier: pass 0.1.0-alpha.34 sha256:915a0c5f 2026-12-17: as the ST10, `install.sh` showed the rising percentage |
| ST20 panel during the BCO replacement after an install from stock: the network card screen (the hopping SoundTap note, a greeting and "almost done" in every language in turn, a thin bar) from the read of Bose's Wi-Fi profile through the flash to the reboot (soundtapd's `bcoUpdateNotice`) | n/a | n/a | open | n/a |
| ST20 boot frame (ADR 0131), RAM-booted U-Boot first: the empty bar outline lights as soon as U-Boot runs (record the time from power-on; about 1.5-2 s expected, after the one SPL's 1 s BCO restart; the LAN over the BCO comes up after a cold power-on and after a warm reboot alike), stays lit through the kernel (no dark gap at ~0.7 s, `ti,no-reset-on-init` on GPIO2) and soundtapd takes it over without going dark (no reset when the reset line is left high) and fills the same outline without a jump; the mark that follows shows "SoundTap" under the note before it fades, and the home screen follows with no "connecting" in between when Wi-Fi joins within 6 s of the mark (connecting, or no connection, only after that), the Wi-Fi lamp dark rather than blinking until then; with VDD3's write failing, the console shows `soundtap: TPS65910 VDD3 write failed, no boot frame` and the boot goes on | n/a | n/a | open | n/a |
| ST20 panel screens (`app/oled/screen`, the design in `app/oled/design/`): the power-on mark animation and its contrast fade-out, the radio's station and now-playing pages every 8 s with a short contrast fade, a track's title, artist, bar and times, the volume, preset, hold ring and saved screens, the dim title after 30 s, the standby clock moving each minute; frames send only the changed window (log no `display draw failed` and no `oled: SPI transfer failed`), animations look smooth: the power-on mark, the radio's fade and a volume press at about 20 frames a second with no stutter, torn rows, wrong pixels or stray lines, the same after an hour of radio pages and with the standby clock overnight (expected: a full frame about 28 ms with 200 us line settling, against ~207 ms before) | n/a | n/a | open | n/a |
| Back to Bose (`/api/firmware`, unsigned Bose STU) and back through the update feed, name, presets and Wi-Fi kept | 0.1.0-alpha.44 sha256:fb5ea3ef 2026-12-23 (to Bose 27.0.6 through `/api/firmware` with the stock confirmation, the paired client standing in for the press; Bose answered on `:8090/info` 52 s after the reboot with its own defaults, no presets, on the home network; back with `install.sh`, name, presets, recents and Wi-Fi kept) | open: rerun on the release candidate, its code changed since. Earlier: pass 0.1.0-alpha.34 sha256:915a0c5f 2026-12-17 | open: rerun on the release candidate, its code changed since. Earlier: pass 0.1.0-alpha.34 sha256:915a0c5f 2026-12-17 | open: rerun on the release candidate, its code changed since. Earlier: pass 0.1.0-alpha.34 sha256:915a0c5f 2026-12-17 |
| Update over the web UI (`/api/firmware`, 5 installs) | 0.1.0-alpha.44 sha256:fb5ea3ef 2026-12-23 (10 installs of the release's signed `.stu` through `/api/firmware?install=1`, each followed by `POST /api/reboot`; see the 10 cycles row) | open: rerun on the release candidate, the pass names no build. Earlier: pass 2026-11-17 | 0.1.0-alpha.44 sha256:fb5ea3ef 2026-12-23 (10 installs through `/api/firmware?install=1` from a paired client with the signature header, as the web UI sends them; each answered 200 `installed` with `bootloaders` null and, followed by `POST /api/reboot`, booted the other slot and confirmed in `GET /api/health`, in standby at the volume found) | open: rerun on the release candidate, the pass names no build. Earlier: pass 2026-11-13 |
| Newer SoundTap release from the Updates page (`/api/core-update`, one question in the app and no press, restart by itself, confirmed; ADR 0118) | 0.1.0-alpha.43 sha256:81fccb71 2026-12-23 (`POST /api/core-update` from a paired client, from 0.1.0-alpha.42; answered `installed_restarting`, restarted by itself into the other slot, confirmed in `GET /api/health` at U-Boot count 1, and again after a later power loss; standby and volume kept; the question in the app not watched) | open | 0.1.0-alpha.44 sha256:fb5ea3ef 2026-12-23 (`POST /api/core-update` from a paired client, as the Updates page sends it, from 0.1.0-alpha.43; answered `installed_restarting`, no press, restarted by itself into the other slot, first answer after 45 s and confirmed in `GET /api/health` at U-Boot count 1 after 94 s, `resetCause` `warm-sw`; standby and volume kept, bootloader hashes unchanged, health warnings empty; the question in the app not watched) | open: rerun on the release candidate, its code changed since. Earlier: pass 0.1.0-alpha.40 sha256:fa952cf8 2026-12-21 (`POST /api/core-update` from a paired client, from 0.1.0-alpha.39; answered `installed_restarting`, restarted by itself, new slot confirmed in `GET /api/health`; the question in the app not watched) |
| Rollback after 4 unconfirmed boots (`bootlimit=4`, ADR 0010) | 0.1.0-alpha.42 sha256:272bb296 2026-12-22 (`tools/hil/rollback-check.sh`, production route, its signature check left out for the unsigned build under test: a development build of main (alpha profile, sha256:d7800a64; the same bootloader, and the fallback and its selection are the release's) installed through `/api/firmware` into PING with the release running on PONG, then four power cuts through a switched socket, each before the boot confirm; the four PING boots read U-Boot count 1, 2, 3 and 4, unconfirmed; the next boot came up on PONG at count 5, logged `booted by fallback; selecting the running slot` and confirmed; a normal reboot stayed on PONG) | open | open | open |
| On a NAND boot with the watchdog armed, the live boot log records one U-Boot boot count and one `mainline watchdog: armed for 300s` entry. | 0.1.0-alpha.44 sha256:fb5ea3ef 2026-12-23 (the live log has `nand boot: boot watchdog armed, U-Boot boot count 1` and `mainline watchdog: armed for 300s` once, then disarmed once soundtapd and the network came up) | open | 0.1.0-alpha.44 sha256:fb5ea3ef 2026-12-23 (support bundle of the boot after the update: one `nand boot: boot watchdog armed, U-Boot boot count 1` line and one `mainline watchdog: armed for 300s` line) | open: rerun on the release candidate, its code changed since. Earlier: pass 0.1.0-alpha.40 sha256:fa952cf8 2026-12-21 (first boot after the update: one `nand boot: boot watchdog armed, U-Boot boot count 1` and one `mainline watchdog: armed for 300s` in the support bundle's live log; the previous boot's log the same) |
| A new slot kept through 3 power cuts during its trial boots, each before the confirm; the fourth boot confirms it | open | open | open | open |
| Wi-Fi take-over from stock (earlier passes ran on `wifi.sh`; rerun on soundtapd's Wi-Fi manager, ADR 0063) | open | open | open | open |
| Radio Browser preset take-over from stock (ADR 0129): `RADIO_BROWSER` presets in `Presets.xml` appear in their slots once the network is up (log `stock preset taken over from Radio Browser`, or for a uuid Radio Browser no longer knows `stock preset taken over by its name` with `route=tunein-name` or `route=radio-browser-name`), a slot filled in the meantime is kept, `stock-presets-pending.json` is gone afterwards | open: partial, on 0.1.0-alpha.44 sha256:fb5ea3ef 2026-12-23, after a way back to Bose and an install from stock: a `RADIO_BROWSER` preset stored on Bose in slot 4 appeared there once the network was up, logged `stock preset taken over from Radio Browser` with `route=radio-browser-uuid` after a first lookup that no Radio Browser server answered was tried again, then `stock presets for Radio Browser: none waits any more`; the TuneIn preset in slot 3 and SoundTap's own presets 1 and 2 were kept. Still to do: a slot filled in the meantime, and `stock-presets-pending.json` read (no shell on the production image) | open | open | open |
| Standby clock take-over from stock (ADR 0129): `ClockDisplay.xml` on/off, 12/24 h and zone on the first boot; the clock shows without opening the settings | n/a | n/a | open | n/a |
| Wi-Fi through soundtapd's manager (ADR 0063): join, fallback to the last network that worked, setup AP and its retry, network kept across a soundtapd restart | open | open | open | open |
| 10 install+reboot cycles (`/api/firmware?install=1`, then `POST /api/reboot`): every new slot boots at U-Boot count 1 (init's `nand boot:` log line) and keeps `upgrade_available=1` until its confirm (ADR 0010, 0052) | 0.1.0-alpha.44 sha256:fb5ea3ef 2026-12-23 (10/10: each new slot first read unconfirmed in `/api/health`, with init's `nand boot: … U-Boot boot count 1`, and read confirmed at count 1 within 160-189 s of the install's start; the slot flipped every cycle, `resetCause` `warm-sw`, the SPL and U-Boot hashes unchanged, no change in name, presets, Wi-Fi or volume, and as many recents at the end as at the start. `upgrade_available` itself not read: no shell on the production image) | open | open: partial, on 0.1.0-alpha.44 sha256:fb5ea3ef 2026-12-23: 10 times `/api/firmware?install=1` from a paired client, then `POST /api/reboot`: every new slot answered after 43-50 s, showed `boot.confirmed` false at `ubootCount` 1 in `GET /api/health` and confirmed after 93-96 s at count 1 with `resetCause` `warm-sw` (one reboot request got no answer within 8 s, yet the speaker rebooted and confirmed the same way); the slots alternated, bootloader hashes unchanged. `boot.confirmed` is soundtapd's own flag, not a read of the U-Boot environment. Still to do: read `upgrade_available=1` before each confirm (needs a shell) | open |
| BCO flash (ST20 only) | n/a | n/a | open: rerun on the release candidate, the pass names no build. Earlier: pass 2026-11-11 | n/a |
| Setup network | open | open | open (Wi-Fi, not rerun for 1.0). Earlier: pass 2026-11-27 (a phone joined `SoundTap-ST20-…` and got an address; saving the home network through it not recorded, [runs](install-records.md#wi-fi-security-runs)) | open |
| ST20 static eth0: after a transient firewall add failure, its subnet is eventually present in `firewallLanNets` | n/a | n/a | open | n/a |
| Production filter answers its own subnet only (`lan_nets`). Production candidate only: alpha loads no ruleset ([ADR 0066](../decisions/0066-production-hardening.md)), so `GET /api/health` says `"firewall": "n/a"` and `lan-allow.sh` does nothing there. On the candidate, health says `"firewall": "loaded"`, health reports `firewallRulesetSha256` and `firewallLanNets` (the speaker's own subnet), port 80 answers from a host on it and not from a routed host | open: partial, on 0.1.0-alpha.44 sha256:fb5ea3ef 2026-12-23: `/api/health` says `"firewall": "loaded"` with `firewallRulesetSha256` and `firewallLanNets` the speaker's own subnet, and port 80 answers from a host on it. Still to do: a routed host | open | open: partial, on 0.1.0-alpha.44 sha256:fb5ea3ef 2026-12-23: `GET /api/health` says `"firewall": "loaded"` with `firewallRulesetSha256` and `firewallLanNets` holding the speaker's own /24, and port 80 answered from a host on that subnet. Still to do: a routed host on another subnet gets no answer | open |
| Standby and wake | 0.1.0-alpha.44 sha256:fb5ea3ef 2026-12-23 (from TuneIn, standby at once; a wake into TuneIn `PLAY_STATE` after 3.9 s, at the wake floor of 10 since it was left unmuted at 3, which the test muted at once) | open: rerun on the release candidate, the pass names no build. Earlier: pass 2026-11-12 | 0.1.0-alpha.44 sha256:fb5ea3ef 2026-12-23 (silent: wake from standby muted at volume 0 to TuneIn `PLAY_STATE`, volume still 0 and muted, then power off back to `STANDBY`) | open: rerun on the release candidate, the pass names no build. Earlier: pass 2026-11-07 |
| Reboot loop, 20 reboots + 5 installs | 0.1.0-alpha.44 sha256:fb5ea3ef 2026-12-23 (the 20 warm reboots and the 10 install cycles rows) | open: rerun on the release candidate, the pass names no build. Earlier: pass 2026-11-13 | 0.1.0-alpha.44 sha256:fb5ea3ef 2026-12-23 (10 installs through `/api/firmware?install=1`, each followed by a reboot, then 20 warm reboots through `POST /api/reboot`; every boot confirmed at U-Boot count 1 with `resetCause` `warm-sw` and empty health warnings, back in standby at the volume found; `soundtapdRestarts` 0 and `installFailures` 0 at the end) | open: rerun on the release candidate, the pass names no build. Earlier: pass 2026-11-13 |
| 20 warm reboots (`POST /api/reboot`, or `reboot` on an alpha image), each after the boot confirm: every boot at U-Boot count 1 (`boot.ubootCount` in `/api/health`, no boot count warning) and `boot.resetCause` without `wdt1`, back within 60 s; `/sys/kernel/reboot/mode` reads `warm` before each reboot (`rebootMode=warm` in the log); record each `resetCause`, and for any boot at count 2 its `resetCause` | 0.1.0-alpha.44 sha256:fb5ea3ef 2026-12-23 (20/20 at U-Boot count 1, `resetCause` `warm-sw` each time, no warning; back in 38-40 s and confirmed in 101-104 s; the previous boot's log has `rebootMode=warm` before each; slot, bootloader hashes, name, presets, Wi-Fi, display and volume unchanged) | open | 0.1.0-alpha.44 sha256:fb5ea3ef 2026-12-23 (20 times `POST /api/reboot` from a paired client, each after the boot confirm: every boot answered after 43-51 s and confirmed after 93-94 s at `boot.ubootCount` 1 with `resetCause` `warm-sw` (no `wdt1`) and no boot count warning; the previous-boot log of each read `rebootMode=warm`, and each live log had one `nand boot: boot watchdog armed, U-Boot boot count 1` line) | open |
| DDR data ratios by chip package (ADR 0009): read back `0x38`/`0xbd`/`0xfa`/`0xf5` from the DDR PHY, 20 cold power-ons at U-Boot count 1 and `memtester 64M` for 10 minutes without error (see the model rows) | open | open | n/a (ZCZ, ratios unchanged) | open |
| U-Boot never waits at its console (`bootdelay=-2` on every model, ADR 0009; `flash/recipes.go` `noConsoleWait`, `os/installer/module/installer.c`): after an install from stock and after an update over the web UI, `fw_printenv bootdelay` on an alpha image reads `-2` (the support bundle does not carry the environment); a remote key held from just before a warm reboot (`POST /api/reboot`) until soundtapd answers leaves `boot.ubootCount` at 1 with no boot count warning, 5 times | open (no remote: the environment, and 10 warm reboots each at count 1) | open | open | n/a (U-Boot's board code also sets -2 at run time, ADR 0109) |
| Speaker list through a late mDNS answer: `GET /api/devices` on every speaker every 60 s for an hour with all four idle lists all four every time; a `not resolved: … (try 1 of 4)` in the discovery section is followed by a `peer:` line for the same speaker within 25 s | open | open | open | open |
| Avahi boot and discovery: the boot log has no `No NSS support for mDNS detected` warning, the speaker appears under `_soundtap._tcp` in an mDNS browse, and two speakers discover each other in the app | 0.1.0-alpha.44 sha256:fb5ea3ef 2026-12-23 (no `No NSS support for mDNS detected` in the boot logs; an mDNS query from the Pi got the speaker's `_soundtap._tcp` PTR, SRV and TXT records; its discovery section lists the three other speakers, and the SoundTouch 10's `GET /api/devices` lists it) | open | 0.1.0-alpha.44 sha256:fb5ea3ef 2026-12-23 (no `No NSS support for mDNS detected` in the boot log; an mDNS browse for `_soundtap._tcp` from the Pi got answers from all four speakers, this one included; its `GET /api/devices` listed the three others online, and the SoundTouch 10's `GET /api/devices` listed it online) | open: rerun on the release candidate, its code changed since. Earlier: pass 0.1.0-alpha.36 sha256:acd19194 2026-12-19 (no NSS warning in the support bundle, answers a `_soundtap._tcp` query, and lists the ST20 while the ST20 lists it) |
| Spotify discovery evidence: on a fresh install `GET /api/spotify/status` says `discovery` `registered` with an empty `discoveryError`, and the debug bundle's discovery section has `spotify    : registered` (this also proves soundtapd reads `/run/soundtap/spotify`, mode 0711) | 0.1.0-alpha.44 sha256:fb5ea3ef 2026-12-23 (right after an install from stock: `GET /api/spotify/status` says `discovery` `registered` with an empty `discoveryError`, the debug bundle has `spotify    : registered`) | open | open: partial, on 0.1.0-alpha.44 sha256:fb5ea3ef 2026-12-23, on the new slot after the update: `GET /api/spotify/status` says `discovery` `registered` with an empty `discoveryError`, and the bundle's discovery section has `spotify    : registered`. Still to do: the same after a first install from stock | open |
| Multiroom leader | open: rerun on the release candidate, the pass names no build. Earlier: pass 2026-11-13 | open: rerun on the release candidate, the pass names no build. Earlier: pass 2026-11-14 | open: rerun on the release candidate, its code changed since. Earlier: pass 0.1.0-alpha.41 sha256:08d4da0d 2026-12-22 (leading the ST300, both muted at volume 0 on a silent stream: it invited the ST300 and the ST300 followed within 1 s for 30 s, left from either side and regrouped; an invite 10 s after the ST300 stopped leading was taken at once, no 409). Before: pass 193ea048 development build sha256:14971562 2026-12-21 (the 0.1.0-alpha.40 code in the alpha profile; leading the ST300 on 0.1.0-alpha.40, muted on a silent stream, follower in sync with `underruns_delta` 0, and again after its own reboot. The first invite, seconds after the ST300 stopped leading, was refused with 409 Conflict; the second, after the ST300 logged `snapclient parked`, worked) | open: rerun on the release candidate, its code changed since. Earlier: pass 0.1.0-alpha.41 sha256:08d4da0d 2026-12-22 (leading the ST20, both muted at volume 0 on a silent stream: the ST20 followed within 1 s for 30 s, left from either side and regrouped; an invite 10 s after the ST20 stopped leading was taken at once, no 409). Before: pass 0.1.0-alpha.40 sha256:fa952cf8 2026-12-21 (leading the ST20 on the 193ea048 development build, muted on a silent stream, follower in sync with `underruns_delta` 0; the ST20 left with an empty host and the group list followed) |
| Multiroom follower | open: rerun on the release candidate, the pass names no build. Earlier: pass 2026-11-14 | open: rerun on the release candidate, the pass names no build. Earlier: pass 2026-11-13 | open: rerun on the release candidate, its code changed since. Earlier: pass 0.1.0-alpha.41 sha256:08d4da0d 2026-12-22 (following the ST300, muted on a silent stream: following within 1 s and held 30 s, gone within 1 s when it left or was taken out through the ST300, regrouped). Before: pass 193ea048 development build sha256:14971562 2026-12-21 (following the ST300 on 0.1.0-alpha.40: in sync, `underruns_delta` 0, left with an empty host into standby; regrouping and a leader restart with the ST20 following not rerun, last on 0.1.0-alpha.36 sha256:acd19194 2026-12-19) | open: rerun on the release candidate, its code changed since. Earlier: pass 0.1.0-alpha.41 sha256:08d4da0d 2026-12-22 (following the ST20, muted on a silent stream: following within 1 s and held 30 s, gone within 1 s after leaving; when the ST20 rebooted while leading it buffered, followed it into standby and rejoined by itself 2 s after the ST20 played again). Before: pass 0.1.0-alpha.40 sha256:fa952cf8 2026-12-21 (following the ST20 on the 193ea048 development build; when the ST20 rebooted it buffered, followed it into standby, and rejoined by itself 3 s after the ST20 played again, in sync with `underruns_delta` 0 for 90 s) |
| Follower moves on before the leader knows it: follow leader A, and within 5 s follow leader B (or leave); A's snapserver (`GET /api/multiroom` on A) never lists this speaker's client in its group afterwards | open | open | open: rerun on the release candidate, its code changed since. Earlier: pass 0.1.0-alpha.36 sha256:acd19194 2026-12-19 (the ST300 leading; left 3 s after the follow, and the ST300 never had it as connected or member in the next 30 s) | open: rerun on the release candidate, its code changed since. Earlier: pass 0.1.0-alpha.40 sha256:fa952cf8 2026-12-21 (the ST20 leading on the 193ea048 development build; left 3 s after the follow, and the ST20 never had it as connected or member in the next 30 s) |
| Multiroom on the FLAC stream (section D.6): leader CPU and follower dropouts against PCM, steady through source restarts | open | open | open | open |
| Multiroom sync to the ms (section D.7): recorded offset within 20 ms with each model leading, after 10 minutes and after a follower underrun | open | open | open | open |
| snapserver restarted (`kill $(pidof snapserver)`) 10 times while a leader leads a follower: the log shows no `snapclient` exit with `signal: segmentation fault` or `signal: aborted`, and the follower plays again after each restart | open | open | open | open |
| TuneIn | 0.1.0-alpha.44 sha256:fb5ea3ef 2026-12-23 (preset 1 from standby in `PLAY_STATE` after 4.6 s and for 60 s, no buffer underrun and one ALSA underrun; the station and its song title and artist in `/api/now`) | open: rerun on the release candidate, the pass names no build. Earlier: pass 2026-10-21 | 0.1.0-alpha.44 sha256:fb5ea3ef 2026-12-23 (silent: preset 1 muted at volume 0, `PLAY_STATE` after 2.4 s and steady for 30 s, `bufferUnderruns` 0) | open: rerun on the release candidate, the pass names no build. Earlier: pass 2026-11-13 |
| Spotify | open: rerun on the release candidate, the pass names no build. Earlier: pass 2026-11-04 | open: rerun on the release candidate, the pass names no build. Earlier: pass 2026-10-21 | open: rerun on the release candidate, the pass names no build. Earlier: pass 2026-10-21 | open: rerun on the release candidate, the pass names no build. Earlier: pass 2026-11-24 (report) |
| AirPlay (via Music Assistant) | open: Music Assistant reruns on the release candidate, its pass names no build. Earlier: pass 2026-11-04 (Music Assistant). The sender's slider and mute, with OwnTone 29.4 on the Pi as the AirPlay 2 sender: 0.1.0-alpha.43 sha256:81fccb71 2026-12-23 (a silent track; the sender's volume 0, 10, 20, 10, 0 read on the speaker as 0, 1, 2, 1, 0 within 2.5 s, logged as `volume change` with `origin=airplay`; the sender at 0 (its mute) left the speaker at volume 0, still in `PLAY_STATE`; muting and unmuting in the web app while AirPlay played kept `PLAY_STATE` and the level; OwnTone's slider did not follow the web app's volume; the web UI not watched) | open | open | open |
| Bluetooth | 0.1.0-alpha.44 sha256:fb5ea3ef 2026-12-23 (the Pi as the phone, digital silence, volume 3: paired in the window, streamed, volume both ways over AVRCP, reconnected with the window closed; see the Bluetooth rows of the open table) | open: rerun on the release candidate, the pass names no build. Earlier: pass 2026-11-17 | n/a (Series I) | open: rerun on the release candidate, the pass names no build. Earlier: pass 2026-11-17 |
| Bluetooth to Spotify: with a phone playing over Bluetooth, pick the speaker in the Spotify app; the switch has no pops or crackle, and the log has no `audio pcm health` line with owner `SPOTIFY` and `source_realtime_pct` above 100 (two writers on the bus). Then back to Bluetooth, also without pops | open | open | n/a (Series I) | open |
| Switch to AirPlay, Spotify or Bluetooth from radio, a DLNA track, AUX and a multiroom follow (each by the app or the phone, not the panel); no click or tail of the old source at the switch, and the log has no `audio pcm health` line with `source_realtime_pct` above 100 just after the `source switch` line | open: partial, on 0.1.0-alpha.43 sha256:81fccb71 2026-12-23, silent (OwnTone on the Pi as the AirPlay sender, digital silence): from the radio to AirPlay, started by the sender, `PLAY_STATE` at once and sound on the bus after 1.5 s (`source audio plays` `after_ms=1467`); AirPlay took the sender's volume 0 at the switch; no `audio pcm health` line went above 99 % `source_realtime_pct`, but a `DAC underrun` came at the switch (a possible click). Not in this row but run with it: from Bluetooth to a preset by the app, `PLAY_STATE` after 6.1 s. Still to do: Spotify and Bluetooth from the radio; the switches from a DLNA track, AUX and a multiroom follow; clicks by ear | open | open (Bluetooth n/a, Series I) | open (no AUX) |
| Source switch without an app (ADR 0138): with a phone playing over Bluetooth, press a radio preset on the panel, then the Bluetooth key, then AUX; each switch has no pops or tail of the old source, and the log has no `audio pcm health` line with `source_realtime_pct` above 100 just after the `source switch` line. While the radio plays, start music on the paired phone: it is not heard | open | open | open (Bluetooth n/a, Series I) | open (no AUX) |
| Rapid switches (ADR 0138): press five different presets and source keys within two seconds while something plays; the speaker ends on the last one pressed, plays it without crackle, and Bluetooth only plays when it is the last | open | open | open (Bluetooth n/a, Series I) | open |
| AUX | open: rerun on the release candidate, the pass names no build. Earlier: pass 2026-11-24 (report) | open: rerun on the release candidate, the pass names no build. Earlier: pass 2026-11-12 | open: rerun on the release candidate, the pass names no build. Earlier: pass 2026-11-12 | n/a |
| DLNA | 0.1.0-alpha.44 sha256:fb5ea3ef 2026-12-23 (a Pi media server's folder of five 60 s silent WAV tracks played as a queue from track 1 into track 2, with seek, and three tracks through a controller's `SetNextAVTransportURI`; see the DLNA rows below) | open: rerun on the release candidate, the pass names no build. Earlier: pass 2026-11-14 | 0.1.0-alpha.44 sha256:fb5ea3ef 2026-12-23 (silent: a folder of three 60 s WAV tracks of digital silence from a stand-in media server on the Pi (a script, not a real media server such as minidlna) played in order through `POST /api/upnp/play`, muted at volume 0) | open: rerun on the release candidate, the pass names no build. Earlier: pass 2026-11-15 |
| URL notifications during playback (section B.2). A good clip plays and restores the source volume. A URL returning 404 gives HTTP 502 and leaves the source at listening volume | open: partial, on 0.1.0-alpha.43 sha256:81fccb71 2026-12-23, silent (a 3 s clip of digital silence over a silent stream from the Pi, at volume 3): the clip answered 200 and was announced at the gain of volume 10 (notifications play no lower than 10), while the speaker's volume read 3 throughout and the stream stayed in `PLAY_STATE`; a clip URL answering 404 gave HTTP 502 `clip server returned HTTP 404`, and the stream kept playing at 3. Still to do: the dip and its recovery, by ear | open | open | open |
| Browse an empty DLNA container through `/api/upnp/browse`; expect HTTP 200 with `[]` | 0.1.0-alpha.44 sha256:fb5ea3ef 2026-12-23 (HTTP 200 with `[]`) | open | 0.1.0-alpha.44 sha256:fb5ea3ef 2026-12-23 (`/api/upnp/browse` of an empty container answered 200 with `[]`) | open |
| Play a DLNA folder of 60-second WAV tracks with duration metadata. On the first and subsequent tracks, `/api/position` progresses with a duration of 60000 ms. Seek partway through and confirm the position and audio resume there | 0.1.0-alpha.44 sha256:fb5ea3ef 2026-12-23 (a Python media server on the Pi, silent WAV with `Range` support, volume 3: `/api/position` rose with `durationMs` 60000 on the first and the second track; a seek to 40000 read 41277 ms 2 s later and played on from there, the server saw a `Range` request at that offset) | open | open: partial, on 0.1.0-alpha.44 sha256:fb5ea3ef 2026-12-23, silent, muted at volume 0: on all three tracks `/api/position` progressed with `durationMs` 60000, the first track included; a seek to 40000 ms 15 s into the first track held the position at 40000 for about 5 s and then it progressed from there; tracks 2 and 3 took about 63 s and 60 s; `bufferUnderruns` 0 before and after. Still to do: hear the audio resume at the seek point | open |
| Support bundle from a Wi-Fi speaker with Bluetooth paired. Inspect the ZIP and plain-text snapshot for numbered MAC labels in network details and logs. The access point BSSID and speaker and paired device addresses do not appear, also not inside an IPv6 address (`fe80::…ff:fe…` in the avahi lines) | 0.1.0-alpha.44 sha256:fb5ea3ef 2026-12-23 (with the Pi paired and connected: neither the Pi's nor the speaker's Bluetooth address, the speaker's Wi-Fi address nor the access point's BSSID appear in the ZIP or its `debug.txt`, in any of four spellings or as an EUI-64 in an IPv6 address; numbered `<mac-N>` labels are used instead) | open | 0.1.0-alpha.44 sha256:fb5ea3ef 2026-12-23 (ZIP and text snapshot: 104 forms of 26 addresses searched, the speaker's MAC and the access points' BSSIDs with and without colons and inside IPv6 addresses; none found, network details and logs show numbered `<mac-N>` labels; Bluetooth n/a, Series I) | open: rerun on the release candidate, its code changed since. Earlier: pass 0.1.0-alpha.40 sha256:fa952cf8 2026-12-21 (a phone paired: the ZIP and the snapshot scanned for 23 real values, the BSSIDs, the speaker's own id and MAC tail and the phone's address with and without colons among them: none found, 7 numbered `<mac-N>` labels, no MAC in text; the scanner's IPv6 hits were the SSDP group and a log word, not addresses) |
| Radio stall: block the station's addresses for 30 s while TuneIn plays. `/api/now` shows `BUFFERING_STATE` within about 2 s of the read-ahead running dry (log: `radio read-ahead ran dry, showing buffering`) and `PLAY_STATE` once audio plays again | 0.1.0-alpha.44 sha256:fb5ea3ef 2026-12-23 (TuneIn preset 1 through the Pi test access point, muted at volume 0, with its upstream cut: a 5 s cut was bridged in `PLAY_STATE` with no underrun; after a 30 s cut `radio read-ahead ran dry, showing buffering` 10 s in and `BUFFERING_STATE` in the same 0.5 s sample, the stream ended after 15 s without data, and `PLAY_STATE` came back by itself 7.1 s after the upstream did, without a restart) | open: rerun on the release candidate, its code changed since. Earlier: on 0.1.0-alpha.41 sha256:08d4da0d 2026-12-22 a 5 s cut of the Pi test access point's upstream was bridged in `PLAY_STATE` with no underrun (TuneIn preset 1, muted at volume 0, `radio read-ahead: data again` after a 7.3 s gap); the 30 s block was never run | open: rerun on the release candidate, its code changed since. Earlier: on 0.1.0-alpha.41 sha256:08d4da0d 2026-12-22 a 5 s cut of the Pi test access point's upstream was bridged in `PLAY_STATE` with no underrun (TuneIn preset 1, muted at volume 0, `radio read-ahead: data again` after a 7.8 s gap); the 30 s block was never run | open: rerun on the release candidate, its code changed since. Earlier: on 0.1.0-alpha.41 sha256:08d4da0d 2026-12-22 a 5 s cut of the Pi test access point's upstream was bridged in `PLAY_STATE` with no underrun (TuneIn preset 1, muted at volume 0, `radio read-ahead: data again` after a 7.5 s gap). On 0.1.0-alpha.40 sha256:fa952cf8 2026-12-21 a stand-in passed, a silent custom station on the LAN that sent nothing for 30 s (`BUFFERING_STATE` 2.6 s into the stall, `radio read-ahead ran dry, showing buffering`, `PLAY_STATE` again after the block lifted; a 5 s stall was bridged). Never run: a real TuneIn station with its addresses blocked |
| A stream URL of the owner's own on a private LAN address (Custom Station page) is read ahead like a public station, on purpose (ADR 0041, *A stream URL of the owner's own is a station*): with the stream served as HTTP 200, `audio/mpeg` and no length, `/api/now` reaches `PLAY_STATE` and the log says `radio read-ahead: playing`, with no `radio read-ahead off` line and no `refusing to connect to non-public address` | 0.1.0-alpha.44 sha256:fb5ea3ef 2026-12-23 (an ICY stream of silence from the Pi, HTTP 200, `audio/mpeg`, no length: `PLAY_STATE` after 8.7 s, `radio read-ahead: playing`, no `radio read-ahead off` and no `refusing to connect to non-public address`; its ICY title showed in `/api/now`) | open | 0.1.0-alpha.44 sha256:fb5ea3ef 2026-12-23 (an endless silent MP3 from a host on the LAN, muted at volume 0: `PLAY_STATE` after 8.8 s and steady for 60 s, `radio read-ahead: playing` at 128 kbps, no `radio read-ahead off` and no `refusing to connect to non-public address`) | open |
| Play three DLNA tracks back to back through a controller's `SetNextAVTransportURI`, at volume 3 or muted. `bufferUnderruns` in `GET /api/health` is the same 10 s after the last track ends as before the first | 0.1.0-alpha.44 sha256:fb5ea3ef 2026-12-23 (volume 3, 60 s silent WAV tracks from the Pi through `SetAVTransportURI`, `Play` and `SetNextAVTransportURI`: the three tracks followed each other about 60 s apart; `bufferUnderruns` the same 10 s after the end as before the first) | open | 0.1.0-alpha.44 sha256:fb5ea3ef 2026-12-23 (muted at volume 0, three 20 s WAV tracks of digital silence through `SetAVTransportURI`, `Play` and `SetNextAVTransportURI` from a script control point on the Pi; each answered 200 and the tracks played back to back; `bufferUnderruns` the same 10 s after the last track ended as before the first) | open |
| Rename through `PUT /api/settings` while in standby: a UPnP control point sees the new `friendlyName` without a restart. An `ssdp:byebye` and then an `ssdp:alive` go out for every target, answers to an M-SEARCH for `ssdp:all` and for `urn:schemas-upnp-org:device:MediaRenderer:1` lead to a `desc.xml` with the new name and never the old one, and after a rename back the old name is shown again; the UDN stays the same | 0.1.0-alpha.43 sha256:81fccb71 2026-12-23 (silent, in standby, from the Pi as a script control point: no GUPnP tools or VLC on the Pi. Renamed to `Zolder UPnP test` and back to `Zolder`. Each rename sent 6 byebyes, then 6 alives, all within 0.08 s of the request. The one LOCATION in the M-SEARCH answers (`/upnp/desc.xml`) then served the new name and never the old one, with the same UDN throughout. The four other renderers on the LAN kept their own names. An alive came again within 35 s. Standby and volume 3 kept. A control point with a cache (BubbleUPnP, VLC) not tried) | open | open | open |
| Presets taken over from stock: after the first start, `GET /api/presets` twice; every TuneIn preset has a `logo` that loads | 0.1.0-alpha.44 sha256:fb5ea3ef 2026-12-23 (on the first start after an install from stock: both reads the same; the TuneIn presets 1-3 each had a `logo` that loaded, the Radio Browser preset in slot 4 has none) | open | open: partial, on 0.1.0-alpha.44 sha256:fb5ea3ef 2026-12-23, on the first start after an update (not after an install from stock), both reads of `GET /api/presets` were the same and the logos of the five TuneIn presets loaded (200 `image/png`); preset 6 is Spotify and has none. Still to do: the first start after an install from stock | open: on 0.1.0-alpha.40 sha256:fa952cf8 2026-12-21, on the first start after an update (not after an install from stock), both reads were the same and all 6 TuneIn presets had a logo that loaded. Still to do: the first start after an install from stock |
| Confirmation on the speaker: volume held 5 s does not confirm, and the volume changes | open | open | open | open |
| Confirmation on the speaker: a short press (under 2 s) of another key does not confirm and does nothing else | open | open | open | open |
| Confirmation on the speaker: a key held 2 s confirms, and no preset plays or stores (ST300: the bar has no buttons; a remote key confirms) | open | open | open | open |
| Confirmation on the speaker: a key (not volume) pressed about 1 s before the request starts and held through confirms 2 s after the request began, and nothing plays, stores or switches (log: `button already down held for a waiting request`, then `button confirmed a request`; no `button store`); a key held 3 s before the request does not confirm it (ST300: a remote key) | open | open | open | open |
| Confirmation on the speaker: the IR remote does not confirm | n/a (no IR) | open | open | n/a (no buttons: the remote confirms) |
| Confirmation on the speaker: read the `producer` soundtapd logs for a remote key held to confirm | n/a | n/a | n/a | open: rerun on the release candidate, its code changed since. Earlier: pass 2026-11-20 (bench bar, dev STU sha256 b202cb87: Preset 1 held 2.0 s confirmed GET /api/debug, producer=2; the bar has no buttons) |
| Confirmation on the speaker: a second request replaces the first (409 `confirm_superseded`), and a hold confirms the second | open | open | open | open |

## Smoke test per speaker on the release candidate

Every speaker gets this on the release candidate, whatever rows carry over from earlier builds.
It runs on the production image with the candidate's own `.stu`, from a paired client, at volume
3 or lower. Record the artifact's version and SHA-256, the date and each result in the test report.

1. **Install.** Install the candidate through the route of the chosen scenario (the ST20 with its
   bundled BCO app). `GET /api/version` and `GET /api/health` (`boot`) name the candidate's
   version, commit and slot.
2. **Reboot.** `POST /api/reboot`. The speaker comes back and confirms the boot: the slot is
   confirmed and the U-Boot boot count is cleared in `GET /api/health` (`boot`).
3. **Play 20 s at volume 3.** Start a radio station from standby the way the safety rules allow,
   read the volume back at 3, poll it while it plays, and see `PLAY_STATE` for 20 s with no
   underrun. Return the speaker to standby.
4. **Wi-Fi rejoin.** With only that network saved, take the access point away for 60 s and bring
   it back: the speaker is on its saved network again within two minutes, with no setup network
   left on air. With a second network saved the speaker may move to it while the access point is
   away and stays there when the access point returns (wpa_supplicant does not roam back to a
   higher-priority network once it is joined to another); it then counts as passed when it is on
   either saved network within two minutes with no setup network on air.
5. **Health.** `GET /api/health` answers 200 with the candidate's version, the confirmed slot and
   no failed check.

A failure in any step stops the release candidate. The smoke test does not replace the rows a
later fix touched: those are rerun on the candidate as the carry-over rule says.

## Feature evidence by model

The test status behind the owner pages lives here, not in them: the
[compatibility page](../owners/compatibility.md) says what SoundTap offers on each model, this
table says what has been seen on hardware. ST20 means Series I unless noted; Series II runs the
same package and works as Series I.

A feature's status describes evidence, not release approval:

- **Observed**: reported on this model's hardware. The note or evidence column names the
  observation; older entries without a linked run are historical reports, not proof for the
  current candidate.
- **Built**: implemented, without a complete hardware pass for the feature. A partial bench
  observation can be recorded in the note.
- **No**: the hardware is absent or the feature is intentionally unsupported; see the note.

The [release checklist](#release-checklist-per-model) tracks validation for each release.
**Supported** means the model must pass its checklist before release. The
[WLA](#wireless-link-candidate-validation) and [ST300](#soundtouch-300-candidate-validation)
sections are not completed runs: WLA and ST300 features stay Built until a feature-specific
observation exists.

Each Observed cell has an evidence entry for that model. **Missing run** marks a historical
report whose run is not in the repository's documentation; do not cite it as verified hardware
support. Linked summaries and excerpts say which build, hash or capture they lack. Evidence from
a stock path does not carry over to the current boot chain, and no hardware was retested to
fill this table. The [source register](../../os/stock/PROVENANCE.md#reverse-engineering-source-register)
tracks the inputs and gaps behind the model notes.

| Feature | ST10 | ST20 | WLA | ST300 | Note | Evidence by model |
| ------------------------------------------------ | ------- | ------- | ----- | ----- | ---------------------------------------------------------------------------------------------------------------------------------------------------- | --- |
| Web UI + JSON API | Observed | Observed | Built | Built | ST20 remains experimental overall | ST10: Missing run; ST20: [LAN/API response, 2026-10-06](st20/bco-network-card.md#lan-and-api-response) (historical summary; build/capture missing, not every route) |
| TuneIn playback | Observed | Observed | Built | Built | Historical ST20 report covers raw PCM/TuneIn on an earlier chain; current-candidate output needs a new recorded pass. | ST10: Missing run; ST20: [2026-08 RAM/USB observation](#st20-candidate-validation) (old boot chain; no current-candidate run) |
| Spotify Connect (librespot) | Observed | Built | Built | Built |  | ST10: Missing run |
| AirPlay 2 (shairport-sync) | Observed | Observed | Built | Built | Report on ST20 Series I, 2026-12-16. Series II runs the same package and works as Series I. | ST10: Missing run; ST20: Missing run |
| Bluetooth A2DP sink | Observed | Built | Built | Built | ST20 Series I/II have no Bluetooth; Series III is offline-covered only. ST300: picked over the processor link; the checklist records a pass on 2026-11-17 without a candidate hash. | ST10: Missing run |
| Bluetooth AVRCP skip (`NEXT_TRACK`/`PREV_TRACK`) | Observed | Built | Built | Built | ST10: next and play/pause from an iPhone reported working on 2026-12-21. The other models need a phone on hardware to confirm. One phone at a time: a second paired phone that connects takes over | ST10: Missing run |
| Multiroom (Snapcast) | Observed | Observed | Built | Observed | ST300: the TV input can be shared with a group | ST10: [2026-10-10 follower measurement](#multiroom-measurements) (60 s with ST20 leader; build/hash missing); ST20: [release checklist](#release-checklist-per-model), 0.1.0-alpha.36 sha256:acd19194 2026-12-19 (leading and following the ST300); ST300: [release checklist](#release-checklist-per-model), 0.1.0-alpha.36 sha256:acd19194 2026-12-19 (leading and following the ST20) |
| UPnP/DLNA renderer | Observed | Built | Built | Built |  | ST10: [Music Assistant 2.6.3 playback checks](#music-assistant-checks) (summary only; date/build/capture missing) |
| UPnP ContentDirectory browse | Observed | Built | Built | Built | Browse and play from external media servers; ST20 hardware unconfirmed | ST10: Missing run |
| UPnP presets | Observed | Built | Built | Built | Source/type/location persisted; survive reboot | ST10: Missing run |
| Recently played | Observed | Built | Built | Built | Up to 50 entries; TuneIn and known Spotify URIs can replay. Other identified playback may be listed without a replay location; Bluetooth is excluded. | ST10: Missing run |
| Apple Home via AirPlay 2 | Observed | Observed | Observed | Observed | The speaker appears in Home as an AirPlay speaker, with its volume slider. Report on ST20 Series I, 2026-12-16; Series II works as Series I. Volume shown and set in Home on 0.1.0-alpha.34 (2026-12-17, also on the ST20, which showed no volume before) and on 0.1.0-alpha.35 (2026-12-18). WLA and ST300: reported working, 2026-12-21. | ST10: Missing run; ST20: Missing run; WLA: Missing run; ST300: Missing run |
| MQTT | Observed | Built | Built | Built |  | ST10: Missing run |
| Front-panel keypad | Observed | Observed | No | No | WLA: two buttons, no keypad. ST300: the bar has no buttons; its remote's keys arrive over the processor link. ST20: buttons and hold-to-store reported working on 2026-12-08 | ST10: Missing run; ST20: Missing run |
| Status LEDs | Observed | Built | Built | Built | ST20 Wi-Fi PWM lamps are implemented alongside the OLED; ST300 sends network status to its lamp-owning processor. These are code paths, not new hardware passes. | ST10: Missing run; WLA: [2026-09-19, sysfs sample](wla/led-behaviour.md#what-soundtap-does-with-it) (partial: colour labels unconfirmed) |
| OLED standby screen (clock) | No | Observed | No | No | Userspace `/dev/spidev1.0`; no `/dev/fb0`. Clock seen on the panel (2026-11-20, then still with a weather line, since removed); reported working on 0.1.0-alpha.34, 2026-12-17. | ST20: Missing run |
| IR remote | Observed | Observed | No | Observed | ST10 and ST20: rc-core `/dev/lirc0`; the linked run covers preset, power and volume. ST300: through the processor; reported working on 2026-12-19. | ST10: [2026-09-23, key log](st10/remote-control.md#proven-on-hardware-2026-09-23) (excerpt only; candidate hash missing); ST20: [2026-10-10](#passed-on-hardware), confirmed on the bench 2026-11-20 (build/capture missing); ST300: Missing run |
| Wired Ethernet | No | Built | No | Built | ST20: the BCO's port, DHCP at boot and after a BCO reset, seen on hardware 2026-11-10. ST20 Series III (preview): its rear port is enabled in the device tree as stock wires it, untested; nothing on that board has been seen. ST300: the CPSW rear port, with the wired state reported to the bar's processor (ADR 0109); a DHCP lease and traffic over the cable were seen on the bar 2026-11-16, cable pull and the lamp not yet | ST20: 2026-11-10 hardware report (DHCP at boot and after BCO reflash; exact build/hash missing, cable replug untested) |
| Wi-Fi setup AP | Observed | Built | Built | Built | ST20: the AP runs on SoundTap's own BCO app, driven by hostapd as on the ST10 (ADR 0031). With SoundTap's own BCO core it never went on air (the core has no beacon timer); the app now sends the beacons itself. On 2026-11-27, after 0.1.0-alpha.7's setup-AP fixes, a phone joined it and got an address; saving the home network through it was not recorded, so the feature stays Built | ST10: Missing run; ST20: [2026-11-27, main after 0.1.0-alpha.7](install-records.md#wi-fi-security-runs) (partial: phone joined and got an address) |
| Wi-Fi security | Built | Built | Built | Built | Open, WEP (40/104-bit, open system and shared key), WPA and WPA2 with TKIP or AES on every model ([ADR 0136](../decisions/0136-every-network-stock-joined-and-wpa3.md)). No WPA3, by decision of 2026-12-01: a WPA2/WPA3 mixed network joins over WPA2, a WPA3-only network does not, and the settings say it only accepts WPA3 and to set the router to WPA2 or WPA2/WPA3. Management frame protection is optional where the radio supports it: the ST20 has it, WLA, ST10 and ST300 do not (the WL1835's mainline driver has no BIP), so a PMF-required network does not join there. ST20, saved through the API on a test access point: WPA2 (CCMP or TKIP), WPA/WPA2 mixed, WPA with TKIP, PSK-SHA256 with PMF required, channel 13 and WEP (open system and shared key) joined and stayed 5 minutes; a hidden network has no verdict, an open network was not run. A partial pass, so the feature stays Built; none of it has run on the other models | ST20: [2026-11-27/28, main between 0.1.0-alpha.7 and alpha.8](install-records.md#wi-fi-security-runs) (partial: join and 5 minutes only); others: no run |
| Backup / restore / factory reset | Observed | Built | Built | Built |  | ST10: Missing run |
| Local password on admin routes | No | No | No | No | The LAN is trusted: no password or household token (ADR 0055) | — |
| Firmware update from the web UI | Observed | Observed | Built | Built | One universal STU through `/api/firmware`, written to the inactive slot and booted from it | ST10: Missing run; ST20: Missing run |
| SoundTap USB-stick recovery | Observed | Observed | No | Built | ST20: the SoundTap file and the way back to Bose by stick both passed (2026-12-14, 0.1.0-alpha.32, confirmed 2026-12-15). ST10: the SoundTap file installed (2026-11-28); the way back to Bose passed on 2026-12-04 (development build of alpha.13 with the environment allow-list fix) and again on 2026-12-18 from 0.1.0-alpha.35, on the current U-Boot. ST300: no stick run yet (remote-triggered). WLA: no stick route (dropped 2026-12-01); SoundTap's `soundtap-recovery` tool is proven over ROM USB on the WLA. Exact-candidate recovery remains a separate gate (ADR 0009). | ST10: [2026-11-28 and 2026-12-04](install-records.md#usb-stick-runs) (SoundTap file installed; way back to Bose passed); ST20: [2026-12-14, 0.1.0-alpha.32](install-records.md#usb-stick-runs) (SoundTap file and way back to Bose passed); WLA: [no stick route, dropped 2026-12-01](install-records.md#usb-stick-runs); ST300: no run |

Rules for this table:

- New Observed entries need a linked run naming model, build, procedure and result. Static
  reverse engineering or an offline test is not a hardware observation.
- No release goes out while an ST20 check in [ST20 candidate validation](#st20-candidate-validation)
  is open.
- A release candidate needs exact-byte approval; no downgrade path has a recorded run.
- SPL/U-Boot, kernel and rootfs are in scope. Hardware writes still need explicit permission
  and a proven recovery plan; mtd0–mtd4 writes need fresh permission for each write on every model.
  Persistent NAND must never be formatted automatically.

### Music Assistant checks

Music Assistant 2.6.3 ran in Docker on a Raspberry Pi against the ST10, the ST20 and the WLA.
It found each speaker twice without any setting: as a DLNA renderer and as an AirPlay
receiver. The record has no date, SoundTap build or capture; it is a historical summary, not
a pass for a later candidate. AirPlay from Music Assistant has played on the Wireless Link,
with pause, resume and seek; keeping AirPlay players in sync with each other, and a Music
Assistant group that mixes SoundTap with other speakers, have no recorded run.

Measured first, then fixed in the DLNA renderer: GENA eventing (before it, a pause made on the
speaker showed in Music Assistant about 25 s late), a pause that keeps the source,
`SetNextAVTransportURI` for Music Assistant without flow mode, concurrent NOTIFYs, a running
`RelTime`, the DIDL's artist and cover, and FLAC in the rootfs's ffmpeg.

With flow mode on and FLAC output, all three speakers passed the same twelve checks: play and
the progress bar running; pause, resume and seek; next and previous; volume, mute and unmute
from Music Assistant; a volume change and a stop made on the speaker showing in Music
Assistant. Playing to a SoundTap multiroom leader made its followers play along.

Not working in that run: with flow mode off, about 2 s of silence between tracks and no seek;
in flow mode the speaker shows "Music Assistant" instead of the track; after a speaker restart,
Music Assistant can keep a player it cannot control.

## Checks before the first release

The checks that stand between the alpha series and 1.0.0.

### Passed on hardware

- The [Android app](https://play.google.com/store/apps/details?id=app.soundtap) finds speakers, installs SoundTap and controls playback.
- **SoundTouch 20 Series II** passed: it runs the Series I package, the same as Series I.
  `0.1.0-alpha.8` took over Wi-Fi and the clock from stock on 2026-11-29, and going back to
  Bose on that Series II was reported working on 2026-12-01 ([ST20 candidate validation](#st20-candidate-validation)).
  Validated by decision of 2026-12-16.
- **Release route.** `build.yml` builds `main` on the public repository, and 0.1.0-alpha.1 up
  to 0.1.0-alpha.18 were published from it. alpha.16 (2026-12-05) and alpha.18 (2026-12-06) went
  through `release-all.yml` in one run: production build, CVE check, install gates for all four
  models, signed drafts, the approval of the `rollout` environment, then publication with
  the first-install feeds.
- **Signed updates.** Published SoundTap packages are signed; a speaker that fetches
  a release updates after one confirmation in the app, and every upload waits for the press on
  the speaker ([ADR 0048](../decisions/0048-signed-updates.md)).
- **No SSH in production.** Release images carry no SSH server and no root login; support goes
  through the support bundle in the web UI ([ADR 0119](../decisions/0119-no-ssh-in-production.md)).
- **Security audit** of a production image, against the
  [threat model](../decisions/0113-threat-model.md), and a dependency audit for Go and npm on
  every pull request. Changes that matter wait for a key held on the speaker, or on the remote
  for the SoundTouch 300 ([ADR 0055](../decisions/0055-household-token-and-windows.md)).
- **Public home.** The repository is public under GPL-3.0 at
  [stein155/soundtap](https://github.com/stein155/soundtap).
- **One bootloader for every speaker**, installed and rebooted ten times on the ST10, ST20 and
  ST300 in a development build; the Wireless Link installed it and passed ten reboots and a
  memory test on the final development build, and its boot chain was read back and restored over USB.
  On 2026-12-06 the Wireless Link passed the bootloader checks of the current chain: memory
  tests (2 x 10 minutes, no failures), 20 cold and 20 warm confirmed boots, and 5 out of 5 starts
  over ROM USB that read the boot partition back intact. The ST10 passed 10 install and reboot
  cycles and 20 warm reboots on alpha.17, whose boot and install code alpha.18 keeps.
- **Going back to Bose by USB stick** on the ST10: on 2026-12-04 a development build of alpha.13
  with the environment allow-list fix took it back to stock Bose software (volume down + preset 4
  at power-on). Before that fix the stick failed on the ST10 with `-27`. On 2026-12-18 it went
  back to Bose by stick again from 0.1.0-alpha.35, on the current U-Boot. The ST20 took the
  SoundTap file and Bose's file from a stick on 2026-12-14 (alpha.32).
- **Backing up over USB** with `soundtap-recovery`, also for a speaker that does not start
  ([guide](../owners/usb-backup.md)). Proven on the Wireless Link: backup of all 13 partitions, verify,
  boot-chain repair, `.stu` install and rescue (2026-12-03, 2026-12-04); by decision of
  2026-12-02 that counts for the ST10, ST20 (BUSY pad held) and ST300.
- **Bluetooth pairing, clearing pairings and the pairing window, custom radio, song names and
  media-server queues** were rerun on the alpha.13 code, and again on the Wireless Link on
  alpha.18 (2026-12-06): pairing in the window selects Bluetooth, a connection alone takes
  nothing over, clearing pairings during a stream ends it; a custom radio link and song names
  play; a media-server queue of five tracks played in order without an underrun. What each
  release fixes is in the [changelog](../../CHANGELOG.md).
- **Radio through a 5 s network stall** on the Wireless Link on alpha.18 (2026-12-06): both 5 s
  drops were bridged by the read-ahead without an underrun, and after a 30 s drop the stream came
  back by itself 11 s after the network did. Again on 0.1.0-alpha.40 (2026-12-21) with a TuneIn
  preset and the test access point's upstream cut: both 5 s cuts were bridged, and after a 30 s
  cut the stream came back by itself 6 s after the network did.
- **Error paths of the services** on the Wireless Link (2026-12-06, alpha.17 code that alpha.18
  keeps): soundtapd runs as its own user without spare capabilities, the media services come back
  after a crash with a growing delay, and a failing SSH start, a failing Bluetooth reconnect and a
  crashed `bluetoothd` are logged and recovered.
- **Confirm without internet** on the Wireless Link on alpha.18 (2026-12-06): with the router's
  uplink cut, an update installed, its first boot confirmed after 88 s as it does online, and it
  stayed on the new slot for five minutes and through a further reboot, without a rollback.
- **Support bundle privacy** on the ST10, ST20 and Wireless Link on alpha.17 (2026-12-06): the
  bundle showed none of the speakers' serial numbers or MAC addresses, nor test values written to
  the log in every form. alpha.18 keeps the bundle code. On the ST300 on 0.1.0-alpha.40
  (2026-12-21), with a phone paired: none of 23 real values, the serial-unavailable warning
  with the MAC tail masked.
- **Waking up muted** on the ST10, ST20 and Wireless Link on alpha.17 (2026-12-06): a speaker that
  is muted stays muted at its level when it is switched on or a source is chosen. alpha.18 keeps
  the wake code.
- **Audio details:** the ST20 amplifier pop at a multiroom follower's start is gone, and AUX in
  has about 0.19 s of delay, accepted for the first release.
- **IR remote** on the ST10 (2026-09-23) and the ST20 (2026-10-10).
- **Owner docs, API stability tooling** ([ADR 0108](../decisions/0108-http-api-compatibility-for-1-0.md))
  and provenance checks for every blob in the image.

### Blocks the first release

- [x] **Real-phone checks.** Bluetooth from a phone (volume from the phone, reconnecting, two
      phones) and AirPlay 2 from an iPhone (pause, time bar, title, Apple Home) on each model
      that has them. Bluetooth ran with a Pi standing in for the phone, an iPhone on the ST300,
      and an iPhone on the ST10 on 0.1.0-alpha.35 (volume from the phone and now playing
      passed, 2026-12-18). Apple Home with volume passed on 0.1.0-alpha.35. Closed by decision
      of 2026-12-18.
- [ ] **Listening and soak test.** Long playback by ear on every model, including switching
      between sources without pops and multiroom in step by ear. Multiroom by ear passed on
      2026-12-16 across the ST300, ST10 and ST20.
- [ ] **Buttons and IR.** Keypad, LEDs, the ST20's panel (including its standby clock at the
      dimmer level of alpha.18), IR remotes, the ST300's remote hold, and chords held during an
      install. The ST20's panel passed on 0.1.0-alpha.34 (2026-12-17): the wake volume screen,
      language and error screens, standby clock and menus. Starting an update with Volume − +
      Preset 4 held ten seconds while running passed on the ST10 and ST20 (2026-12-17). The
      buttons on the ST10 and ST20 and the ST20's hold-to-store were reported working on
      2026-12-08, and the remote on every speaker on 2026-12-19.
- [ ] **First install and the way back, on the candidate.** First install from Bose's software
      using the [install scripts](../owners/install.md#3-install-automatically), with presets kept.
      Also test the USB stick back to Bose and rollback after unconfirmed boots on the
      release candidate (the Wireless Link's rollback and the ST10's way back by stick carry:
      see the release checklist). The stick passed on the ST20 (2026-12-14, alpha.32) and the ST10
      (2026-12-04, a development build, and 2026-12-18 from alpha.35 on the current U-Boot); the ST300
      has no stick run yet, and the Wireless Link has no stick route: it goes back with
      `soundtap-recovery` over ROM USB, which works on all four models (the ST20 with its BUSY pad
      held).
      On the Wireless Link on 0.1.0-alpha.40 (2026-12-21), back to Bose through `/api/firmware`
      and the first install from Bose's software with `install.sh` passed, name and presets
      kept. Rollback after unconfirmed boots passed there on 0.1.0-alpha.42 (2026-12-22), with
      the four power cuts through a switched socket.
- [ ] **Multiroom and radio on the newest code.** Leader and follower, leaving and regrouping,
      and a leader whose server restarts, between two speakers on alpha.18: alpha.18 changed how
      a leader takes in a new follower, so the two-speaker runs on alpha.17 do not count. The
      Wireless Link's own refusals passed on alpha.18. The ST20 and the ST300 each led and
      followed the other on 0.1.0-alpha.36 (2026-12-19), leaving and regrouping from both sides
      and rejoining after a restart ([release checklist](#release-checklist-per-model)), and
      again on 0.1.0-alpha.40 (2026-12-21, the ST20 on a development build of the same code),
      with the ST300 rejoining after the ST20 leader rebooted, and on 0.1.0-alpha.41
      (2026-12-22): leaving and regrouping from both sides, an invite right after the other
      stopped leading taken without a 409, and the ST300 rejoining after the ST20 leader
      rebooted. Radio through a 5 s network stall passed with TuneIn on the Wireless Link
      (0.1.0-alpha.40, 2026-12-21) and on the ST10, ST20 and ST300 (0.1.0-alpha.41,
      2026-12-22). All of it reruns on the 1.0 candidate: the multiroom and read-ahead code
      changed after 0.1.0-alpha.41.
- [ ] **Support bundle privacy on the ST300.** Passed on 0.1.0-alpha.40 (2026-12-21), with a
      phone paired. It passed on the other three models. It reruns on the 1.0 candidate on every
      model: the support bundle's code changed since.
- [ ] **Smoke test on the candidate** on every speaker: install, reboot, play and health,
      and the same release candidate installed unchanged on all four. It passed on the ST20 and
      the ST300 on 0.1.0-alpha.41 (2026-12-22: reboot to a confirmed boot at U-Boot count 1, 20 s
      of TuneIn at volume 3, health without warnings; the Wi-Fi rejoin not run), after the signed
      0.1.0-alpha.41 package was installed unchanged on all four (2026-12-22); on the Wireless
      Link on alpha.18 and on the ST10 on alpha.17.
- [x] **The automated release flow.** `release-all.yml` builds the candidate from `main`, checks
      it, signs the drafts and publishes them after the `rollout` approval
      ([RELEASING.md](../../RELEASING.md)); the alphas since alpha.16 (up to alpha.35) went this
      way. Closed by decision of 2026-12-18; 1.0.0 takes the same flow.
- [x] **A last pass over the OS packages' known CVEs** (`make os-cves`) on the candidate. Release
      all runs it on every candidate's SBOM and refuses on an open CVE scoring 7.0 or more, or one
      without a score, so the 1.0 candidate gets it automatically. alpha.18 had none.

Wi-Fi checks (joins, the setup network, taking over Wi-Fi from Bose's software) are not rerun
for 1.0, by decision of 2026-12-03; their earlier results stay in the install records.

### Wanted before the first release

- [x] First install from Bose software older than 27.0.6. Recorded on 2026-11-14 with a
      development build from before 0.1.0-alpha.1: the Wireless Link from 20.0.6 and the ST10
      from 22.0.3 ([install records](install-records.md)); these count for the first
      release. The ST20 and the ST300 have only been installed from 27.0.6. The
      installers check no Bose version; [versions.json](../installer/versions.json) and the
      [install guide](../owners/install.md) name the oldest recorded install per model.
- [x] Tests that fail by timing under load, on the CI runner as well as the machines tried
      so far. The tests that failed by timing now run on fake clocks or wait for the event
      they check instead of a fixed time, and the Bluetooth takeover lets the newest phone win
      whatever order the system bus reports the phones in. They passed under CPU load on a
      build machine, and the CI run of the 0.1.0-alpha.41 release commit passed (2026-12-22).
- [ ] Multiroom sync ([ADR 0013](../decisions/0013-multiroom-through-snapcast.md)) checked by ear
      and by recording: followers within about 20 ms of the leader. By ear it passed on
      2026-12-16; the recording is open.

### Status behind the owner pages

The owner pages state what SoundTap does on each model. The runs and gaps behind those
statements:

| Owner-page statement | Status |
| --- | --- |
| SoundTouch 20 Series II: same package as Series I, AirPlay 2 and Apple Home | Passed: runs the same package as Series I; a Series II ran 0.1.0-alpha.8 on 2026-11-29; going back to Bose on it was reported working on 2026-12-01; validated by decision of 2026-12-16 ([ST20 candidate validation](#st20-candidate-validation)). AirPlay 2 and Apple Home: reported on Series I, 2026-12-16; Series II works as Series I |
| Apple Home shows and sets the volume on every model | On the ST20 the speaker describes itself to Home as an output device with volume control. Volume in Home passed on 0.1.0-alpha.34 (2026-12-17, also on the ST20) and on 0.1.0-alpha.35 (2026-12-18). Apple Home on the WLA and ST300 reported working, 2026-12-21 |
| Rollback after unconfirmed boots | Passed on the WLA at the current limit on 0.1.0-alpha.42 (2026-12-22); seen on the ST10 and ST20 at `bootlimit=3`, open at the current limit there and on the ST300; the check without a network has no run |
| One-tap update from the Updates page | ST20 and ST300 on 0.1.0-alpha.36 (2026-12-18, from a paired client), the ST300 again on 0.1.0-alpha.40 (2026-12-21), the WLA on 0.1.0-alpha.43 (2026-12-23); open on the ST10; uploading a file has passed on the four models |
| USB stick | Bose's file back to Bose on the ST10 and ST20 reported working again, 2026-12-21 (build not recorded). ST20: SoundTap file and Bose's file, 2026-12-14, alpha.32. ST10: SoundTap file 2026-11-28, Bose's file 2026-12-04 (development build of alpha.13) and 2026-12-18 (from 0.1.0-alpha.35, current U-Boot). ST300: no run (remote-triggered). WLA: no stick route since 2026-12-01. A first install by stick under Bose's software: no run on any model |
| `soundtap-recovery` (ROM USB) | WLA: detect, backup of all 13 partitions and verify 2026-12-03; boot-chain repair, restore, `.stu` install and rescue 2026-12-04; Bose's software after a rescue to its own stock backup and after an install of Bose's `.stu`, 2026-12-15. Works on the ST10, the ST20 (BUSY pad held) and the ST300 as well: by decision of 2026-12-02 a ROM-USB step proven on the WLA holds for every model |
| Back to Bose from the Updates page | Passed on the four models; not yet from a release candidate. Again with the way back through the update feed and settings kept: ST10, ST20 and ST300 on published 0.1.0-alpha.34 (2026-12-17), the Wireless Link on 0.1.0-alpha.35 (2026-12-17/18). ST20: Bose's software put its own BCO app back by itself |
| Install over the USB service port | No install record; the ST10's port is unconfirmed, and no run from Windows |
| Oldest Bose software | WLA 20.0.6 and ST10 22.0.3 (2026-11-14); ST20 and ST300 only from 27.0.6, ST20 on Series I only |
| Wi-Fi takeover after the install | Passed on the four models, not on every kind of network |
| Wi-Fi kinds | ST20: WPA2, WPA, mixed WPA/WPA2, WEP, channel 13 and PMF required joined ([runs](install-records.md#wi-fi-security-runs)); hidden and open networks open; no per-kind run on the other models |
| Setup network | ST10 and WLA: the home network chosen on the setup page. ST20: a phone joined and got an address (2026-11-27); choosing the home network there open |
| Stock radio presets come over | open on every model |
| Keypad gestures (reset, setup, update) | ST10 seen. Update (Volume − + Preset 4 held ten seconds while running): ST10 and ST20 from alpha.33 to alpha.34, 2026-12-17, the ST10 keeping its name and presets. The ST10's LED blinks during the write instead of staying amber since 0.1.0-alpha.35 (seen 2026-12-17 on a development build with the fix). ST20 reset and setup have no recorded run |
| ST300 USB stick from the remote | no run on a bar |
| IR remote | ST10 2026-09-23; ST20 2026-10-10 and 2026-11-20; reported working on every speaker 2026-12-19; no full checklist run |
| MQTT | ST10 only |
| Multiroom | ST10, ST20 and WLA have each led the other two (2026-11-14); ST300 followed (2026-11-15); the ST300 and ST20 each led and followed the other on 0.1.0-alpha.36 (2026-12-19), on 0.1.0-alpha.40 (2026-12-21, the ST20 on a development build of the same code) and on 0.1.0-alpha.41 (2026-12-22); all of it reruns on the 1.0 candidate. Listening test across the ST300, ST10 and ST20 passed 2026-12-16; reported working again 2026-12-19 |
| Bluetooth and AUX | Bluetooth played on the ST10, WLA and ST300; AUX on the ST10, ST20 and WLA; no end-to-end pass on any model. ST10 with an iPhone, reported 2026-12-21: volume follows both ways between the web app and the phone, next and play/pause work; after a pause about 3 s of music played again a second later, and after the phone disconnected the speaker stayed on Bluetooth instead of going to standby (0.1.0-alpha.40 goes to standby about 5 s after a disconnect; not yet rerun on the ST10). On the Wireless Link on 0.1.0-alpha.41 (2026-12-22), with the Pi standing in for the phone: standby 5.4 s after a disconnect, reconnect, volume from the phone side, and pairing only in the window |
| Stereo pair | no hardware run |
| Music Assistant | [Music Assistant checks](#music-assistant-checks) |
| Preview models | Nothing has run on any preview board, recovery included ([Previews](#previews)) |

## Open hardware checks

This is a model-specific work list. An `open` row still needs the stated speaker test.
A pass records the tested build, date and evidence; it carries to a later candidate only under
the [carry-over rule](#release-checklist-per-model), and is rerun otherwise. Release reports still require the exact artifact SHA-256 and captures.
A merged change alone never establishes a pass. Hardware permissions remain
those of [the contract](../../CONTRIBUTING.md#the-contract); earlier approvals are not renewed here.
The 1.0 status of 2026-12-23 is under the [release checklist](#release-checklist-per-model): an
earlier pass reads `open: rerun on the release candidate` where its code changed since. The Wi-Fi
rows (joins and kinds of network, the setup network, router power cuts, Wi-Fi taken over from
stock and the BCO's Wi-Fi rows) are not rerun for 1.0, by decision of 2026-12-03, and stay open.

### Evidence reconciliation, 2026-11-13

Reviewed the hardware reports available on 2026-11-13. The evidence below is limited to those
reports and the current implementation; an absent report means none was located.

| Finding | Treatment and remaining work |
| --- | --- |
| WLA Wi-Fi takeover, 2026-11-11 | Historical pass for the Wi-Fi takeover on WLA. The [install records](install-records.md#install-records-per-model) also record ST10 and ST20 takeover runs. ST20 uses the separate BCO-profile path of the ST20 install. These summaries lack attached artifact hashes/full captures, so their candidate checks stay open. ST300 remains open. |
| ST20 rollback, 2026-11-12 | Historical pass at `bootlimit=3`: three unconfirmed boots changed slot, retained after reboot. The limit is 4 since 2026-11-20 (ADR 0010), so the rollback rows of the release checklist are open again on every model; the earlier passes at 3 were WLA and ST10 2026-10-30, ST20 2026-11-12. Keep candidate-specific regression testing in section A. |
| WLA AirPlay pause/resume using Music Assistant 2.6.3 | Partial observation: pause/resume/seek were observed; build/date are not identified in the report and no iPhone was used. Keep the sender/model remainder open. |
| Bluetooth runs, ST10 and WLA | Pairing and a 10-minute silent stream were measured. Absolute volume was not negotiated, so that check stays open; WLA pairing reliability, two-phone behaviour and the later clear-stream fix also remain. |
| ST20 Bluetooth test scope | The bench ST20 is Series I and has no Bluetooth. Keep support built for Series III, offline-covered only; its phone tests are unavailable on this board, not passed. ST300 needs a nearby phone. |
| ST300 tracker outcome | Installation and the LPM link are historically reported working and can leave the open install list. Build/hash and individual ping/volume/speaker-list checks are absent from that summary, so they remain open. |
| Bluetooth source selection | The rule since 2026-12-01, a decision replacing "a phone never takes the speaker": a phone that starts streaming wakes the speaker into Bluetooth, and one that pairs in the window selects it, but only from standby or when nothing plays, with the wake volume floor and never above the stored volume; a playing source is never taken, and a connect alone claims nothing. |
| [Go media supervision / ADR 0121](../decisions/0121-one-supervisor-per-process.md) | Replaces the deleted shell loop. The current check covers bounded backoff, deliberate restarts and parent/child lifetime under soundtapd. |
| Standby CPU, 2026-11-14 | Partial observation: ST10 and a grouped WLA were measured; no ST20 measurement and no every-key/hold/wake-latency run. The old keypad check is part of the keypad row; do not close it from CPU figures. |
| Dependency batches | One current-candidate boot/play smoke run per model can exercise both; keep their individual dependency/build checks in CI. |
| Stock/Stockholm batches | The merge and green CI are not a hardware run. The first batch overlaps individual feature rows; retain its batch-specific retry/standby-clock remainder. The second keeps its panel-language, failure-notice and UPnP-data remainder. |
| an SPL copy on a bad block (ADR 0009), any model, only on a board whose `/sys/class/mtd/mtdN/bad_blocks` for an SPL partition (mtd0-mtd3) already reads 1, never a block marked for the test: an install logs `SPL copy sits on a bad block` with that copy, writes the other copies in the usual order, reads them back and boots; a second install changes nothing | open |

An open row can be fulfilled in the same approved session as another row, provided its
specific assertions and model are recorded. Counts below cover `open` rows only; unavailable,
prohibited and historical results are not silently counted as pending executable tests.

### ST10 (61 open)

| Prove on the speaker | Status |
|---|---|
| First install from a pristine stock layout with stock's updater held (ADR 0008): the kept log (`/mnt/nv/soundtap-installer.log`) says `Bose's updater held:` with `SoftwareUpdate` stopped, before the first `NAND.U-Boot-Env` line; the ST10 comes up on SoundTap with SoundTap's SPL in mtd0, its U-Boot in mtd4 and the redundant environment (a NAND backup or SoundTap's own check) | open |
| one SPL and U-Boot for every model on the ST10 (ADR 0009), after the WLA row passed: first, read-only, `EFUSE_SMA` (`0x44e107fc`) bits 17:16 read 2 (ZCE); then the one SPL and U-Boot installed, and after a cold power-on and a warm reboot `rt_v` is `rhino`, the Wi-Fi lamp lights from U-Boot and U-Boot counts 1 | open: rerun on the release candidate, its code changed since. Earlier: pass 2026-12-03, software reboots only; cold power-on waived by decision: the one SPL and U-Boot installed from a 0.1.0-alpha.13 build over the update path, then 10 warm reboots at U-Boot count 1, the MPU at 600 MHz, and `memtester` for 10 minutes with no error; repeated with the final U-Boot build (same SPL) |
| DDR data ratios by chip package on the ST10 (ADR 0009), after its one-SPL row passed: on a SoundTap development build whose SPL reads the package from `EFUSE_SMA` (`0x44e107fc`), the DDR PHY data macro 0 ratios read back through `/dev/mem` are `0x38` read DQS (`0x44e120c8`), `0xbd` write DQS (`0x44e120dc`), `0xfa` FIFO write enable (`0x44e12108`) and `0xf5` write data (`0x44e12120`), as the stock SPL gives the ZCE package; then 20 cold power-ons, each at U-Boot count 1, and `memtester 64M` for 10 minutes with no error, no kernel fault and no ramoops record | open |
| Spotify appears for a speaker with no Spotify login (fresh install, no pairing): within a minute of boot it is listed in the Spotify app on a phone on the same network, `avahi-browse -rt _spotify-connect._tcp` from another host resolves its SRV target to an address, and after a forced avahi host rename (a second host announcing the speaker's host name) it is listed again | open |
| WiLink driver as modules (ADR 0047): the init log has `soundtap-root: WiLink board configuration <region> (country <XX>)`, `loaded wl18xx` and `loaded wlcore_sdio` before `module loading closed`; `dmesg` shows `wl18xx-conf.bin` read once at the driver's probe, after the root filesystem is mounted, with no `falling back to default config`; `cat /sys/module/firmware_class/parameters/path` says `/run/soundtap-root/firmware`; `wlan0` exists before soundtapd starts and keeps the MAC it had (from the fuses); a join, the setup AP and a channel 12/13 network work as before; after a join to an access point that sends country NL, `iw reg get` says NL and the log has `regulatory domain after the join` | open: on the SoundTouch 10, a development build of main (reporting 0.1.0-alpha.9, STU SHA-256 `763545afa2012647300575ca4745b0607feaaade415065bf5c7adace41b96109`), 2026-11-30: the init log has the board configuration line, `loaded wl18xx` and `loaded wlcore_sdio` before `module loading closed`; the firmware path is `/run/soundtap-root/firmware`, no `falling back to default config` in `dmesg`, and after the join the log has `regulatory domain after the join` with country NL. Still to do: the `wl18xx-conf.bin` read, the MAC, the setup AP and a channel 12/13 network |
| No WPA3 on the WL1835 (ADR 0136), on a bench hostapd joined through the setup page with the same password: (a) transition, `wpa_key_mgmt=WPA-PSK SAE`, `ieee80211w=1`: the speaker joins over WPA2-PSK (`su -s /bin/sh soundtapd -c 'wpa_cli -p /var/run/wpa_supplicant -i wlan0 status'`: `key_mgmt=WPA2-PSK`) and DHCP gives an address; (b) WPA3 only, `wpa_key_mgmt=SAE`, `ieee80211w=2`: the join fails and the setup page and the settings say the network only accepts WPA3 and to set the router to WPA2 or WPA2/WPA3, not a wrong password and not that PMF is required | open |
| WEP on the WL1835 (ADR 0136): on a bench hostapd with `wep_key0="abcde"`, `auth_algs=3`, the speaker joins through the setup page with the WEP choice (`su -s /bin/sh soundtapd -c 'wpa_cli -p /var/run/wpa_supplicant -i wlan0 status'` says `key_mgmt=NONE`, `group_cipher=WEP-40`), DHCP gives an address, mDNS finds it; the same with a 104-bit hex key and `auth_algs=2` (shared key) | open |
| WEP profile never joins an open twin (ADR 0136), one save: with only a bench hostapd `ssid=wl-twin`, `channel=6` and neither `wep_key` nor `wpa=` in range and the home network saved, `wl-twin` saved as WEP with `POST /api/wifi`: hostapd logs no association from the speaker, the bench gives it no lease, `wpa_supplicant` skips the BSS (its debug log, where one runs: `skip - privacy mismatch`), and the speaker joins the home network without opening the setup network | open |
| soundtapd runs as `soundtapd` (ADR 0066): `ps` shows soundtapd as that user and `soundtap-root serve` as root, `/proc/$(pidof soundtapd)/status` has `CapEff`, `CapPrm` and `CapBnd` `00000000000034e0` and `CapAmb` 0, the media daemons run as their users with `CapEff` 0 (nqptp: `CAP_NET_BIND_SERVICE` only), and the log has `soundtap-root up` and every `soundtap-root` request it answered; on the first boot after the update from a build that ran it as root, `/mnt/nv/soundtap` and `wifi.conf*` turn soundtapd's and presets, settings, Wi-Fi and Spotify survive; then, as soundtapd: a signed STU install (the log shows each `flash_erase`, `nandwrite`, `ubiformat` and `fw_setenv` via soundtap-root and the readback passes), the boot confirm after the reboot (boot count cleared), `POST /api/reboot`, a Wi-Fi change and the setup AP, a factory reset (Spotify and pairings gone, the speaker comes back in setup), the keypad, the IR remote, both lamps and the hardware watchdog (no reset in an hour); audio at the agreed volume | open: passed 2026-11-22 (dev STU sha256 b1394fa8): user, capabilities and the media daemons' users as listed; state migrated (presets, settings, Wi-Fi, Spotify kept); an unsigned dev install through soundtap-root with readback, the boot confirm (count cleared) and `POST /api/reboot`; keypad, IR, lamps and the watchdog up as soundtapd (not pressed); audio at volume 2. Still to do: a signed install, a Wi-Fi change, the setup AP, a factory reset, presses and an hour without reset. Also on the SoundTouch 10, a development build of main (reporting 0.1.0-alpha.9, STU SHA-256 `763545afa2012647300575ca4745b0607feaaade415065bf5c7adace41b96109`), 2026-11-30: users and capabilities as listed, `soundtap-root up` logged; an unsigned development install logged `flash_erase`, `nandwrite`, `ubiformat` and `fw_setenv` via soundtap-root, the boot was confirmed and `POST /api/reboot` worked |
| soundtapd keeps no inheritable capability (ADR 0066): `/proc/$(pidof soundtapd)/status` has `CapInh` and `CapAmb` 0 with `CapEff`, `CapPrm` and `CapBnd` still `00000000000034e0`; a Wi-Fi join, DHCP, the setup AP and every media daemon still start (nqptp with `CAP_NET_BIND_SERVICE` as before); a boot with no multiroom group logs no `multiroom status failed`; Bluetooth as its own user: `ps` shows bluetoothd as root and bluealsa and bluealsa-aplay as `bluealsa`, the log has no `no user bluealsa` and no D-Bus refusal for `org.bluealsa`, a phone pairs, plays at the agreed volume and its volume keys move `/api/volume` with the card's mixer untouched, and after a factory reset `/mnt/nv/bluealsa` is `bluealsa`'s | open: on the SoundTouch 10, a development build of main (reporting 0.1.0-alpha.9, STU SHA-256 `763545afa2012647300575ca4745b0607feaaade415065bf5c7adace41b96109`), 2026-11-30: soundtapd has `CapInh` and `CapAmb` 0 with the listed `CapEff`, `CapPrm` and `CapBnd`. Fail: bluealsa does not run, it logs `Couldn't acquire D-Bus name` for `org.bluealsa` and the image has no `bluealsa-user.conf`. Phone, keys and reset not run |
| signing and the press (ADR 0048): on a production image, an own build's `.stu` picked without `.sig` on the Updates page is reported not signed; *Install firmware* waits for the hold and installs into the inactive slot after it, without the hold it is refused (403) and NAND is untouched; a release's `.stu` with its `.sig`, an older release with `downgrade` and an alpha with its `.sig` each wait for the hold too (the press prompt shows; without the hold, 403 and NAND untouched); Bose's file under the plain confirmation is refused before a write; a `.sig` that does not match is refused (403) without a write; *Update* on a new SoundTap card is one tap with no second step and no hold: the speaker installs while the Updating page shows its percentage (download and write, up to 99), restarts into the new slot by itself, the Updating page follows it away and back, and the new slot is confirmed (`fw_printenv`); a Core update whose download is cut off leaves the speaker running on its slot without a restart; an install over a speaker whose environment held `soundtap_owner_key` leaves it out of both copies after the boot confirmation (`fw_printenv`, `nanddump` of `mtd5` and of `mtd4`+0x1c0000) | open |
| USB stick at power-on (ADR 0130, no `.sig`): a SoundTap `Update.stu` installs and boots the other slot; Bose's `Update.stu` for this model goes back to Bose, bootloaders included, and Bose's software starts; a file for another model, or one with a broken CRC, writes nothing and the old slot boots (`soundtap.recovery=-8` or `-74`); record the time from power-on to the new slot (ADR 0009) | open: Bose's file passes and carries: 0.1.0-alpha.35 sha256:cf51b1ed 2026-12-18 on the current U-Boot (all LEDs on, Wi-Fi blinking slowly during the write; U-Boot's stick path has not changed since 0.1.0-alpha.34 but for build-script quoting). Reported working again 2026-12-21 (Volume down + preset 4; build not recorded, so that run does not carry). Still to do on the current U-Boot: the SoundTap file, a file for another model or with a broken CRC, and the time from power-on. Earlier: SoundTap file installed 2026-11-28 (alpha.7); Bose's file refused on alpha.7, alpha.12 and alpha.13 (`-8`, `-27`), then the way back to Bose passed 2026-12-04 on a development build of alpha.13 with the environment allow-list fix |
| Back to Bose through `/api/firmware` in the USB stick's order (ADR 0009, *The way back to Bose through `/api/firmware`*): Bose's file for this model with the stock confirmation and the press; soundtapd's log shows the kernel read back, then the `fw_setenv` that selects the new slot, then the 8 KiB copy (`nandwrite` to `mtd5`, `flash_erase` of `mtd4`+0x1c0000), then Bose's boot chain, then Bose's recipes; before the restart `nanddump` of `mtd5` reads Bose's 8 KiB copy with Bose's recipes and the new slot, `mtd4`+0x1c0000 reads erased, a second upload is refused (409) and the boot confirm writes nothing; after the restart Bose's software starts from the new slot with name, presets and Wi-Fi kept. Then, back on SoundTap, once more with the power pulled right after that `fw_setenv` (before the `mtd5` write): Bose's software starts under SoundTap's boot chain, and the USB stick with Bose's file finishes the way back | open |
| radio plays through a Wi-Fi stall (read-ahead) | open: rerun on the release candidate, its code changed since. Earlier: pass 0.1.0-alpha.41 sha256:08d4da0d 2026-12-22, paired client: TuneIn preset 1 through the Pi test access point, muted at volume 0; a 5 s cut of its upstream was bridged in `PLAY_STATE` (`radio read-ahead: data again` after a 7.3 s gap, `bufferUnderruns` 0). |
| Spotify artist context playback against a live session | open |
| install writes the full chain; a second install leaves mtd0-mtd4 identical | open: rerun on the release candidate, the install and boot-selection code changed since. Earlier: historical pass, second install identical: 2026-11-15 |
| custom radio URL plays (Custom Station page) | open |
| Bluetooth hint disappears after the pairing window | open |
| join a hidden network; visible networks still join | open |
| phone volume slider follows speaker volume (AVRCP) | open: rerun on the release candidate, the pass names no build. Earlier: pass 2026-12-21, reported with an iPhone: a volume change in the web app moved the phone's slider and the phone's moved the speaker's (build not recorded) |
| reconnect of trusted phones when Bluetooth is selected | open |
| pairings read and cleared over D-Bus | open |
| stock radio presets kept on the first boot after an install (hot-swap only on ST300) | open |
| AirPlay pause from an AirPlay 2 sender (iPhone or Music Assistant) shows in now playing | open |
| Bluetooth connectable-only outside the pairing window (measured on WLA with the Pi, no phone) | open: rerun on the release candidate, its code changed since. Earlier: pass on the SoundTouch 10, a development build of main (reporting 0.1.0-alpha.9, STU SHA-256 `763545afa2012647300575ca4745b0607feaaade415065bf5c7adace41b96109`), 2026-11-30: outside the window (`Discoverable: no`, `Pairable: no`) three inquiries from the Pi found another device but not the speaker, and three name requests by its address answered; nothing was paired |
| speaker scripts under `/opt/soundtap/` log their errors to `/tmp/soundtap.log`: `bt.sh` and `bt-ctl.sh` (`[bt]` lines); on production, `lan-allow.sh` (`[firewall]` lines); on alpha, `ssh.sh` (`[soundtap] ssh failed`). `lan-allow.sh` is silent without a firewall ruleset | open: on the SoundTouch 10, a development build of main (reporting 0.1.0-alpha.9, STU SHA-256 `763545afa2012647300575ca4745b0607feaaade415065bf5c7adace41b96109`), 2026-11-30: `bt-ctl.sh reconnect` with a made-up trusted address logged its `[bt]` lines and the error from `bluetoothctl`; a second `ssh.sh` with port 22 taken logged `[soundtap] ssh failed`. Still to do: an error from `bt.sh`, and `lan-allow.sh` on production |
| Bluetooth selection gates track and volume; a phone that starts streaming wakes the speaker into Bluetooth, or takes it when nothing plays, and never takes a source that plays; a phone that pairs in the window selects Bluetooth and waits paused; a connect alone claims nothing; leaving pauses/disconnects | open |
| Wi-Fi returns within a minute after a router power cut | open |
| A joined speaker whose only saved network goes away (router switched off, the speaker left running): within about 2 minutes the log has `wifi link lost; starting over`, the setup AP opens, and the speaker joins again when the router is back | open |
| Wi-Fi returns within 30 minutes after a router power cut with a phone left on the setup network | open |
| Wi-Fi through soundtapd's manager (ADR 0063, section E): clean provision, wrong password back to the last network, setup AP channel and country, network kept across `kill $(pidof soundtapd)` with the station and with the setup AP, clock synced after the join, region's wl18xx board configuration in `dmesg` | open |
| play a media-server folder as a queue (real UPnP server) | open: rerun on the release candidate, the player's start and read-ahead code changed since. Earlier: pass on the SoundTouch 10, a development build of main (reporting 0.1.0-alpha.9, STU SHA-256 `763545afa2012647300575ca4745b0607feaaade415065bf5c7adace41b96109`), 2026-11-30: MiniDLNA folder of five 45 s WAV files played in order at volume 3. `bufferUnderruns` rose from 0 to 1, at a track change where connecting to the next file took 2.5 s; `alsaUnderruns` stayed 0 |
| radio station song name in now playing | open: rerun on the release candidate, the player's start and read-ahead code changed since. Earlier: pass 2026-11-30, SoundTouch 10, 0.1.0-alpha.9 (artifact SHA-256 not recorded): NPO Radio 1 returned track and artist in now playing at volume 3 |
| batch-only fast-retry ordering and walking standby clock; source/queue/metadata checks remain in their own rows | open |
| third batch: panel language, failure notices, UPnP track data (no sound) | open |
| AirPlay time bar using an AirPlay 2 sender (iPhone or Music Assistant) | open |
| Spotify Liked Songs button reads `GET /api/spotify/me/tracks` | open: 2026-11-30, SoundTouch 10, 0.1.0-alpha.9: endpoint returned 50 items of 379; button interaction still to check |
| Go media supervisor: bounded backoff after crashes, immediate deliberate restart, no orphan children after soundtapd restart (ADR 0121) | open: on the SoundTouch 10, a development build of main (reporting 0.1.0-alpha.9, STU SHA-256 `763545afa2012647300575ca4745b0607feaaade415065bf5c7adace41b96109`), 2026-11-30: librespot, snapserver, shairport-sync and nqptp each came back 3 s after a kill; repeated librespot kills backed off 3, 6, 12, 24, 48 and 60 s; after killing soundtapd none of its media children stayed, it was back within a few seconds with new children, and wpa_supplicant and udhcpc kept running. Still to do: the immediate deliberate restart and the release candidate |
| a second paired phone that connects takes over and the first is disconnected, without standby (two phones) | open |
| stock's Wi-Fi carried over by decrypting its profile | open |
| `GET /api/debug?download=1` ZIP includes available install, start, agent, previous-boot and BCO logs | open: rerun on the release candidate, the support bundle's redaction changed since. Earlier: pass on the SoundTouch 10, a development build of main (reporting 0.1.0-alpha.9, STU SHA-256 `763545afa2012647300575ca4745b0607feaaade415065bf5c7adace41b96109`), 2026-11-30: the paired client downloaded the ZIP with the agent, previous-boot and boot logs; the speaker had no install, start or BCO log |
| address after a network switch: `GET /api/info` every 0.5 s while the speaker moves from a bench AP to the home network; `ip` shows the old network's address for at most 1 s after the new lease (log `msg=ip comp=net addr=…`) | open |
| multiroom leader address and id file; reboot of a follower (section D.3) | open |
| current candidate with kernel/ffmpeg and dependency fixes from the dependency updates boots and plays | open: rerun on the release candidate, the install and boot-selection code changed since. Earlier: pass on the SoundTouch 10, a development build of main (reporting 0.1.0-alpha.9, STU SHA-256 `763545afa2012647300575ca4745b0607feaaade415065bf5c7adace41b96109`), 2026-11-30: booted into the new slot at U-Boot count 1, confirmed, and played a UPnP queue of WAV files |
| front-panel reset/setup chords held during an install (BCO flash applies only to ST20) | open |
| cancelled or replaced sleep timer does not reach standby | open: rerun on the release candidate, its code changed since. Earlier: pass 2026-11-30, SoundTouch 10, 0.1.0-alpha.9 (artifact SHA-256 not recorded): a cancelled 1-minute timer left radio playing 90 s later; a 1-minute timer replaced by a 2-minute one was still playing after the first deadline and reached standby at the second |
| leave a multiroom group through the web server; regroup | open |
| follow refuses the speaker's own names: `POST /api/multiroom/follow` with its own `.local` name, `soundtap.local` and its bare name each answers 400 `invalid host`, and another speaker's name still joins | open: rerun on the release candidate, the follow refusal changes in a fix that lands after that build. Earlier: pass 2026-12-01, SoundTouch 10, a development build of main (reporting 0.1.0-alpha.9, STU SHA-256 `763545afa2012647300575ca4745b0607feaaade415065bf5c7adace41b96109`), paired client, volume 3 or lower: its own names (the mDNS name, its address, `localhost`, its id, `127.0.0.1`) each answered 400 and it stayed in standby; a partner speaker's address answered 200. Before: on the SoundTouch 10, a development build of main (reporting 0.1.0-alpha.9, STU SHA-256 `763545afa2012647300575ca4745b0607feaaade415065bf5c7adace41b96109`), 2026-11-30: its mDNS `.local` name, that bare name and `soundtap.local` each answered 400 `invalid host`. The system hostname from the speaker's name, bare and with `.local`, answered 200 and selected MULTIROOM (neither name resolved on this network). Another speaker's name not tried |
| a leader refuses to follow from the moment a follower joins: `POST /api/multiroom/follow` on the follower with the leader's host, then within 1 s the same on the leader with a third speaker's host answers 409 `this speaker leads a group; ungroup it first`; with the leader in standby as well | open |
| clearing pairings ends a phone's stream | open |
| standby CPU and keypad/display wake latency; every key and 1750 ms preset hold; partial CPU measurements above | open |
| multiroom follower starts in a local source's order | open |
| snapserver restarted (`kill $(pidof snapserver)`) 10 times while a leader leads a follower: the log shows no `snapclient` exit with `signal: segmentation fault` or `signal: aborted`, and the follower plays again after each restart | open |
| probe upload `POST /api/firmware` (without `?install=1`, no button press) does not hold the install lock | open: rerun on the release candidate, its code changed since. Earlier: pass on the SoundTouch 10, a development build of main (reporting 0.1.0-alpha.9, STU SHA-256 `763545afa2012647300575ca4745b0607feaaade415065bf5c7adace41b96109`), 2026-11-30: with a slow probe held open, `POST /api/firmware?install=1` with an invalid body from the paired client answered 415 `package_rejected`, not busy |
| notify clips read one at a time (audible on the WLA only) | open: not run 2026-11-30, SoundTouch 10, 0.1.0-alpha.9: notification playback can raise volume to 10, above the session limit of 3 |
| station logos in the UI (images only) | open: 2026-11-30, SoundTouch 10, 0.1.0-alpha.9: preset 1–5 logo URLs returned HTTP 200 images, preset 6 had no logo; rendered UI and recent entries still to check |
| proxy forwards only to an address that answers as that speaker (multiroom) | open |
| a new slot confirms with the router switched off: the boot confirm checks no network (ADR 0010) | open |
| ROM-USB restore of the release's boot chain (`recovery/scripts/rom-usb-restore.py`, [recovery tools](install-records.md#repairing-the-boot-chain-over-rom-usb)) | open: rerun on the Wireless Link with the release's recovery bundle, the ROM-USB loader and the recovery tool changed since; that run counts for the ST10 by decision of 2026-12-02. Earlier: pass 2026-12-04 on the Wireless Link, counted for this model (no run of its own) |
| Audio goes through the bus only (the Mixer is the one audio path, no legacy direct path): TuneIn plus AirPlay or Bluetooth play in turn at volume 3 and the sound is clean, `/api/debug` shows the bus fifo ok and asound on the bus config, the speaker goes back to standby afterwards | open |
| Init boots the mainline kernel only (no stock-kernel branch): the speaker boots to the confirm, the init log (`/tmp/soundtap.log`) has no missing-variable stop under `set -u`, and the audio path and Wi-Fi come up, volume at most 3, standby afterwards | open |

### ST20 (71 open)

| Prove on the speaker | Status |
|---|---|
| First install from a pristine stock layout with stock's updater held (ADR 0008): the kept log (`/mnt/nv/soundtap-installer.log`) says `Bose's updater held:` with `SoftwareUpdate` stopped, before the first `NAND.U-Boot-Env` line; the ST20 comes up on SoundTap with SoundTap's SPL in mtd0, its U-Boot in mtd4 and the redundant environment (a NAND backup or SoundTap's own check) | open |
| one SPL for every model on the ST20 (ADR 0009), only with explicit permission and after the WLA row passed: first, read-only, `EFUSE_SMA` (`0x44e107fc`) bits 17:16 read anything but 2 (not ZCE); then the one SPL and U-Boot installed, and after a cold power-on and after a warm reboot the BCO's LAN comes up (`bcolink0`), the boot frame lights and U-Boot counts 1; `rt_v` is `spotty` | open: rerun on the release candidate, its code changed since. Earlier: pass 2026-12-03, with permission: the one SPL and U-Boot installed from a 0.1.0-alpha.13 build, then 10 warm reboots at U-Boot count 1, the MPU at 600 MHz, the BCO's LAN up each time and Wi-Fi back on the saved network, and `memtester` for 10 minutes with no error. Run with the U-Boot build before the final rename, so the release candidate repeats the boot |
| wake floor shows no volume screen on the panel: from standby at volume 3, power on; the volume reads 10 and the display shows no volume screen; then Volume Up while on still shows the volume screen | open: rerun on the release candidate, its code changed since. Earlier: pass 2026-12-17, 0.1.0-alpha.34, seen on the panel |
| Spotify appears for a speaker with no Spotify login (fresh install, no pairing): within a minute of boot it is listed in the Spotify app on a phone on the same network, `avahi-browse -rt _spotify-connect._tcp` from another host resolves its SRV target to an address, and after a forced avahi host rename (a second host announcing the speaker's host name) it is listed again | open |
| soundtapd runs as `soundtapd` (ADR 0066): `ps` shows soundtapd as that user and `soundtap-root serve` as root, `/proc/$(pidof soundtapd)/status` has `CapEff`, `CapPrm` and `CapBnd` `00000000000034e0` and `CapAmb` 0, the media daemons run as their users with `CapEff` 0 (nqptp: `CAP_NET_BIND_SERVICE` only), and the log has `soundtap-root up` and every `soundtap-root` request it answered; on the first boot after the update from a build that ran it as root, `/mnt/nv/soundtap` and `wifi.conf*` turn soundtapd's and presets, settings, Wi-Fi and Spotify survive; then, as soundtapd: a signed STU install (the log shows each `flash_erase`, `nandwrite`, `ubiformat` and `fw_setenv` via soundtap-root and the readback passes), the boot confirm after the reboot (boot count cleared), `POST /api/reboot`, a Wi-Fi change and the setup AP, a factory reset (Spotify and pairings gone, the speaker comes back in setup), the keypad, the IR remote, the panel (OLED over spidev), the amplifier fault line and the hardware watchdog; the BCO install (power switched through soundtap-root, `bco-image` ` ok`), its LAN watch; audio at the agreed volume | open: passed 2026-11-22 (dev STU sha256 b1394fa8): user, capabilities and the media daemons' users as listed; state migrated (presets, settings, Wi-Fi, Spotify kept); an unsigned dev install through soundtap-root with readback, the boot confirm (count cleared) and `POST /api/reboot`; the OLED, keypad, IR and amplifier lines exported through soundtap-root, the BCO link up, volume in the codec DSP; audio at volume 2. Still to do: a signed install, a BCO image install through soundtap-root, a Wi-Fi change, the setup AP, a factory reset, presses and an hour without reset |
| soundtapd keeps no inheritable capability (ADR 0066): `/proc/$(pidof soundtapd)/status` has `CapInh` and `CapAmb` 0 with `CapEff`, `CapPrm` and `CapBnd` still `00000000000034e0`; a Wi-Fi join, DHCP, the setup AP and every media daemon still start (nqptp with `CAP_NET_BIND_SERVICE` as before); a boot with no multiroom group logs no `multiroom status failed` | open: on the SoundTouch 20, 0.1.0-alpha.9 Core development build (alpha profile; STU SHA-256 `763545afa2012647300575ca4745b0607feaaade415065bf5c7adace41b96109`), 2026-11-30: `CapInh` and `CapAmb` 0 on soundtapd with the other sets `00000000000034e0`, the media daemons without capabilities (nqptp: `CAP_NET_BIND_SERVICE` only), Wi-Fi joined with a lease at boot and no `multiroom status failed`. Still to do: the setup access point |
| signing and the press (ADR 0048): on a production image, an own build's `.stu` picked without `.sig` on the Updates page is reported not signed; *Install firmware* waits for the hold and installs into the inactive slot after it, without the hold it is refused (403) and NAND is untouched; a release's `.stu` with its `.sig`, an older release with `downgrade` and an alpha with its `.sig` each wait for the hold too (the press prompt shows; without the hold, 403 and NAND untouched); Bose's file under the plain confirmation is refused before a write; a `.sig` that does not match is refused (403) without a write; *Update* on a new SoundTap card is one tap with no second step and no hold: the speaker installs while the Updating page shows its percentage (download and write, up to 99), restarts into the new slot by itself, the Updating page follows it away and back, and the new slot is confirmed (`fw_printenv`); a Core update whose download is cut off leaves the speaker running on its slot without a restart; an install over a speaker whose environment held `soundtap_owner_key` leaves it out of both copies after the boot confirmation (`fw_printenv`, `nanddump` of `mtd5` and of `mtd4`+0x1c0000) | open |
| USB stick at power-on (ADR 0130, no `.sig`): a SoundTap `Update.stu` installs and boots the other slot; Bose's `Update.stu` for this model goes back to Bose, bootloaders included, and Bose's software starts; a file for another model, or one with a broken CRC, writes nothing and the old slot boots (`soundtap.recovery=-8` or `-74`); record the time from power-on to the new slot (ADR 0009) | open: rerun on the release candidate, the pass names no package SHA-256; its U-Boot differs from the candidate's only in comments, one message text and RAM-only builds. Earlier: pass 2026-12-14, a development build with 0.1.0-alpha.32's U-Boot (the SoundTap file and Bose's file); Bose's file reported working again 2026-12-21 (Volume down + preset 4; build not recorded). Never run: a file for another model or with a broken CRC, and the time from power-on |
| Back to Bose through `/api/firmware` in the USB stick's order (ADR 0009, *The way back to Bose through `/api/firmware`*): Bose's file for this model with the stock confirmation and the press; soundtapd's log shows the kernel read back, then the `fw_setenv` that selects the new slot, then the 8 KiB copy (`nandwrite` to `mtd5`, `flash_erase` of `mtd4`+0x1c0000), then Bose's boot chain, then Bose's recipes; before the restart `nanddump` of `mtd5` reads Bose's 8 KiB copy with Bose's recipes and the new slot, `mtd4`+0x1c0000 reads erased, a second upload is refused (409) and the boot confirm writes nothing; after the restart Bose's software starts from the new slot with name, presets and Wi-Fi kept. Then, back on SoundTap, once more with the power pulled right after that `fw_setenv` (before the `mtd5` write): Bose's software starts under SoundTap's boot chain, and the USB stick with Bose's file finishes the way back | open |
| Historical stock-BCO Wi-Fi join path | not applicable: stock BCO networking is unsupported (ADR 0031) |
| Series III (spotty3, mojo3): SoundTap's U-Boot takes the board for it without a stored environment. Stock's U-Boot (identical in every package) reads the product name at 0x170 of `NAND.Manufacturing-Data` on the SM2, and the Series III say `spotty` or `mojo` there; `rt_boards` maps them to spotty3 and mojo3 with `spotty3_sm2.dtb` and `uImage-rhino` ([ADR 0133](../decisions/0133-more-soundtouch-models-from-stock.md)). Read only, on a Series III under stock: confirm the name at 0x170 and that the default bootcmd boots the Series III tree | unavailable: no Series III board; offline-covered by the U-Boot probe tests |
| radio plays through a Wi-Fi stall (read-ahead) | open: rerun on the release candidate, its code changed since. Earlier: pass 0.1.0-alpha.41 sha256:08d4da0d 2026-12-22, paired client: TuneIn preset 1 through the Pi test access point, muted at volume 0; a 5 s cut of its upstream was bridged in `PLAY_STATE` (`radio read-ahead: data again` after a 7.8 s gap, `bufferUnderruns` 0). |
| Spotify artist context playback against a live session | open |
| install writes the full chain; a second install leaves mtd0-mtd4 identical | open: partial, on 0.1.0-alpha.44 sha256:fb5ea3ef 2026-12-23: the update and 10 installs each reported `bootloaders` null (the speaker already held the package's chain) and the SPL, U-Boot and spare U-Boot hashes in `GET /api/health` stayed the same throughout. Nothing was written to the boot chain, so the first half is untested. Still to do: an install that writes the chain (`bootloaders` not null), then mtd0-mtd4 read before and after a second install (needs a shell) |
| custom radio URL plays (Custom Station page) | pass 2026-12-23, 0.1.0-alpha.44 sha256:fb5ea3ef: an endless silent MP3 served on the home network, muted at volume 0, reached `PLAY_STATE` and stayed so for 60 s; the log says `radio read-ahead: playing` (a stream of the owner's own at a private address is now read ahead, ADR 0041), no `radio read-ahead off` |
| Bluetooth hint disappears after the pairing window | unavailable: Series I; Series III has offline coverage only (scope above) |
| join a hidden network; visible networks still join | open: no verdict 2026-11-28 ([Wi-Fi security runs](install-records.md#wi-fi-security-runs)): the test access point failed to start once, then the speaker got no lease, and which side failed is unclear |
| BCO network choice (ADR 0031, [choosing the network](st20/bco-network-card.md#choosing-the-network)): with two access points of one SSID in range, `iw dev wlan0 link` names the stronger one's BSSID (compare the levels in `iw dev wlan0 scan`), also when the weaker one was heard more often; the access point's station list shows the speaker with short slot time and short preamble, and the BSS stays on the short slot | open |
| BCO link events (ADR 0135, BCO app and driver of one build): the kernel log says nothing of refused link events; the router's own "disconnect this client" makes `iw event` show the disconnect with the router's reason within a second and the kernel log `BCO link lost: event 1` (or 2); switching the access point off shows `event 3` about 8 s later instead of at the next 5 s poll; `wpa_supplicant` joins again once the access point is back | open |
| BCO roaming (ADR 0135): two access points of one SSID on different channels; with the ST20's level below -70 dBm on the one it joined (`iw dev wlan0 link`), it scans one channel at a time, and a ping from the LAN every 100 ms loses no run of replies longer than a second while it does (so the keys survive the core's return to its channel); with the other access point 8 dB or more stronger, the kernel log says `BCO roamed to` its BSSID, `iw event` shows the roam, and DHCP and the stream on `wlan0` go on; with the level above -65 dBm it never leaves its channel | open |
| BCO idle check (ADR 0031): left idle past the access point's inactivity time (hostapd `ap_max_inactivity`, 300 s), the ST20 stays associated: no reason-4 disassociation in the AP's log, no disconnect in `iw event`; a capture shows ACKs to the AP's null-data | open |
| BCO join details (ADR 0031): a TKIP-group network logs `group cipher TKIP` on the join line, a CCMP one `CCMP`; an AP that stops its BSS (a broadcast deauthentication) makes `iw event` show the disconnect at once; a join that runs past 90 s logs `BCO join timed out` and wpa_supplicant tries once more, no loop; in an environment of 40 or more 2.4 GHz networks the home network is still found | open |
| BCO cipher engine modes for WEP and TKIP ([stock's modes](st20/bco-network-card.md#wep-and-tkip-stocks-engine-modes-and-where-soundtap-runs-them), ADR 0136), a bench build only, never shipped: the core runs each of the WEP and TKIP modes on known frames (the IEEE 802.11 WEP and TKIP test vectors) and on frames from a WEP and a TKIP access point, and the output matches the app's software path byte for byte; record per mode bit-exact or not | open |
| BCO open network (ADR 0136): hostapd on a bench access point with `ssid=st20-open`, `channel=6`, `hw_mode=g` and no `wpa=`; the speaker joined through the setup page with no password; `iw dev wlan0 link` shows the BSSID, DHCP gives an address, the UI answers on :80 and mDNS finds the speaker; a capture shows the association request without an RSN IE and data without the Protected bit; a WPA2 network of the same SSID is not joined with the open profile | open |
| BCO WPA/WPA2 mixed network (ADR 0136): hostapd with `wpa=3`, `wpa_key_mgmt=WPA-PSK`, `wpa_pairwise=TKIP`, `rsn_pairwise=CCMP`, `wpa_passphrase=…`; the kernel log says `group cipher TKIP` on the join; from a laptop on the network `avahi-browse -a` finds the speaker, `arping` the speaker's address answers and the speaker's own DHCP renewal (broadcast) succeeds; after `hostapd_cli rekey_gtk` the broadcasts still arrive; a 10-minute radio stream and a 4 MB upload run without errors | open: joined 2026-11-27/28 on main between 0.1.0-alpha.7 and alpha.8, saved through `POST /api/wifi` rather than the setup page ([Wi-Fi security runs](install-records.md#wi-fi-security-runs)): a DHCP lease, then after 5 minutes ping and the API answered with no disconnect. Still to do: the `group cipher TKIP` line, mDNS, `arping`, the DHCP renewal, the GTK rekey, the stream and the upload |
| BCO TKIP countermeasures (ADR 0136), only with a means to send frames under a wrong Michael key (hostapd built with `CONFIG_TESTING_OPTIONS`, or a second station that knows the key): one failure makes the AP log a Michael MIC failure report from the speaker and the link stays; a second within 60 s makes the speaker deauthenticate (reason 14, kernel log `BCO link lost`) and it rejoins the network no sooner than 60 s later | open |
| BCO WPA and TKIP (ADR 0136), each on a bench hostapd joined through the setup page: (a) `wpa=1`, `wpa_key_mgmt=WPA-PSK`, `wpa_pairwise=TKIP`; (b) `wpa=1`, `wpa_pairwise=CCMP`; (c) `wpa=2`, `rsn_pairwise=TKIP`: `iw dev wlan0 link` shows the BSSID, DHCP gives an address, mDNS finds the speaker, a 10-minute radio stream and a 4 MB upload run; hostapd's log shows the WPA IE (a, b) or the RSN IE with TKIP (c) in the association and the group key handshake; after `hostapd_cli rekey_ptk`/`rekey_gtk` traffic goes on; record the upload time against a WPA2-CCMP run on the same access point (the app's software TKIP) | open: (a) and (c) joined 2026-11-27/28 on main between 0.1.0-alpha.7 and alpha.8, saved through `POST /api/wifi` rather than the setup page ([Wi-Fi security runs](install-records.md#wi-fi-security-runs)): a DHCP lease, then after 5 minutes ping and the API answered with no disconnect. Still to do: (b), mDNS, the stream and the upload, the IEs in hostapd's log, the rekeys and the upload time |
| BCO WEP (ADR 0136), on a bench hostapd joined through the setup page with the WEP choice: (a) `wep_key0="abcde"`, `wep_default_key=0`, `auth_algs=1` (open system); (b) a 104-bit hex key `wep_key1=0102030405060708090a0b0c0d`, `wep_default_key=1`, `auth_algs=2` (shared key): `iw dev wlan0 link` shows the BSSID, DHCP gives an address, mDNS finds the speaker, a radio stream plays at the agreed volume for 10 minutes; hostapd's log shows shared key authentication succeeding in (b); a wrong key fails the join and the speaker falls back to its last network | open: an open-system and a shared-key WEP network joined 2026-11-27/28 on main between 0.1.0-alpha.7 and alpha.8, saved through `POST /api/wifi` rather than the setup page ([Wi-Fi security runs](install-records.md#wi-fi-security-runs); key lengths not recorded): a DHCP lease, then after 5 minutes ping and the API answered with no disconnect. Still to do: mDNS, the stream, shared key authentication in hostapd's log, the wrong key |
| No WPA3 on the ST20 (ADR 0136), after the BCO app and driver changed, on a bench hostapd joined through the setup page with the same password: (a) transition, `wpa_key_mgmt=WPA-PSK SAE`, `ieee80211w=1`: the speaker joins over WPA2-PSK, not SAE, and DHCP gives an address; (b) WPA3 only, `wpa_key_mgmt=SAE`, `ieee80211w=2`: the join fails and the setup page and the settings say the network only accepts WPA3 and to set the router to WPA2 or WPA2/WPA3, not a wrong password and not that PMF is required | open |
| BCO privacy twin (ADR 0136, [choosing the network](st20/bco-network-card.md#choosing-the-network)), one save: with the home network saved and in range, start a bench hostapd with `ssid=st20-twin`, `channel=6`, `wep_key0="abcde"` and `auth_algs=1`. Save `st20-twin` as WEP with `POST /api/wifi` and confirm it gets a DHCP lease from the bench. Stop hostapd and reload the bench radio driver to clear its WEP key. Start hostapd on the same interface (same BSSID) with `ssid=st20-twin` and neither `wep_key` nor `wpa=`. The kernel logs `BCO link lost: event 7` or a disconnect from the BSS stopping. For the next 3 minutes, the bench logs no association from the speaker unless it is immediately followed by deauthentication (reason 3), and its DHCP server gives the speaker no lease. The speaker returns to the home network without opening the setup network (no `SoundTap-` SSID in a scan from a phone). The kernel may log `BCO connect refused` or `BCO join failed: step 2` if a connect reaches the driver or BCO. wpa_supplicant can skip the open BSS before a connect reaches either layer. | open |
| BCO scan while joined (ADR 0031, [control messages](st20/bco-network-card.md#control-messages)), no save: joined to the home network, a bench hostapd on channel 6 (and one on the home network's channel when that is another), first open, then WEP (`wep_key0="abcde"`): each of 10 `POST /api/wifi/scan` calls 11 s apart lists the bench network (`secure: false` open; `secure: true, wep: true` WEP) next to the networks a phone sees; with the bench off, the next scan no longer lists it; a ping from the LAN every 100 ms during a scan loses no run of replies longer than a second, and `iw dev wlan0 link` stays on the home network throughout | open: on the SoundTouch 20, main at b552b0a reporting 0.1.0-alpha.9 (no SHA-256), 2026-11-29: all 10 scans of an open and of a WEP bench network listed it (one scan after the WEP run said `secure: true, wep: true`) and the link stayed on the home network, but the longest ping gap was 4.3 s, over the 1 s bar ([known issue](st20/bco-network-card.md#control-messages)). Still to do: `secure` and `wep` in each answer (open: `secure: false`), the other channel, the list with the bench off |
| BCO scan while joined keeps the link: joined to a network, a ping from the LAN every 100 ms and `dmesg -w`; three `POST /api/wifi/scan` calls 30 s apart: no `BCO link lost: event 3` and no ping gap of 5 s or more in the 20 s after each call (before, each scan was followed by beacon loss and about 6 s without replies) | open: rerun on the release candidate, the BCO link code changed since. Earlier: pass 2026-11-30, SoundTouch 20, 0.1.0-alpha.9 Core release build (STU SHA-256 `1af06ac5397c267db1f83f75c01091dc1cf273188b871df6a1666080e06588bf`): three scans 30 s apart with a 100 ms ping, longest gap in the 20 s after each call 2.7 s, 3.7 s and 2.7 s; the kernel log in the support archive, fetched by a paired client, has no `BCO link lost` and one `BCO joined` line since boot |
| A new network is tried alone first (WLA and ST20), the home network saved and in range: a bench hostapd hidden (`ignore_broadcast_ssid=1`), then with PMF required (`wpa_key_mgmt=WPA-PSK-SHA256`, `ieee80211w=2`); each saved with `POST /api/wifi` gets a lease from the bench within 30 s and holds 300 s (30/30 pings), with no `joined a saved network instead of wifi.conf` in the log; the same with a wrong password goes back to the home network, `wifi-fallback-reason` says `wrong_password` | open |
| BCO forget the network fallen back from (ADR 0063), no save, right after the privacy twin row: `GET /api/wifi/saved` lists `st20-twin` and the home network. `POST /api/wifi/forget` with `st20-twin`'s id answers 200, and the saved list shows only the home network. Forgetting the joined home network answers 409. After the next soundtapd restart, `GET /api/settings` reports the home network in `network.ssid` and the saved list still shows only that network. On a dev build, check only the `SSID_B64` field of `wifi.conf` over SSH to confirm the persisted name. Verify that the debug ZIP omits `wifi.conf`, which holds Wi-Fi credentials. | open |
| Forget reaches the running station, every model with a second network in range: save the bench network, forget the home network (200, log `wifi profile forgotten ssid=… unloaded=1` on a model with a wpa_supplicant; the ST20 runs none, its BCO app takes the forgotten network from the saved files, so its log says `unloaded=0`), stop the bench AP: the speaker does not join the home network and opens its setup AP | open |
| BCO setup access point clients (ADR 0031): with six phones on the setup network a seventh is refused and none of the six drops | open |
| BCO setup access point on air (ADR 0031): the panel counts Preset 2 + Volume Down down (`Setup mode`, the seconds left and a bar, nothing left after letting go early) and says `Setup mode on`, after which the panel goes straight to the setup instructions with no `No connection` in between; the chord again says `Setup mode off`, then `Connecting…` with the saved network's name until the link is up; the log's `setup AP beaconing` comes within 15 s of `chord fired`, and the network shows on a phone within 30 s of it; a phone 5 m away joins and gets an address within 10 s (udhcpd's `received DISCOVER`, `sending OFFER`, `received REQUEST`, `sending ACK` in the log), opens the setup page, and keeps it with its screen off for 2 minutes; `iw dev wlan1 station dump` lists it, and the setup network stays up while it is on | open: 2026-11-27, after 0.1.0-alpha.7's setup-AP fixes (beacon timing, RTS/CTS, QoS data), a phone joined and got an address ([Wi-Fi security runs](install-records.md#wi-fi-security-runs)). Still to do: the panel, the timings, the setup page with the screen off, the station dump, and saving the home network through it |
| BCO regulatory domain (ADR 0135): after soundtapd's `iw reg set`, the kernel log says `BCO regulatory domain` with the speaker's country, its channels and passive channels, and that the TX power limit is not enforced; under `iw reg set 00` an access point on channel 12 or 13 is still found by the passive listen, and a setup access point is never started on a passive channel | open |
| BCO antenna setting (ADR 0135), a read-only check with permission for this read alone, on an alpha image whose BCO app announces `BCOLINK_CAP_NVINFO`: `cat /sys/class/net/bcolink0/bco/nv_keys` as root lists the PersParam keys with their lengths; record which key holds the antenna setting and its value in [the BCO network card](st20/bco-network-card.md#antenna-setting); nothing is written | open |
| phone volume slider follows speaker volume (AVRCP) | unavailable: Series I; Series III has offline coverage only (scope above) |
| reconnect of trusted phones when Bluetooth is selected | unavailable: Series I; Series III has offline coverage only (scope above) |
| pairings read and cleared over D-Bus | unavailable: Series I; Series III has offline coverage only (scope above) |
| stock radio presets kept on the first boot after an install (hot-swap only on ST300) | open |
| AirPlay pause from an AirPlay 2 sender (iPhone or Music Assistant) shows in now playing | open: partial, on the SoundTouch 20, 0.1.0-alpha.9 Core development build (alpha profile; STU SHA-256 `763545afa2012647300575ca4745b0607feaaade415065bf5c7adace41b96109`), 2026-11-30, with Music Assistant 2.6.3 as the sender, which streams AirPlay 1 (RAOP), not AirPlay 2: a silent file at speaker volume 2, not checked by ear. In two runs `GET /api/now` read `PAUSE_STATE` within 2 s of the pause with the position frozen. Finding: after the sender resumed, the speaker stayed `PAUSE_STATE`. With the player's play button audio reached the mixer again (`msg="audio pcm health"` `owner=AIRPLAY` `source_Bps=75647`) while `/api/now` showed `PAUSE_STATE` for the 14 s until the stop. With the queue's resume command the sender itself stayed paused and no audio arrived; a seek 10 s later showed no change, and the speaker went to standby 19 s after the resume, at the same poll where the sender went idle. Still to do: an AirPlay 2 sender, and resume, and an iPhone pause of 1 minute: the speaker stays selected on the phone and play resumes on it |
| Bluetooth connectable-only outside the pairing window (measured on WLA with the Pi, no phone) | unavailable: Series I; Series III has offline coverage only (scope above) |
| speaker scripts under `/opt/soundtap/` log their errors to `/tmp/soundtap.log`: `bt.sh` and `bt-ctl.sh` (`[bt]` lines); on production, `lan-allow.sh` (`[firewall]` lines); on alpha, `ssh.sh` (`[soundtap] ssh failed`). `lan-allow.sh` is silent without a firewall ruleset | open: on the SoundTouch 20, 0.1.0-alpha.9 Core release build (STU SHA-256 `1af06ac5397c267db1f83f75c01091dc1cf273188b871df6a1666080e06588bf`), 2026-11-29: not run, a production image has no shell |
| reboot after the first install of the own BCO app | open |
| BCO app install on a production image (ADR 0066, the bootloader's TFTP replies accepted on `bcoboot0` only): the log shows `level-2 link bcoboot0 = 192.168.1.101/24` and the image goes over TFTP, without `writing the image over XMODEM instead`, and the BCO then runs the bundled app; on an alpha image the same line names `bcoboot0` | open |
| Bluetooth selection gates track and volume; a phone that starts streaming wakes the speaker into Bluetooth, or takes it when nothing plays, and never takes a source that plays; a phone that pairs in the window selects Bluetooth and waits paused; a connect alone claims nothing; leaving pauses/disconnects | unavailable: Series I; Series III has offline coverage only (scope above) |
| Wi-Fi returns within a minute after a router power cut | open |
| A joined speaker whose only saved network goes away (router switched off, the speaker left running): within about 2 minutes the log has `wifi link lost; starting over`, the setup AP opens, and the speaker joins again when the router is back | open |
| BCO beacon loss without a deauthentication: two saved networks in range, the joined one's access point killed with its power (no deauthentication on air): `dmesg` has `BCO link lost: event 3` within 10 s and the speaker joins the other network; before that, a radio stream for 30 minutes on the joined network has no `BCO link lost` line and no audible dropout | open |
| BCO not there when Wi-Fi is brought up (Pi test AP, home network saved): the card's driver is unloaded (`rmmod soundtap_bco`) and soundtapd restarted: the Wi-Fi problem reads `wlan0 never appeared` and the log repeats it about once a minute (no more than 80 s between lines); loading the driver again (`modprobe soundtap_bco`) is followed within 2 minutes by a join to the test AP without restarting soundtapd or power cycling | open |
| Joined speaker whose DHCP stops answering (Pi test AP, home network saved, speaker joined with an address): on the Pi the DHCP server is stopped while hostapd stays up, then the speaker's lease is dropped (`ip addr flush dev wlan0` over a console, or wait for lease expiry with a 2 minute lease): within about 2 minutes the log has `wifi has no address; starting over`, and then either another saved network joins or the setup network opens; with the DHCP server started again the speaker joins and has an address within 2 minutes of its next try | open |
| Wi-Fi returns within 30 minutes after a router power cut with a phone left on the setup network | open |
| multiroom leader upload over Wi-Fi with BCO flow control (ADR 0031): the kernel log says `BCO transmit flow control on, 6 of 7 buffers free` and `/sys/class/net/bcolink0/bco/flow` reads 1; the ST20 leads one follower on Snapcast PCM at the agreed volume for 10 minutes; the `Tcp:` lines of `/proc/net/snmp` (`OutSegs`, `RetransSegs`) before and after (alpha.3 baseline about 12 retransmissions per second, 1 in 10 segments) and `tx_dropped`, `tx_failed`, `tx_ok`, `link_dropped` and `flow_stops` from that directory (or `bco` in `/api/health`) before and after: `tx_dropped` grows by a few at most while `flow_stops` grows, the retransmission rate falls, and the follower does not disconnect | open: rerun on the release candidate, the BCO link code changed since. Earlier: pass 2026-11-30, SoundTouch 20, 0.1.0-alpha.9 Core development build (alpha profile; STU SHA-256 `763545afa2012647300575ca4745b0607feaaade415065bf5c7adace41b96109`): the SoundTouch 20 leading one SoundTouch 10 on alpha.9, volume 2, near-silent audio on PCM for 603 s. The flow control line and `flow` 1; `tx_dropped` 0 before and after, `flow_stops` +2507, `tx_failed` +21, `tx_ok` +120069, `link_dropped` unchanged; 492 retransmissions in 124059 segments (0.4 %); the follower was connected at every 15 s poll. Not checked by ear. Findings: the leader's own `snapclient` crashed once as the group was ended and `snapserver` restarted (`msg="exited, restarting" comp=proc bin=snapclient err="signal: segmentation fault" in=3s`, restarted by the supervisor); and a UPnP file of digital silence counts as no audio and is started again (`msg="stream produced no audio" comp=player after=45s`) |
| Wi-Fi through soundtapd's manager (ADR 0063, section E): clean provision, wrong password back to the last network, setup AP channel and country, network kept across `kill $(pidof soundtapd)` with the station and with the setup AP, clock synced after the join; the BCO's `wlan0` and `wlan1` (ADR 0031), channel 6 without a country element | open |
| ST20 Wi-Fi with manufacturing or U-Boot country `EU` (ADR 0137): soundtapd requests `DE`, `iw reg get` shows global `DE` before joining, and the kernel logs `BCO regulatory domain DE` with channels 12 and 13 enabled for active scans. Join the bench WPA2 AP on channel 13, get a lease and hold it for 300 s. If the kernel leaves the radio on `00`, check the error in the log and the world-domain warning in `GET /api/health`. | open |
| play a media-server folder as a queue (real UPnP server) | open: partial, on 0.1.0-alpha.44 sha256:fb5ea3ef 2026-12-23: a stand-in UPnP media server on the Pi (a script that answers SSDP and ContentDirectory Browse, not minidlna) served a folder of three 60 s WAV tracks of digital silence; `POST /api/upnp/play` played them in order, muted at volume 0, each reporting `durationMs` 60000 with its position progressing, the first track included. Still to do: the same from a real media server such as minidlna |
| radio station song name in now playing | pass 2026-12-23, 0.1.0-alpha.44 sha256:fb5ea3ef: preset 4 (NPO SterrenNL, TuneIn) muted at volume 0 showed the track title and its artist in `GET /api/now` |
| batch-only fast-retry ordering and walking standby clock; source/queue/metadata checks remain in their own rows | open: on the SoundTouch 20, 0.1.0-alpha.9 Core development build (alpha profile; STU SHA-256 `763545afa2012647300575ca4745b0607feaaade415065bf5c7adace41b96109`), 2026-11-30: not run. The walking standby clock passed on the panel on 0.1.0-alpha.34, 2026-12-17; the fast-retry ordering has not run |
| third batch: panel language, failure notices, UPnP track data (no sound) | open: on the SoundTouch 20, 0.1.0-alpha.9 Core development build (alpha profile; STU SHA-256 `763545afa2012647300575ca4745b0607feaaade415065bf5c7adace41b96109`), 2026-11-30: not run. Panel language and failure notices passed on the panel on 0.1.0-alpha.34, 2026-12-17; track data needs tagged test files |
| AirPlay time bar using an AirPlay 2 sender (iPhone or Music Assistant) | open: partial, on the SoundTouch 20, 0.1.0-alpha.9 Core development build (alpha profile; STU SHA-256 `763545afa2012647300575ca4745b0607feaaade415065bf5c7adace41b96109`), 2026-11-30, with Music Assistant 2.6.3 as the sender, which streams AirPlay 1 (RAOP), not AirPlay 2: a silent file at speaker volume 2, not checked by ear. `durationMs` 180000 as the file and `positionMs` rising, within 0.5 s of the sender's elapsed time from 10 s on (up to 3 s behind it in the first samples), and frozen on pause. After the resume the position only jumped (18, 16, 21 s) instead of counting. Seek was not verified. Still to do: an AirPlay 2 sender, seek, and the bar after a resume |
| Spotify Liked Songs button reads `GET /api/spotify/me/tracks` | pass 2026-12-23, 0.1.0-alpha.44 sha256:fb5ea3ef: `GET /api/spotify/me/tracks` from a paired client answered 200 |
| Go media supervisor: bounded backoff after crashes, immediate deliberate restart, no orphan children after soundtapd restart (ADR 0121) | open: on the SoundTouch 20, 0.1.0-alpha.9 Core development build (alpha profile; STU SHA-256 `763545afa2012647300575ca4745b0607feaaade415065bf5c7adace41b96109`), 2026-11-30: killed by process ID, librespot came back after 3, 6, 12, 24, 48 and 60 s, and after a long run again after 3 s; after soundtapd was killed it was back in 3 s with every media daemon its new child and no orphan. Still to do: an immediate deliberate restart (skipped: the one way tried for it, forgetting the Spotify login, has a known bug being fixed) |
| a second paired phone that connects takes over and the first is disconnected, without standby (two phones) | unavailable: Series I; Series III has offline coverage only (scope above) |
| stock's Wi-Fi carried over by decrypting its profile | open |
| `GET /api/debug?download=1` ZIP includes available install, start, agent, previous-boot and BCO logs | pass 2026-12-23, 0.1.0-alpha.44 sha256:fb5ea3ef, paired client: the agent log, three previous boots, the BCO LAN watch, the network failure log, the kernel log, and the install, start and agent sections; no `current-boot.log` yet (first saved 15 minutes into a boot) and no BCO flash log, as this boot had no BCO flash |
| unconfirmed-boot recovery: a crash loop falls back to the other slot, power cuts keep the count of an unconfirmed install (tools/hil/rollback-check.sh) | open: rerun on the release candidate, the install and boot-selection code changed since. Earlier: historical pass at `bootlimit=3`: 2026-11-12 (run); candidate hash/capture not attached |
| multiroom leader address and id file; reboot of a follower (section D.3) | open: rerun on the release candidate, the factory reset's multiroom cleanup changed since. Earlier: pass 2026-11-30, SoundTouch 20, 0.1.0-alpha.9 Core development build (alpha profile; STU SHA-256 `763545afa2012647300575ca4745b0607feaaade415065bf5c7adace41b96109`): the SoundTouch 20 leading one SoundTouch 10 on alpha.9, volume 2. The follower was rebooted and rejoined by itself; its `GET /api/multiroom/leader` read the leader's address before and after. In a second group the same day the follower's `/mnt/nv/soundtap/multiroom-server`, read while it was following, held two lines: the leader's address, and the id in the leader's `GET /api/info`. Read after the first group had ended, there was no such file |
| press routes allow the press window plus their own work | open |
| current candidate with kernel/ffmpeg and dependency fixes from the dependency updates boots and plays | pass 2026-12-23, 0.1.0-alpha.44 sha256:fb5ea3ef: boots to the confirm at U-Boot count 1, with no init errors, and plays TuneIn, a LAN stream and DLNA tracks muted at volume 0 with no underruns |
| reset and setup chords held during an install or BCO flash | open |
| cancelled or replaced sleep timer does not reach standby | pass 2026-12-23, 0.1.0-alpha.44 sha256:fb5ea3ef: TuneIn muted at volume 0; a 1-minute timer cancelled after 10 s left it playing 80 s later; a 1-minute timer replaced by 2 minutes reached standby 121 s after the replacement (`sleep timer: standby`), not at the first end |
| leave a multiroom group through the web server; regroup | open: rerun on the release candidate, its code changed since. Earlier: pass 0.1.0-alpha.41 sha256:08d4da0d 2026-12-22: following the ST300, it left on its own side and was taken out through the ST300, gone within 1 s each time, and was regrouped from the ST300. Before: pass 2026-12-19, 0.1.0-alpha.36 sha256:acd19194: following the ST300, the ST20 left through `POST /api/multiroom/follow` with an empty host and was invited again, then left and joined again from its own side; the group list followed each step |
| standby CPU and keypad/display wake latency; every key and 1750 ms preset hold; partial CPU measurements above | open |
| multiroom follower starts in a local source's order | open |
| snapserver restarted (`kill $(pidof snapserver)`) 10 times while a leader leads a follower: the log shows no `snapclient` exit with `signal: segmentation fault` or `signal: aborted`, and the follower plays again after each restart | open |
| probe upload `POST /api/firmware` (without `?install=1`, no button press) does not hold the install lock | pass 2026-12-23, 0.1.0-alpha.44 sha256:fb5ea3ef: while a probe upload was still sending at 100 kB/s, a paired client's `?install=1` with a body that is no package answered 400 `package_rejected`, not 409 busy; same boot and slot afterwards, in standby |
| notify clips read one at a time (audible on the WLA only) | open |
| station logos in the UI (images only) | pass 2026-12-23, 0.1.0-alpha.44 sha256:fb5ea3ef: in a headless browser the home view rendered 9 of 9 images and the presets view 14 of 14; preset 6 (Spotify collection) has no logo |
| proxy forwards only to an address that answers as that speaker (multiroom) | open: partial, on 0.1.0-alpha.44 sha256:fb5ea3ef 2026-12-23: through this speaker `/api/devices/{id}/api/info` returned the SoundTouch 10's and the Wireless Link's own details (id, name and model the same as each speaker's own `/api/info`); an earlier try for the SoundTouch 10 answered 502 `device unreachable` while it was busy with another run, and the retry passed. Still to do: an address that does not answer as that speaker |
| a new slot confirms with the router switched off: the boot confirm checks no network (ADR 0010) | open |
| boot confirm waits for the BCO install and `bcolink0`: a trial boot with a new BCO image confirms after the flash, and a BCO cut off mid-flash is flashed again on the next boot, which then confirms (ADR 0010, 0031) | open |
| trial boot without its BCO link (ADR 0010, 0031), on a bench candidate whose BCO app never brings up `bcolink0`, installed into the spare slot with a recorded way back: 30 minutes after soundtapd starts, and never during a BCO flash, the log says `trial boot: the BCO app never brought up bcolink0; rebooting` and the boot trace `rebooting towards rollback`; init's `nand boot:` line rises one count per boot, and after the fourth trial boot U-Boot boots the previous slot, whose soundtapd flashes its own BCO image back and confirms; a confirmed slot with its BCO link gone is never rebooted for it | open |
| install during a trial boot (ADR 0010): while a new slot waits for its confirm (during its BCO flash, `upgrade_available=1` in `fw_printenv`), *Update* on a newer Core card and an upload on the Updates page both say the speaker is still checking its last update (409 `boot_unconfirmed`) and NAND is untouched (no `flash_erase` in the log, the other slot still boots); once the boot is confirmed the same install goes through | open: partial, on 0.1.0-alpha.44 sha256:fb5ea3ef 2026-12-23: on a trial boot after an install (`boot.confirmed` false), an upload of the release to `/api/firmware?install=1` was refused with 409 and `the speaker is still checking the firmware it runs now…`, the message of the `boot_unconfirmed` refusal (the code field was not logged) (log `install refused: the running slot is on trial and the other one is the only proven slot`); once the boot confirmed the same install went through and booted. `POST /api/core-update` on the trial boot answered `current`, as no newer release exists. Still to do: *Update* on a newer Core card during a trial boot, a trial boot during a BCO flash, and the log checked for no `flash_erase` |
| ROM-USB restore of the release's boot chain (`recovery/scripts/rom-usb-restore.py`, [recovery tools](install-records.md#repairing-the-boot-chain-over-rom-usb)): busy pad held, the RAM SPL of the tool's U-Boot build from the ROM | open: rerun on the Wireless Link with the release's recovery bundle, the ROM-USB loader and the recovery tool changed since; that run counts for the ST20 by decision of 2026-12-02. Earlier: pass 2026-12-04 on the Wireless Link, counted for this model (no run of its own), busy pad held |
| Audio path is the bus only, checked without sound: `/api/debug` shows the bus fifo ok and asound on the bus config; no playback without permission | pass 2026-12-23, 0.1.0-alpha.44 sha256:fb5ea3ef: `/api/debug` shows `/run/soundtap/source.pcm (fifo ok)` and asound on `/etc/asound.conf.bus` |
| Init boots the mainline kernel only (no stock-kernel branch): the speaker boots to the confirm, the init log (`/tmp/soundtap.log`) has no missing-variable stop under `set -u`, and the audio path and Wi-Fi come up, checked without sound (no playback without permission) | pass 2026-12-23, 0.1.0-alpha.44 sha256:fb5ea3ef: boots to the confirm at U-Boot count 1; the init log has no missing-variable stop under `set -u` and no init errors; the audio bus and Wi-Fi (through the BCO) came up; silent |
| Sync-out pad on the ST20 ([ST30 sync-out](st30-sync-out.md)), silent, no playback: as root, `devmem 0x44e10968 32` reads `0x00000005` (`uart0_ctsn` as timer 7, as stock); `/sys/class/pwm` has a chip whose `device/of_node/name` is `sync-out-pwm`, with no `pwm0` exported; the init log has no `ST30 sync-out` line; the keypad, the panel and the Wi-Fi lamp work as before, and the audio path comes up, checked without sound | open |

### WLA (53 open)

| Prove on the speaker | Status |
|---|---|
| First install from a pristine stock layout with stock's updater held (ADR 0008): the kept log (`/mnt/nv/soundtap-installer.log`) says `Bose's updater held:` with `SoftwareUpdate` stopped, before the first `NAND.U-Boot-Env` line; the Wireless Link comes up on SoundTap with SoundTap's SPL in mtd0, its U-Boot in mtd4 and the redundant environment (a NAND backup or SoundTap's own check) | open: partial, on 0.1.0-alpha.44 sha256:fb5ea3ef 2026-12-23, not from a pristine layout but right after a way back to Bose through `/api/firmware`: the kept log has `Bose's updater held: 1 processes, 1 stopped; stock's update runs no phase after this one` before the first `NAND.U-Boot-Env` line, and SoundTap came up confirmed at U-Boot count 1 with the same SPL and U-Boot hashes as before. Still to do: from a pristine stock layout. Earlier: pass 2026-12-16, a development build after v0.1.0-alpha.33 that reports 0.1.0-alpha.33 (the released alpha.33 does not clear the boot count), with the installer that clears the boot count and holds Bose's updater a second time (SHA-256 `b0446185c7044beb3fef76c412f58df1f46a1e7738c1167366a20f04be9f2e2b`), installed by Bose 27.0.6's own updater off a LAN feed, after `soundtap-recovery rescue` had written this speaker's stock backup back over ROM USB (12 sessions, each RU-complete) and Bose had started from it with no power cut: the kept log has `holding SoftwareUpdate (pid …)`, then `Bose's updater held: 1 processes, 1 stopped; stock's update runs no phase after this one`, right before the first `NAND.U-Boot-Env` line (`mtd: NAND.U-Boot-Env (/dev/mtd5) …`, then erased and `readback verified`), and no other updater process is named; the installer finished, which it does only if every write of the environment, U-Boot and the four SPL copies read back, and `/api/health` then showed SoundTap's SPL and U-Boot; both environment copies written and read back (`NAND.U-Boot: environment copy at 1835008 written and read back`, `NAND.U-Boot-Env: environment copy at 0 written and read back`, then `bootcmd -> "bootcmd=run nand_boot2;": written (redundant environment)`), and after the boot confirm both 32 KiB copies pass their CRC32 with `bootcmd=run nand_boot2;` and `bootlimit=4`; SoundTap came up from Pong with SoundTap's SPL and U-Boot in `/api/health`, name, volume, presets and recents kept |
| Spotify appears for a speaker with no Spotify login (fresh install, no pairing): within a minute of boot it is listed in the Spotify app on a phone on the same network, `avahi-browse -rt _spotify-connect._tcp` from another host resolves its SRV target to an address, and after a forced avahi host rename (a second host announcing the speaker's host name) it is listed again | open: partial, on 0.1.0-alpha.44 sha256:fb5ea3ef 2026-12-23, right after an install from stock with no Spotify login: an mDNS query from the Pi for `_spotify-connect._tcp` got its PTR and an SRV record, with an address record for its target. Still to do: the Spotify app on a phone and the forced host rename |
| WiLink driver as modules (ADR 0047): the init log has `soundtap-root: WiLink board configuration <region> (country <XX>)`, `loaded wl18xx` and `loaded wlcore_sdio` before `module loading closed`; `dmesg` shows `wl18xx-conf.bin` read once at the driver's probe, after the root filesystem is mounted, with no `falling back to default config`; `cat /sys/module/firmware_class/parameters/path` says `/run/soundtap-root/firmware`; `wlan0` exists before soundtapd starts and keeps the MAC it had (from the fuses); a join, the setup AP and a channel 12/13 network work as before; after a join to an access point that sends country NL, `iw reg get` says NL and the log has `regulatory domain after the join` | open: 2026-11-30, Wireless Link, development build of main reporting 0.1.0-alpha.9 (STU sha256 763545afa2012647300575ca4745b0607feaaade415065bf5c7adace41b96109; SSH), paired client ([Wireless Link runs, 2026-11-30](install-records.md#wireless-link-runs-2026-11-30)): the log lines in the listed order, the firmware path as listed, no `falling back to default config`, `iw reg get` and the join log say NL, channels 12 and 13 listed. Still to do: a `dmesg` line for `wl18xx-conf.bin` (none seen), the MAC, the setup AP, a channel 12/13 access point. 2026-11-30, Wireless Link, later development build of main reporting 0.1.0-alpha.9 (STU sha256 1f2b8bb66eb5a37b17e68919b1b120ffec7443f1e06671729a0d494d5d3584a6; SSH), paired client ([Wireless Link evening runs, 2026-11-30](install-records.md#wireless-link-evening-runs-2026-11-30)): the init log lines in order, the firmware path, no `falling back to default config`, `wlan0` with the MAC it had before the install, a join to a WPA2 access point on channel 13, the setup AP, NL in `iw reg get` and in `regulatory domain after the join`. `dmesg` names no `wl18xx-conf.bin`, as the kernel logs only a failed read. Still to do: proof that `wl18xx-conf.bin` is read once at the probe, and that `wlan0` exists before soundtapd starts |
| No WPA3 on the WL1835 (ADR 0136), on a bench hostapd joined through the setup page with the same password: (a) transition, `wpa_key_mgmt=WPA-PSK SAE`, `ieee80211w=1`: the speaker joins over WPA2-PSK (`su -s /bin/sh soundtapd -c 'wpa_cli -p /var/run/wpa_supplicant -i wlan0 status'`: `key_mgmt=WPA2-PSK`) and DHCP gives an address; (b) WPA3 only, `wpa_key_mgmt=SAE`, `ieee80211w=2`: the join fails and the setup page and the settings say the network only accepts WPA3 and to set the router to WPA2 or WPA2/WPA3, not a wrong password and not that PMF is required | open |
| WEP on the WL1835 (ADR 0136): on a bench hostapd with `wep_key0="abcde"`, `auth_algs=3`, the speaker joins through the setup page with the WEP choice (`su -s /bin/sh soundtapd -c 'wpa_cli -p /var/run/wpa_supplicant -i wlan0 status'` says `key_mgmt=NONE`, `group_cipher=WEP-40`), DHCP gives an address, mDNS finds it; the same with a 104-bit hex key and `auth_algs=2` (shared key) | open: on the Wireless Link, a development build of main reporting 0.1.0-alpha.9 (no SHA-256), 2026-11-28 ([Wireless Link runs](install-records.md#wireless-link-runs-2026-11-28)): a WEP-40 ASCII network (open system and shared key) and a WEP-104 hex network with shared key only (`auth_algs=2`) joined through `POST /api/wifi` rather than the setup page, the speaker reporting WEP-40 and WEP-104; each gave a DHCP lease and then 5 minutes of ping and `GET /api/info` every 10 s with no failure. Still to do: the setup page, `wpa_cli status`'s `key_mgmt`/`group_cipher`, mDNS. 2026-11-30, Wireless Link, later development build of main reporting 0.1.0-alpha.9 (STU sha256 1f2b8bb66eb5a37b17e68919b1b120ffec7443f1e06671729a0d494d5d3584a6; SSH), paired client ([Wireless Link evening runs, 2026-11-30](install-records.md#wireless-link-evening-runs-2026-11-30)): WEP-40 with `auth_algs=3`: a lease 10 s after `POST /api/wifi`, `wpa_cli status` says `key_mgmt=NONE`, `group_cipher=WEP-40`, and the speaker answers mDNS on the test network; WEP-104 hex with `auth_algs=2`: a lease after 11 s and mDNS answers. Still to do: the setup page |
| WEP profile never joins an open twin (ADR 0136), one save: with only a bench hostapd `ssid=wl-twin`, `channel=6` and neither `wep_key` nor `wpa=` in range and the home network saved, `wl-twin` saved as WEP with `POST /api/wifi`: hostapd logs no association from the speaker, the bench gives it no lease, `wpa_supplicant` skips the BSS (its debug log, where one runs: `skip - privacy mismatch`), and the speaker joins the home network without opening the setup network | open: rerun on the release candidate, the Wi-Fi manager's link handling changed since. Earlier: pass 2026-11-30, Wireless Link, later development build of main reporting 0.1.0-alpha.9 (STU sha256 1f2b8bb66eb5a37b17e68919b1b120ffec7443f1e06671729a0d494d5d3584a6; SSH), paired client ([Wireless Link evening runs, 2026-11-30](install-records.md#wireless-link-evening-runs-2026-11-30)): hostapd logged no association from the speaker and gave no lease; the speaker went back to the home network after 104 s (`fellBack: timeout`) without opening the setup network |
| soundtapd runs as `soundtapd` (ADR 0066): `ps` shows soundtapd as that user and `soundtap-root serve` as root, `/proc/$(pidof soundtapd)/status` has `CapEff`, `CapPrm` and `CapBnd` `00000000000034e0` and `CapAmb` 0, the media daemons run as their users with `CapEff` 0 (nqptp: `CAP_NET_BIND_SERVICE` only), and the log has `soundtap-root up` and every `soundtap-root` request it answered; on the first boot after the update from a build that ran it as root, `/mnt/nv/soundtap` and `wifi.conf*` turn soundtapd's and presets, settings, Wi-Fi and Spotify survive; then, as soundtapd: a signed STU install (the log shows each `flash_erase`, `nandwrite`, `ubiformat` and `fw_setenv` via soundtap-root and the readback passes), the boot confirm after the reboot (boot count cleared), `POST /api/reboot`, a Wi-Fi change and the setup AP, a factory reset (Spotify and pairings gone, the speaker comes back in setup), both buttons, both lamps and the hardware watchdog; line out at the agreed volume | open: passed 2026-11-22 (dev STU sha256 b1394fa8): user, capabilities and the media daemons' users as listed; state migrated (presets, settings, Wi-Fi, Spotify kept); an unsigned dev install through soundtap-root with readback, the boot confirm (count cleared) and `POST /api/reboot`; buttons, lamps and the watchdog up as soundtapd (not pressed); line out at volume 2. Still to do: a signed install, a Wi-Fi change, the setup AP, a factory reset, presses and an hour without reset. 2026-11-30, Wireless Link, development build of main reporting 0.1.0-alpha.9 (STU sha256 763545afa2012647300575ca4745b0607feaaade415065bf5c7adace41b96109; SSH), paired client ([Wireless Link runs, 2026-11-30](install-records.md#wireless-link-runs-2026-11-30)): users and capabilities as listed; an unsigned install through soundtap-root, the boot confirm and `POST /api/reboot` passed. An app upload through `/api/soundtapd` with the paired client was accepted and ran as `soundtapd` (the liveness row below used it). 2026-11-30, Wireless Link, later development build of main reporting 0.1.0-alpha.9 (STU sha256 1f2b8bb66eb5a37b17e68919b1b120ffec7443f1e06671729a0d494d5d3584a6; SSH), paired client ([Wireless Link evening runs, 2026-11-30](install-records.md#wireless-link-evening-runs-2026-11-30)): `ps`, the capability sets, the media daemons and the log line as listed; Wi-Fi changes (new network, wrong password, hidden, WEP) and the setup AP worked under soundtapd. Still to do: a signed install, a factory reset, presses and an hour without reset |
| soundtapd keeps no inheritable capability (ADR 0066): `/proc/$(pidof soundtapd)/status` has `CapInh` and `CapAmb` 0 with `CapEff`, `CapPrm` and `CapBnd` still `00000000000034e0`; a Wi-Fi join, DHCP, the setup AP and every media daemon still start (nqptp with `CAP_NET_BIND_SERVICE` as before); a boot with no multiroom group logs no `multiroom status failed`; Bluetooth as its own user: `ps` shows bluetoothd as root and bluealsa and bluealsa-aplay as `bluealsa`, the log has no `no user bluealsa` and no D-Bus refusal for `org.bluealsa`, a phone pairs, plays at the agreed volume and its volume keys move `/api/volume` with the card's mixer untouched, and after a factory reset `/mnt/nv/bluealsa` is `bluealsa`'s | open: Fail 2026-11-30, Wireless Link, development build of main reporting 0.1.0-alpha.9 (STU sha256 763545afa2012647300575ca4745b0607feaaade415065bf5c7adace41b96109; SSH), paired client ([Wireless Link runs, 2026-11-30](install-records.md#wireless-link-runs-2026-11-30)): capabilities as listed and no `multiroom status failed`, but bluealsa did not run: D-Bus refused `org.bluealsa`, because the image lacked `bluealsa-user.conf`. With that file on a temporary RAM overlay bluealsa started as `bluealsa` and owned the name. Still to do: an image with the file, a phone. 2026-11-30, Wireless Link, later development build of main reporting 0.1.0-alpha.9 (STU sha256 1f2b8bb66eb5a37b17e68919b1b120ffec7443f1e06671729a0d494d5d3584a6; SSH), paired client ([Wireless Link evening runs, 2026-11-30](install-records.md#wireless-link-evening-runs-2026-11-30)): `CapInh` and `CapAmb` 0; a join, DHCP, the setup AP and every media daemon start; bluetoothd runs as root, bluealsa as `bluealsa` and owns `org.bluealsa`; a Raspberry Pi paired and played. Still to do: a phone's volume keys, the factory reset |
| signing and the press (ADR 0048): on a production image, an own build's `.stu` picked without `.sig` on the Updates page is reported not signed; *Install firmware* waits for the hold and installs into the inactive slot after it, without the hold it is refused (403) and NAND is untouched; a release's `.stu` with its `.sig`, an older release with `downgrade` and an alpha with its `.sig` each wait for the hold too (the press prompt shows; without the hold, 403 and NAND untouched); Bose's file under the plain confirmation is refused before a write; a `.sig` that does not match is refused (403) without a write; *Update* on a new SoundTap card is one tap with no second step and no hold: the speaker installs while the Updating page shows its percentage (download and write, up to 99), restarts into the new slot by itself, the Updating page follows it away and back, and the new slot is confirmed (`fw_printenv`); a Core update whose download is cut off leaves the speaker running on its slot without a restart; an install over a speaker whose environment held `soundtap_owner_key` leaves it out of both copies after the boot confirmation (`fw_printenv`, `nanddump` of `mtd5` and of `mtd4`+0x1c0000) | open |
| USB stick at power-on (ADR 0130, no `.sig`): a SoundTap `Update.stu` installs and boots the other slot; Bose's `Update.stu` for this model goes back to Bose, bootloaders included, and Bose's software starts; a file for another model, or one with a broken CRC, writes nothing and the old slot boots (`soundtap.recovery=-8` or `-74`); record the time from power-on to the new slot (ADR 0009) | dropped 2026-12-01: no stick route on the Wireless Link, it recovers over ROM USB (earlier: 2026-11-28 `soundtap.recovery=-19`, [USB on the Wireless Link](wla/README.md#usb)) |
| Back to Bose through `/api/firmware` in the USB stick's order (ADR 0009, *The way back to Bose through `/api/firmware`*): Bose's file for this model with the stock confirmation and the press; soundtapd's log shows the kernel read back, then the `fw_setenv` that selects the new slot, then the 8 KiB copy (`nandwrite` to `mtd5`, `flash_erase` of `mtd4`+0x1c0000), then Bose's boot chain, then Bose's recipes; before the restart `nanddump` of `mtd5` reads Bose's 8 KiB copy with Bose's recipes and the new slot, `mtd4`+0x1c0000 reads erased, a second upload is refused (409) and the boot confirm writes nothing; after the restart Bose's software starts from the new slot with name, presets and Wi-Fi kept. Then, back on SoundTap, once more with the power pulled right after that `fw_setenv` (before the `mtd5` write): Bose's software starts under SoundTap's boot chain, and the USB stick with Bose's file finishes the way back | open |
| both buttons at power-on install Update.stu from USB | dropped 2026-12-01: no stick route on the Wireless Link |
| usb1 off, as in stock (`am335x-soundtap-wla.dts`, [USB on the Wireless Link](wla/README.md#usb)): `dmesg` has no `musb-hdrc.1` and no `VBUS_ERROR`; `/sys/class/udc` lists one controller and the gadget console (`ttyGS0`) and the RNDIS link come up as before | open: rerun on the release candidate, its code changed since. Earlier: pass 2026-11-30, Wireless Link, later development build of main reporting 0.1.0-alpha.9 (STU sha256 1f2b8bb66eb5a37b17e68919b1b120ffec7443f1e06671729a0d494d5d3584a6; SSH), paired client ([Wireless Link evening runs, 2026-11-30](install-records.md#wireless-link-evening-runs-2026-11-30)): no `musb-hdrc.1` and no `VBUS_ERROR`, one controller in `/sys/class/udc`; with the port powered the gadget console and RNDIS came up (ping and `GET /api/info` over RNDIS) |
| radio plays through a Wi-Fi stall (read-ahead) | pass 0.1.0-alpha.44 sha256:fb5ea3ef 2026-12-23, paired client: TuneIn through the Pi test access point with its upstream cut, a 5 s cut bridged in `PLAY_STATE` with no underrun; after a 30 s cut the stream came back by itself 7.1 s after the upstream (see the [release checklist](#release-checklist-per-model)). Before: fail 2026-11-30, Wireless Link, later development build of main reporting 0.1.0-alpha.9 (STU sha256 1f2b8bb66eb5a37b17e68919b1b120ffec7443f1e06671729a0d494d5d3584a6; SSH), paired client ([Wireless Link evening runs, 2026-11-30](install-records.md#wireless-link-evening-runs-2026-11-30)): TuneIn played 40 s through the Pi test access point, then forwarding was dropped for 8 s: `radio read-ahead ran dry, showing buffering` 3 s into the stall, one underrun, playing again 7 s after; the read-ahead held only the station's first burst. With 25 s dropped the stream ended after 15 s without data and started again by itself |
| Spotify artist context playback against a live session | open |
| install writes the full chain; a second install leaves mtd0-mtd4 identical | open: partial, on 0.1.0-alpha.44 sha256:fb5ea3ef 2026-12-23: over 10 installs and an install from stock the SPL, U-Boot and spare U-Boot hashes in `/api/health` stayed the same. Still to do: mtd0-mtd4 read back whole (no shell on the production image). Earlier: historical pass, second install identical: 2026-11-15 |
| custom radio URL plays (Custom Station page) | open: 2026-11-29, Wireless Link, signed draft 0.1.0-alpha.9 Core (STU sha256 1af06ac5397c267db1f83f75c01091dc1cf273188b871df6a1666080e06588bf; production image) ([Wireless Link runs, 2026-11-29](install-records.md#wireless-link-runs-2026-11-29)): `POST /api/play` with a stream URL as `stationId` reported `PLAY_STATE` for 60 s with no underrun. On 2026-12-23, 0.1.0-alpha.43 sha256:81fccb71: a silent stream from the Pi reached `PLAY_STATE` (`radio read-ahead: playing`); `/api/now` reported a URL answering 404 as failed after 0.6 s with the reason `no stream address`, and a closed port with `cannot connect`, but the player went on trying the closed port, 10 times in about 75 s (`stream produced no audio` three times), until the speaker went to standby. On 0.1.0-alpha.44 sha256:fb5ea3ef 2026-12-23: an ICY stream of silence from the Pi reached `PLAY_STATE` after 8.7 s with `radio read-ahead: playing`. Still to do: the Custom Station page itself, by ear |
| Bluetooth hint disappears after the pairing window | open: partial, on 0.1.0-alpha.44 sha256:fb5ea3ef 2026-12-23, paired client, the Pi as the phone: `/api/bluetooth` read `discoverable` true while the window was open and false again by 156 s after it opened (read after a pairing, a disconnect and other checks). Still to do: the hint in the web interface. Earlier: pass 2026-11-30, Wireless Link, later development build of main reporting 0.1.0-alpha.9 (STU sha256 1f2b8bb66eb5a37b17e68919b1b120ffec7443f1e06671729a0d494d5d3584a6; SSH), paired client ([Wireless Link evening runs, 2026-11-30](install-records.md#wireless-link-evening-runs-2026-11-30)): with a window opened by `POST /api/bluetooth/pair` and no pairing, the web interface showed the hint; 304 s later the window was closed and the hint gone. After a pairing the window closed at once |
| join a hidden network; visible networks still join | open: rerun on the release candidate, the Wi-Fi manager's link handling changed since. Earlier: pass 2026-11-30, Wireless Link, later development build of main reporting 0.1.0-alpha.9 (STU sha256 1f2b8bb66eb5a37b17e68919b1b120ffec7443f1e06671729a0d494d5d3584a6; SSH), paired client ([Wireless Link evening runs, 2026-11-30](install-records.md#wireless-link-evening-runs-2026-11-30)): a hidden WPA2 network (`ignore_broadcast_ssid=1`) joined 16 s after `POST /api/wifi`; visible networks joined in 15 and 16 s |
| Bluetooth button: press-and-hold time | open |
| phone volume slider follows speaker volume (AVRCP) | pass 0.1.0-alpha.44 sha256:fb5ea3ef 2026-12-23, paired client, the Pi as the phone (A2DP source of digital silence, AVRCP absolute volume through BlueALSA): web app volume 3, 1, 2, 3 reached the Pi as 4, 1, 3, 4 of 127 within 1.5-3 s; the Pi's volume 1, 3, 4, 3 of 127 set the speaker to 1, 2, 3, 2 within a second |
| reconnect of trusted phones when Bluetooth is selected | pass 0.1.0-alpha.44 sha256:fb5ea3ef 2026-12-23, the Pi as the phone (silent): after a disconnect to standby, with the pairing window closed, it connected again and its stream brought `BLUETOOTH` `PLAY_STATE` in 2.3 s (from standby left unmuted at 3, so at the wake floor of 10, which the test muted at once). Not redone: the six quick disconnect and connect cycles of 0.1.0-alpha.41 |
| pairings read and cleared over D-Bus | pass 0.1.0-alpha.44 sha256:fb5ea3ef 2026-12-23, paired client: the Pi, paired and connected, was listed by `/api/bluetooth` as connected; `POST /api/bluetooth/clear` answered 200, logged `bluetooth pairings cleared` with two removed and none failed, and the list was empty |
| stock radio presets kept on the first boot after an install (hot-swap only on ST300) | pass 0.1.0-alpha.44 sha256:fb5ea3ef 2026-12-23, after a way back to Bose and an install from stock: a TuneIn preset stored on Bose in slot 3 and a Radio Browser preset in slot 4 were in SoundTap's presets on the first boot, next to SoundTap's own presets 1 and 2 |
| AirPlay pause/resume from iPhone or other AirPlay 2 sender; Music Assistant partial run linked above | open: 2026-11-30, Wireless Link, later development build of main reporting 0.1.0-alpha.9 (STU sha256 1f2b8bb66eb5a37b17e68919b1b120ffec7443f1e06671729a0d494d5d3584a6; SSH), paired client ([Wireless Link evening runs, 2026-11-30](install-records.md#wireless-link-evening-runs-2026-11-30)): from Music Assistant 2.6.3, which streams classic AirPlay (RAOP): pause gave `PAUSE_STATE` with the position held, resume `PLAY_STATE` with the position advancing. Still to do: an AirPlay 2 sender, and an iPhone pause of 1 minute: the speaker stays selected on the phone and play resumes on it |
| Bluetooth connectable-only outside the pairing window (measured on WLA with the Pi, no phone) | pass 0.1.0-alpha.44 sha256:fb5ea3ef 2026-12-23, paired client, the Pi as the phone: with the window closed `discoverable` was false and a 20 s scan from the Pi did not find the speaker, and before that scan the paired Pi had connected by address with the window closed. After the Pi alone had dropped its bond for the scan, pairing it again in a new window failed on the Pi with `AuthenticationFailed` and nothing in the speaker's log: not settled whether the Pi or the speaker refused |
| speaker scripts under `/opt/soundtap/` log their errors to `/tmp/soundtap.log`: `bt.sh` and `bt-ctl.sh` (`[bt]` lines); on production, `lan-allow.sh` (`[firewall]` lines); on alpha, `ssh.sh` (`[soundtap] ssh failed`). `lan-allow.sh` is silent without a firewall ruleset | open: not run 2026-11-29, Wireless Link, signed draft 0.1.0-alpha.9 Core (STU sha256 1af06ac5397c267db1f83f75c01091dc1cf273188b871df6a1666080e06588bf; production image) ([Wireless Link runs, 2026-11-29](install-records.md#wireless-link-runs-2026-11-29)): needs a shell (no SSH). 2026-11-30, Wireless Link, development build of main reporting 0.1.0-alpha.9 (STU sha256 763545afa2012647300575ca4745b0607feaaade415065bf5c7adace41b96109; SSH), paired client ([Wireless Link runs, 2026-11-30](install-records.md#wireless-link-runs-2026-11-30)): the log has `bt.sh`'s `[bt]` lines and bluealsa's error. Still to do: failures of `bt-ctl.sh` and `ssh.sh` |
| Bluetooth selection gates track and volume; a phone that starts streaming wakes the speaker into Bluetooth, or takes it when nothing plays, and never takes a source that plays; a phone that pairs in the window selects Bluetooth and waits paused; a connect alone claims nothing; leaving pauses/disconnects | open: partial, on 0.1.0-alpha.44 sha256:fb5ea3ef 2026-12-23, the Pi as the phone (digital silence, volume 3 or muted): pairing in the window selected Bluetooth and waited in `PAUSE_STATE`; a connect alone from standby left the speaker in standby; its stream woke the speaker from standby into `BLUETOOTH` `PLAY_STATE` after 1.9 s. While the radio played, its stream did not take the speaker and its AVRCP volume did not change the speaker's; with the radio paused, its stream took the speaker after 1.9 s. Its disconnect put the speaker in standby after 5.3 s. Still to do: the phone's track keys while another source plays (the Pi sends none). Before: partial, 2026-12-23, Wireless Link, 0.1.0-alpha.43 sha256:81fccb71, paired client, the Pi as the phone (digital silence, volume 3): pairing in the window selected Bluetooth at once (`source switch` to BLUETOOTH right after the pairing, before any stream; whether it waited paused was not read), and the Pi's stream then reached `PLAY_STATE` after 2.0 s; stopping its stream (a phone's pause) showed `PAUSE_STATE` after 1.4 s and starting it again `PLAY_STATE` after 1.7 s; the web app's PAUSE and PLAY keys were sent to the phone (`bt.ctl` `name=pause`, `name=play`) and showed `PAUSE_STATE` and `PLAY_STATE` while the Pi, which has no AVRCP player, kept streaming; volume with AVRCP absolute volume passed (row above). Still to do: a stream that wakes the speaker from standby, a phone that takes a speaker playing nothing but never a playing source, a connect alone claiming nothing, and leaving. Earlier, under the old rule, which this run does not satisfy: 2026-11-30, Wireless Link, later development build of main reporting 0.1.0-alpha.9 (STU sha256 1f2b8bb66eb5a37b17e68919b1b120ffec7443f1e06671729a0d494d5d3584a6; SSH), paired client ([Wireless Link evening runs, 2026-11-30](install-records.md#wireless-link-evening-runs-2026-11-30)): with a Raspberry Pi as phone: it streamed while the speaker stayed in standby; with Bluetooth selected it played with its name as station; after standby the speaker stayed in standby and dropped the link |
| Wi-Fi returns within a minute after a router power cut | open: rerun on the release candidate, the Wi-Fi manager's link handling changed since. Earlier: pass 2026-11-30, Wireless Link, later development build of main reporting 0.1.0-alpha.9 (STU sha256 1f2b8bb66eb5a37b17e68919b1b120ffec7443f1e06671729a0d494d5d3584a6; SSH), paired client ([Wireless Link evening runs, 2026-11-30](install-records.md#wireless-link-evening-runs-2026-11-30)): with only the Pi test access point saved, it was taken down for 60 s; the API answered 20 s after it came back |
| A joined speaker whose only saved network goes away (router switched off, the speaker left running): within about 2 minutes the log has `wifi link lost; starting over`, the setup AP opens, and the speaker joins again when the router is back | open |
| Wi-Fi returns within 30 minutes after a router power cut with a phone left on the setup network | open |
| Wi-Fi through soundtapd's manager (ADR 0063, section E): clean provision, wrong password back to the last network, setup AP channel and country, network kept across `kill $(pidof soundtapd)` with the station and with the setup AP, clock synced after the join, region's wl18xx board configuration in `dmesg`; no setup AP without a regulatory country | open: 2026-11-30, Wireless Link, development build of main reporting 0.1.0-alpha.9 (STU sha256 763545afa2012647300575ca4745b0607feaaade415065bf5c7adace41b96109; SSH), paired client ([Wireless Link runs, 2026-11-30](install-records.md#wireless-link-runs-2026-11-30)): after `kill $(pidof soundtapd)` the station stayed (same wpa_supplicant and udhcpc, no new association), and the clock synced after the join. Still to do: provisioning, wrong password, the setup AP. 2026-11-30, Wireless Link, later development build of main reporting 0.1.0-alpha.9 (STU sha256 1f2b8bb66eb5a37b17e68919b1b120ffec7443f1e06671729a0d494d5d3584a6; SSH), paired client ([Wireless Link evening runs, 2026-11-30](install-records.md#wireless-link-evening-runs-2026-11-30)): a new network joined in 16 s; a wrong password went back to the home network after 100 s with the saved list unchanged; with no network after a reboot the setup AP opened (open, channel 11, country GB) and the saved network was tried again about every minute; the clock synced after the join. Still to do: `kill $(pidof soundtapd)` with the setup AP up |
| play a media-server folder as a queue (real UPnP server) | open: partial, on 0.1.0-alpha.44 sha256:fb5ea3ef 2026-12-23, with a Python media server on the Pi instead of a real one (five 60 s silent WAV tracks, volume 3): the folder played from track 1, went on to track 2 at its end with the position starting again from 0, and an empty container browsed as `[]`. Still to do: a real UPnP server. Earlier: pass 2026-11-30 on ReadyMedia, later development build of main reporting 0.1.0-alpha.9 (STU sha256 1f2b8bb66eb5a37b17e68919b1b120ffec7443f1e06671729a0d494d5d3584a6; SSH) ([Wireless Link evening runs, 2026-11-30](install-records.md#wireless-link-evening-runs-2026-11-30)) |
| radio station song name in now playing | pass 0.1.0-alpha.44 sha256:fb5ea3ef 2026-12-23: TuneIn preset 1 showed the song title as `track` and the artist as `artist` in `/api/now` |
| AirPlay time bar using an AirPlay 2 sender (iPhone or Music Assistant) | open: 2026-11-30, Wireless Link, later development build of main reporting 0.1.0-alpha.9 (STU sha256 1f2b8bb66eb5a37b17e68919b1b120ffec7443f1e06671729a0d494d5d3584a6; SSH), paired client ([Wireless Link evening runs, 2026-11-30](install-records.md#wireless-link-evening-runs-2026-11-30)): from Music Assistant 2.6.3, which streams classic AirPlay (RAOP): `/api/position` advanced against a duration of 180000 ms and held while paused. Still to do: an AirPlay 2 sender |
| AirPlay title, artist and album from an AirPlay 2 sender (iPhone Music app) show in `GET /api/now` and on the display, and follow a track change | open |
| Spotify Liked Songs button reads `GET /api/spotify/me/tracks` | open |
| Go media supervisor: bounded backoff after crashes, immediate deliberate restart, no orphan children after soundtapd restart (ADR 0121) | open: on the Wireless Link, a development build of main reporting 0.1.0-alpha.9 (no SHA-256), 2026-11-28 ([Wireless Link runs](install-records.md#wireless-link-runs-2026-11-28)): librespot, snapserver, shairport-sync and nqptp each came back 3 s after a kill, repeated kills backed off 6, 12, 24, 47 and 59 s (capped at 60 s); after `kill $(pidof soundtapd)` no media child was left, soundtapd and every daemon were back in 4 s, and `wlan0` kept its address with wpa_supplicant and udhcpc unchanged and no reassociation. Still to do: the immediate deliberate restart, the release candidate. Not run 2026-11-29, Wireless Link, signed draft 0.1.0-alpha.9 Core (STU sha256 1af06ac5397c267db1f83f75c01091dc1cf273188b871df6a1666080e06588bf; production image) ([Wireless Link runs, 2026-11-29](install-records.md#wireless-link-runs-2026-11-29)): needs a shell to kill the daemons (no SSH). 2026-11-30, Wireless Link, development build of main reporting 0.1.0-alpha.9 (STU sha256 763545afa2012647300575ca4745b0607feaaade415065bf5c7adace41b96109; SSH), paired client ([Wireless Link runs, 2026-11-30](install-records.md#wireless-link-runs-2026-11-30)): librespot, snapserver, shairport-sync and nqptp each came back 3 s after a kill; repeated kills of librespot waited 6, 12, 24, 48 and 60 s; after a kill of soundtapd it was back in 2 s; one old media child still existed 0.7 s after the kill, and in a list of the processes by the media daemons' names, taken 8 s after soundtapd was back, each parent included, there were only four new processes, all children of the new soundtapd. The deliberate restart was tried with `POST /api/spotify/disconnect` and not reached: it answered 500, `permission denied` on `/mnt/nv/spotify/system/credentials.json`. Still to do: the immediate deliberate restart, the release candidate |
| a second paired phone that connects takes over and the first is disconnected, without standby (two phones) | open |
| stock's Wi-Fi carried over by decrypting its profile | open: historical pass 2026-11-11 (run, candidate hash not attached) was on `wifi.sh`; rerun on soundtapd's Wi-Fi manager |
| `GET /api/debug?download=1` ZIP includes available install, start, agent, previous-boot and BCO logs | pass 0.1.0-alpha.44 sha256:fb5ea3ef 2026-12-23, paired client: the ZIP held the live `/tmp/soundtap.log`, the boot log, the installer log, three previous-boot logs, the network failure log and the last boot's console (`last-boot/`); no install or start log existed (`<none>`), and the Wireless Link has no BCO logs |
| multiroom leader address and id file; reboot of a follower (section D.3) | open |
| current candidate with kernel/ffmpeg and dependency fixes from the dependency updates boots and plays | open: 2026-11-29, Wireless Link, signed draft 0.1.0-alpha.9 Core (STU sha256 1af06ac5397c267db1f83f75c01091dc1cf273188b871df6a1666080e06588bf; production image) ([Wireless Link runs, 2026-11-29](install-records.md#wireless-link-runs-2026-11-29)): installed, booted and confirmed; preset 1 reported `PLAY_STATE` for 60 s with no underrun. Still to do: line out by ear. 2026-11-30, Wireless Link, later development build of main reporting 0.1.0-alpha.9 (STU sha256 1f2b8bb66eb5a37b17e68919b1b120ffec7443f1e06671729a0d494d5d3584a6; SSH), paired client ([Wireless Link evening runs, 2026-11-30](install-records.md#wireless-link-evening-runs-2026-11-30)): installed, booted at U-Boot count 1, confirmed; TuneIn, a UPnP queue and AirPlay played. Still to do: line out by ear |
| front-panel reset/setup chords held during an install (BCO flash applies only to ST20) | open |
| cancelled or replaced sleep timer does not reach standby | pass 0.1.0-alpha.44 sha256:fb5ea3ef 2026-12-23, radio at volume 3: a cancelled 1 minute timer left it playing 90 s later; a 1 minute timer replaced by a 2 minute one reached standby 120.5 s after the replacement |
| leave a multiroom group through the web server; regroup | open |
| clearing pairings ends a phone's stream | pass 0.1.0-alpha.44 sha256:fb5ea3ef 2026-12-23, the Pi as the phone, freshly paired and streaming (muted): `POST /api/bluetooth/clear` answered 200, the speaker was in standby 5.2 s later, the Pi disconnected and its stream ended |
| multiroom follower starts in a local source's order | open |
| snapserver restarted (`kill $(pidof snapserver)`) 10 times while a leader leads a follower: the log shows no `snapclient` exit with `signal: segmentation fault` or `signal: aborted`, and the follower plays again after each restart | open |
| probe upload `POST /api/firmware` (without `?install=1`, no button press) does not hold the install lock | pass 0.1.0-alpha.44 sha256:fb5ea3ef 2026-12-23, paired client: while a truncated 24 MiB probe upload (no `install=1`) ran for 30 s, three `POST /api/reboot` with `{"confirm":false}`, which takes the install lock before it reads the body, answered 400 and not 409; the probe ended in 415, same boot, still confirmed |
| notify clips read one at a time (audible on the WLA only) | open: 2026-11-29, Wireless Link, signed draft 0.1.0-alpha.9 Core (STU sha256 1af06ac5397c267db1f83f75c01091dc1cf273188b871df6a1666080e06588bf; production image) ([Wireless Link runs, 2026-11-29](install-records.md#wireless-link-runs-2026-11-29)): an upload sent while a slow one was still being read got 503 `busy`; the slow one and a later one got 200; the log shows two announcements, none for the refused one, at volume 10 although 3 was asked (the API's notification minimum). On 0.1.0-alpha.44 sha256:fb5ea3ef 2026-12-23, silent clips over a silent stream at volume 3: an upload sent while a slow one was still being read got 503 `busy` (`another clip is uploading`); the slow one and a later one got 200, and the log shows two announcements. A first try that day proved nothing: its slow upload was done before the second began. Still to do: by ear |
| station logos in the UI (images only) | open: partial, on 0.1.0-alpha.44 sha256:fb5ea3ef 2026-12-23: `GET /api/presets` read twice, both presets' logos answered 200. Still to do: the logos in the web interface. Earlier: pass 2026-11-30, Wireless Link, development build of main reporting 0.1.0-alpha.9 (STU sha256 763545afa2012647300575ca4745b0607feaaade415065bf5c7adace41b96109; SSH), paired client ([Wireless Link runs, 2026-11-30](install-records.md#wireless-link-runs-2026-11-30)): in the web interface at 420 px (headless Chromium) the logos of both filled presets and of every recent entry that has one rendered; entries without a logo show their initials |
| proxy forwards only to an address that answers as that speaker (multiroom) | open |
| a new slot confirms with the router switched off: the boot confirm checks no network (ADR 0010) | pass 0.1.0-alpha.44 sha256:fb5ea3ef 2026-12-23, paired client: the release's signed `.stu` installed through the Pi test access point, the only saved network, which was taken down right after `POST /api/reboot`: the new slot logged `boot confirmed` about 90 s after the reboot, at U-Boot count 1 with no warning, before the access point came back 5 minutes later; the speaker joined it again by itself |
| ROM-USB restore of the release's boot chain (`recovery/scripts/rom-usb-restore.py`, [recovery tools](install-records.md#repairing-the-boot-chain-over-rom-usb)) | open: rerun with the release's recovery bundle, the ROM-USB loader and the recovery tool changed since. Earlier: pass 2026-12-04, Wireless Link: boot chain installed, partition restored, `.stu` installed and a rescue to a backup, see the `soundtap-recovery` rows below |
| `soundtap-recovery restore` and `install` with the bundle's generic RAM U-Boot (`SOUNDTAP_UBOOT_NAND_BLOB=1`, [contributor note](../contributors/recovery-tool.md#install-rescue-and-restore)), after the one-SPL row above passed and with a fresh `soundtap-recovery backup` and `verify` of this speaker in hand: first a blob served by hand with one body byte flipped, which the U-Boot refuses (`RU-blob-refused`, nothing written, the ranges read back equal to the backup); then `restore` of the slot that is not running (`NAND.Kernel-Ping` or `NAND.Kernel-Pong`) from that backup, read back byte for byte equal to it and the speaker boots; then `install` of the release's boot chain, the speaker boots at U-Boot count 1 after a cold power-on; each run ends in `RU-complete`, and a backup of another unit is refused | open: rerun with the release's recovery bundle, the ROM-USB loader and the recovery tool changed since. Earlier: pass 2026-12-04, Wireless Link: the flipped blob was refused (`RU-blob-refused`), `restore` of `NAND.Kernel-Ping` read back equal and the speaker booted, `install` of the boot chain booted at U-Boot count 1 after a cold power-on, and a backup of another unit was refused (artifact SHA-256 not recorded) |
| `soundtap-recovery install FILE.stu` of a SoundTap package ([contributor note](../contributors/recovery-tool.md#install-filestu)), after the row above passed and with a fresh backup in hand: every session ends in `RU-complete`, the board comes back into ROM USB by itself between sessions with the cable in, and after unplugging and a power-cycle the speaker boots SoundTap from Pong with no environment, which soundtapd rebuilds; a second backup shows `NAND.Manufacturing-Data` and `NAND.Persistent-Storage` unchanged | open: rerun with the release's recovery bundle, the ROM-USB loader and the recovery tool changed since. Earlier: pass 2026-12-04, Wireless Link, 0.1.0-alpha.14 package (artifact SHA-256 not recorded): every session ended in `RU-complete` and the speaker came back and booted |
| `soundtap-recovery install FILE.stu` of Bose's own SoundTouch update for the model: Bose's MLO (taken whole) and U-Boot boot, Bose's U-Boot boots Ping with the 8 KiB environment the tool writes, and the speaker runs stock firmware | open: rerun with the release's recovery bundle, the ROM-USB loader and the recovery tool changed since. Earlier: pass 2026-12-15, Wireless Link: Bose's update written over ROM USB in six sessions, each ending in `RU-complete`, and with the cable out the speaker booted stock firmware 27.0.6 (the 2026-12-04 run had written an environment without the NAND places, see the [contributor note](../contributors/recovery-tool.md#open)); Bose package SHA-256 `ecd3f316ad53292b9841c94e2f81cfa15ef81dc12ad79376514ea1d130ee61e2`, rescue bundle's restore U-Boot not recorded |
| `soundtap-recovery install FILE.stu` of Bose's own SoundTouch update for one model, run on a speaker of another model: refused after the board is read, nothing asked or written | open: shown by `recovery/tests/test_install.py` only |
| `soundtap-recovery rescue BACKUP` of the speaker's own backup: the whole NAND written back but `NAND.Manufacturing-Data`, a second backup equal to the first in every written partition, the speaker boots as it did | open: rerun with the release's recovery bundle, the ROM-USB loader and the recovery tool changed since. Earlier: pass 2026-12-04, Wireless Link: the whole NAND was written back and a second backup was equal to the first except pages of mounted UBIFS and bytes that are only out-of-band (artifact SHA-256 not recorded); 2026-12-15, Wireless Link: a rescue to a backup of its own taken while it ran stock, and the speaker booted Bose's software |
| ROM-USB sessions never leave the board hanging in RAM U-Boot (W45, [contributor note](../contributors/recovery-tool.md#install-rescue-and-restore)): 40 read-only `detect` starts in a row from a power cut all pass with no restart, beside main's bundle in the same session; with the loader killed once it has served `u-boot.img` the board is back in the ROM by itself within about 60 s; with the loader held silent for 75 s it boots the board again and the read ends in `DP-end` | open: rerun with the release's recovery bundle, the RAM U-Boot changed after these runs (the bound disarmed on a finished transfer, a restore reset after a lost transfer). Earlier: pass 2026-12-23, Wireless Link: development recovery bundle (detect `u-boot.img` sha256 d04fa52bd0ee7bda2f4ecb79c7414a04fd1a571f9b3f688eb71709d037b58ec2, `rom-usb-loader` sha256 b2b922d27790873c67cc46c70134b69810cbd02e384afbf58569c1b7da99311c), 40 of 40 `detect` starts passed, none restarted and none with a failed enumeration on the host; main's bundle in the same session passed 18 of 20, and twice the board stayed off USB until the power was cut; killed loader: back in the ROM 63.5 s later, then a fresh `detect` passed; held loader: two boots in one run, `DP-end`. That detect U-Boot predates the disarm on a finished TFTP transfer. Then, with a later bundle (`rom-usb-loader` sha256 a5a1a12bb0c1f727213f8b707ad9ab774671f701ddcb33221d6c4345f152904d, backup `MLO` sha256 255a545fc9b16f7b20968e3b4b55df3735abb605cf1bea1a05320cfe8d1499c3, first backup session's `u-boot.img` sha256 0e8fc1ca65f5db4247660e82faa92fd63e4fdc2ee1ebb5d35435e1c950ccb496), one full read-only `soundtap-recovery backup` (5 sessions, a power cut before each): every session ended in `DP-end` 82 to 183 s after its loader started, 36 to 137 s after it served `u-boot.img`, with no restart, and `verify` passed. ST20 (NAND boot after the reset) not tested |
| A ROM-USB write session (`soundtap-recovery restore` of one partition, or the one-blob `rom-usb-restore.py`) with the bundle that has the 60 s bound and the write's `if tftpboot` gate ends in `RU-complete` with no restart, and the speaker boots as before | open: rerun with the release's recovery bundle, the restore U-Boot changed after this run (it now resets after a lost transfer). Earlier: pass 2026-12-23, Wireless Link on 0.1.0-alpha.43 from Ping: `soundtap-recovery restore --partition NAND.SPL.backup3` from this speaker's own full backup of 2026-12-04 (its SHA256SUMS and `verify` checked first; that partition holds the same bytes as the speaker did, so the NAND ends as it was) ran one detect and one write session, each with 0 restarts and loader exit 0; the write session's U-Boot fetched the 393248-byte blob right after `RU-start`, about 59 s after the ROM boot, and said `RU-complete` 7 s later; with power on and the USB port off the speaker then booted its NAND, on 0.1.0-alpha.43 from Ping, confirmed, U-Boot count 1, SPL and U-Boot at the product pins; loader SHA-256 `92c33393fc6839900835459221bd3222f941acee4f5f36dd3b6c91f96a306765`, restore MLO `34d90cf55e9ddf5772fc7726dd0b749f4bdd557f6c0262428da88b3508008c4c`, restore u-boot.img `5fec2b70f932199a175419d4dc9aee7e1d3524b5d6d147a4fab58efd87518a14`; a transfer that fails (`RU-fetch-failed`) was not run on a speaker |
| A ROM-USB restore session whose blob never arrives (the loader started with `--watch-file` under another name, so the U-Boot's `tftpboot` of `soundtap-rom-usb` fails): the board says `RU-fetch-failed`, writes nothing and resets into its ROM, the tool ends that session at once, and its next try starts without a power cut | open |
| First SoundTap install from Bose's software right after `soundtap-recovery` runs over ROM USB, with no power cut between them ([ADR 0010](../decisions/0010-ab-slots-boot-confirm-rollback.md)): the installer log says `boot count cleared (RTC SCRATCH2)`, the first boot is at U-Boot count 1 and comes up on SoundTap from Pong, not on Bose from Ping | open: rerun on the release candidate, its code changed since. Earlier: pass 2026-12-16, a development build after v0.1.0-alpha.33 that reports 0.1.0-alpha.33 (the released alpha.33 does not clear the boot count), with the installer that clears the boot count and holds Bose's updater a second time (SHA-256 `b0446185c7044beb3fef76c412f58df1f46a1e7738c1167366a20f04be9f2e2b`), installed by Bose 27.0.6's own updater off a LAN feed, after `soundtap-recovery rescue` had written this speaker's stock backup back over ROM USB (12 sessions, each RU-complete) and Bose had started from it with no power cut (the recovery bundle predates the RAM U-Boot that no longer counts boots, so SCRATCH2 would have held the count of its sessions; the value was not read): the installer log says `boot count cleared (RTC SCRATCH2)` right after the redundant environment's `bootcmd` line and before `rebooting into the candidate slot`, and the first boot came up on SoundTap from Pong at U-Boot count 1, confirmed, reset cause `warm-sw` |
| one SPL for every model (ADR 0009): first, read-only on all four speakers, `EFUSE_SMA` (`0x44e107fc`) bits 17:16 read 2 (ZCE) on the WLA, ST10 and ST300 and anything else on the ST20; then on the WLA only `NAND.SPL` (copy 0) rewritten with the one SPL, copies 1-3 untouched, and after a cold boot the SPL the ROM ran (SRAM `0x402f0400`, read through `/dev/mem`) matches that SPL byte for byte; then a full install, 20 cold power-ons and 20 warm reboots, each at U-Boot count 1, the MPU at 600 MHz | open: rerun on the release candidate, the pass names no build. Earlier: pass 2026-12-03: the one SPL installed on the WLA, then 20 cold power-ons and, on the final U-Boot build, 10 warm reboots (not 20), each at U-Boot count 1, the MPU at 600 MHz, and `memtester` for 10 minutes with no error |
| DDR data ratios by chip package on the WLA (ADR 0009), after its one-SPL row passed: on a SoundTap development build whose SPL reads the package from `EFUSE_SMA` (`0x44e107fc`), the DDR PHY data macro 0 ratios read back through `/dev/mem` are `0x38` read DQS (`0x44e120c8`), `0xbd` write DQS (`0x44e120dc`), `0xfa` FIFO write enable (`0x44e12108`) and `0xf5` write data (`0x44e12120`), as the stock SPL gives the ZCE package; then 20 cold power-ons, each at U-Boot count 1, and `memtester 64M` for 10 minutes with no error, no kernel fault and no ramoops record | open |
| 20 warm reboots after the confirm, all at U-Boot count 1 (`boot.ubootCount` 1 in `/api/health`, no boot count warning; `/sys/kernel/reboot/mode` reads `warm` before each) and `boot.resetCause` without `wdt1`; a boot at count 2 records its `resetCause` (`wdt1`: the first start hung and the SPL's WDT1 window reset it) | pass 0.1.0-alpha.44 sha256:fb5ea3ef 2026-12-23, paired client, `POST /api/reboot`: 20/20 at U-Boot count 1, `resetCause` `warm-sw`, no warning, health after 38-40 s and confirmed after 101-104 s; every previous boot's log has `rebootMode=warm` before its reboot. Earlier: 2026-11-28 (alpha build of main, Pi bench, `reboot` over SSH, 10 runs; artifact SHA-256 not recorded): 8 at count 1 (health ~34 s, confirmed ~86 s); boots 4 and 6 at count 2 (health ~132 s, confirmed ~183 s), slot unchanged, no record of the failed start in ramoops; cause not established. 2026-11-30, Wireless Link, later development build of main reporting 0.1.0-alpha.9 (STU sha256 1f2b8bb66eb5a37b17e68919b1b120ffec7443f1e06671729a0d494d5d3584a6; SSH), paired client ([Wireless Link evening runs, 2026-11-30](install-records.md#wireless-link-evening-runs-2026-11-30)): 20 reboots through `POST /api/reboot`, all at U-Boot count 1, `resetCause` cold, no warnings; health after 58-59 s, confirmed after 107-109 s. `/sys/kernel/reboot/mode` read `cold` once, not before each. |
| Audio goes through the bus only (the Mixer is the one audio path, no legacy direct path): TuneIn plus AirPlay or Bluetooth play in turn at volume 3 and the sound is clean, `/api/debug` shows the bus fifo ok and asound on the bus config, the speaker goes back to standby afterwards | open: partial, on 0.1.0-alpha.44 sha256:fb5ea3ef 2026-12-23, silent: TuneIn and then Bluetooth from the Pi played in turn at volume 3; `/api/debug` shows `/run/soundtap/source.pcm (fifo ok)` and asound on `/etc/asound.conf.bus`, and the speaker went back to standby. Still to do: the sound, by ear |
| Init boots the mainline kernel only (no stock-kernel branch): the speaker boots to the confirm, the init log (`/tmp/soundtap.log`) has no missing-variable stop under `set -u`, and the audio path and Wi-Fi come up, volume at most 3, standby afterwards | pass 0.1.0-alpha.44 sha256:fb5ea3ef 2026-12-23: the speaker boots to the confirm on Linux 6.12 (20 warm reboots and 10 installs), the init log has no missing-variable stop, the bus fifo and Wi-Fi come up, at volume 3 and in standby afterwards |

### ST300 (35 open)

| Prove on the speaker | Status |
|---|---|
| First install from a pristine stock layout with stock's updater held (ADR 0008): the kept log (`/mnt/nv/soundtap-installer.log`) says `Bose's updater held:` with `SoftwareUpdate` stopped, before the first `NAND.U-Boot-Env` line; the ST300 comes up on SoundTap with SoundTap's SPL in mtd0, its U-Boot in mtd4 and the redundant environment (a NAND backup or SoundTap's own check) | open |
| one SPL and U-Boot for every model on the ST300 (ADR 0009), after the WLA row passed: first, read-only, `EFUSE_SMA` (`0x44e107fc`) bits 17:16 read 2 (ZCE), which also settles the ZCE pin (gpio0_26) of its recovery combo; then the one SPL and U-Boot installed, and after a cold power-on and a warm reboot `rt_v` is `ginger`, `bootdelay` is -2 and U-Boot counts 1 | open: rerun on the release candidate, its code changed since. Earlier: pass 2026-12-03: the one SPL and U-Boot installed from a 0.1.0-alpha.10 build, then the boot confirmed on 0.1.0-alpha.13 at U-Boot count 1 and `memtester` for 10 minutes with no error; run with the U-Boot build before the final rename, so the release candidate repeats the boot. The first boot after the install was cold; then 10 of 10 warm reboots passed, each at U-Boot count 1 |
| DDR data ratios by chip package on the ST300 (ADR 0009), after its one-SPL row passed: on a SoundTap development build whose SPL reads the package from `EFUSE_SMA` (`0x44e107fc`), the DDR PHY data macro 0 ratios read back through `/dev/mem` are `0x38` read DQS (`0x44e120c8`), `0xbd` write DQS (`0x44e120dc`), `0xfa` FIFO write enable (`0x44e12108`) and `0xf5` write data (`0x44e12120`), as the stock SPL gives the ZCE package; then 20 cold power-ons, each at U-Boot count 1, and `memtester 64M` for 10 minutes with no error, no kernel fault and no ramoops record | open |
| Spotify appears for a speaker with no Spotify login (fresh install, no pairing): within a minute of boot it is listed in the Spotify app on a phone on the same network, `avahi-browse -rt _spotify-connect._tcp` from another host resolves its SRV target to an address, and after a forced avahi host rename (a second host announcing the speaker's host name) it is listed again | open |
| WiLink driver as modules (ADR 0047): the init log has `soundtap-root: WiLink board configuration <region> (country <XX>)`, `loaded wl18xx` and `loaded wlcore_sdio` before `module loading closed`; `dmesg` shows `wl18xx-conf.bin` read once at the driver's probe, after the root filesystem is mounted, with no `falling back to default config`; `cat /sys/module/firmware_class/parameters/path` says `/run/soundtap-root/firmware`; `wlan0` exists before soundtapd starts and keeps the MAC it had (from the fuses); a join, the setup AP and a channel 12/13 network work as before; after a join to an access point that sends country NL, `iw reg get` says NL and the log has `regulatory domain after the join` | open: 2026-11-30, SoundTouch 300 (ginger), development build of main reporting 0.1.0-alpha.9 (STU SHA-256 `763545afa2012647300575ca4745b0607feaaade415065bf5c7adace41b96109`): the log has the board configuration (region DF, country GB), `loaded wl18xx` and `loaded wlcore_sdio` before `module loading closed`; no `falling back to default config` in `dmesg`; the firmware path is `/run/soundtap-root/firmware`; after the join `iw reg get` says NL and the log has `regulatory domain after the join`. Still to do: the read of `wl18xx-conf.bin` at probe, `wlan0` order and MAC, setup AP, channel 12/13, the release candidate. |
| No WPA3 on the WL1835 (ADR 0136), on a bench hostapd joined through the setup page with the same password: (a) transition, `wpa_key_mgmt=WPA-PSK SAE`, `ieee80211w=1`: the speaker joins over WPA2-PSK (`su -s /bin/sh soundtapd -c 'wpa_cli -p /var/run/wpa_supplicant -i wlan0 status'`: `key_mgmt=WPA2-PSK`) and DHCP gives an address; (b) WPA3 only, `wpa_key_mgmt=SAE`, `ieee80211w=2`: the join fails and the setup page and the settings say the network only accepts WPA3 and to set the router to WPA2 or WPA2/WPA3, not a wrong password and not that PMF is required | open |
| WEP on the WL1835 (ADR 0136): on a bench hostapd with `wep_key0="abcde"`, `auth_algs=3`, the speaker joins through the setup page with the WEP choice (`su -s /bin/sh soundtapd -c 'wpa_cli -p /var/run/wpa_supplicant -i wlan0 status'` says `key_mgmt=NONE`, `group_cipher=WEP-40`), DHCP gives an address, mDNS finds it; the same with a 104-bit hex key and `auth_algs=2` (shared key) | open |
| soundtapd runs as `soundtapd` (ADR 0066): `ps` shows soundtapd as that user and `soundtap-root serve` as root, `/proc/$(pidof soundtapd)/status` has `CapEff`, `CapPrm` and `CapBnd` `00000000000034e0` and `CapAmb` 0, the media daemons run as their users with `CapEff` 0 (nqptp: `CAP_NET_BIND_SERVICE` only), and the log has `soundtap-root up` and every `soundtap-root` request it answered; on the first boot after the update from a build that ran it as root, `/mnt/nv/soundtap` and `wifi.conf*` turn soundtapd's and presets, settings, Wi-Fi and Spotify survive; then, as soundtapd: a signed STU install (the log shows each `flash_erase`, `nandwrite`, `ubiformat` and `fw_setenv` via soundtap-root and the readback passes), the boot confirm after the reboot (boot count cleared), `POST /api/reboot`, a Wi-Fi change and the setup AP, a factory reset (Spotify and pairings gone, the speaker comes back in setup), the LPM serial link to the soundbar processor (op `0x08` only as `rebootBar` after two minutes of silence, never `0xa4` outside the bench endpoint) and the hardware watchdog; audio at the agreed volume | open: 2026-11-30, SoundTouch 300 (ginger), development build of main reporting 0.1.0-alpha.9 (STU SHA-256 `763545afa2012647300575ca4745b0607feaaade415065bf5c7adace41b96109`): soundtapd runs as `soundtapd` with `CapEff`, `CapPrm`, `CapBnd` `00000000000034e0` and `CapAmb` 0; librespot, snapserver and shairport-sync run as their users with `CapEff` 0, nqptp with `CAP_NET_BIND_SERVICE` only; `soundtap-root up` is logged. An unsigned STU install logged `flash_erase`, `nandwrite`, `ubiformat` and `fw_setenv` via soundtap-root, `POST /api/reboot` from a paired client rebooted into it and the boot was confirmed. Still to do: a signed install, the first boot after a root build, and every later step of the row, on the release candidate. |
| soundtapd keeps no inheritable capability (ADR 0066): `/proc/$(pidof soundtapd)/status` has `CapInh` and `CapAmb` 0 with `CapEff`, `CapPrm` and `CapBnd` still `00000000000034e0`; a Wi-Fi join, DHCP, the setup AP and every media daemon still start (nqptp with `CAP_NET_BIND_SERVICE` as before); a boot with no multiroom group logs no `multiroom status failed`; Bluetooth as its own user: `ps` shows bluetoothd as root and bluealsa and bluealsa-aplay as `bluealsa`, the log has no `no user bluealsa` and no D-Bus refusal for `org.bluealsa`, a phone pairs, plays at the agreed volume and its volume keys move `/api/volume` with the card's mixer untouched, and after a factory reset `/mnt/nv/bluealsa` is `bluealsa`'s | open: 2026-11-30, SoundTouch 300 (ginger), development build of main reporting 0.1.0-alpha.9 (STU SHA-256 `763545afa2012647300575ca4745b0607feaaade415065bf5c7adace41b96109`): `CapInh` and `CapAmb` of soundtapd are 0 and no `multiroom status failed` is logged. **Fail:** bluealsa does not run: it logs `Couldn't acquire D-Bus name` for `org.bluealsa`, and the image lacks `/etc/dbus-1/system.d/bluealsa-user.conf`. Still to do: rerun with a fixed build; no Bluetooth audio test was run. |
| signing and the press (ADR 0048): on a production image, an own build's `.stu` picked without `.sig` on the Updates page is reported not signed; *Install firmware* waits for the hold and installs into the inactive slot after it, without the hold it is refused (403) and NAND is untouched; a release's `.stu` with its `.sig`, an older release with `downgrade` and an alpha with its `.sig` each wait for the hold too (the press prompt shows; without the hold, 403 and NAND untouched); Bose's file under the plain confirmation is refused before a write; a `.sig` that does not match is refused (403) without a write; *Update* on a new SoundTap card is one tap with no second step and no hold: the speaker installs while the Updating page shows its percentage (download and write, up to 99), restarts into the new slot by itself, the Updating page follows it away and back, and the new slot is confirmed (`fw_printenv`); a Core update whose download is cut off leaves the speaker running on its slot without a restart; an install over a speaker whose environment held `soundtap_owner_key` leaves it out of both copies after the boot confirmation (`fw_printenv`, `nanddump` of `mtd5` and of `mtd4`+0x1c0000) | open |
| USB stick at power-on (ADR 0130, no `.sig`): a SoundTap `Update.stu` installs and boots the other slot; Bose's `Update.stu` for this model goes back to Bose, bootloaders included, and Bose's software starts; a file for another model, or one with a broken CRC, writes nothing and the old slot boots (`soundtap.recovery=-8` or `-74`); record the time from power-on to the new slot (ADR 0009) | open: no stick run yet (remote-triggered) |
| Back to Bose through `/api/firmware` in the USB stick's order (ADR 0009, *The way back to Bose through `/api/firmware`*): Bose's file for this model with the stock confirmation and the press; soundtapd's log shows the kernel read back, then the `fw_setenv` that selects the new slot, then the 8 KiB copy (`nandwrite` to `mtd5`, `flash_erase` of `mtd4`+0x1c0000), then Bose's boot chain, then Bose's recipes; before the restart `nanddump` of `mtd5` reads Bose's 8 KiB copy with Bose's recipes and the new slot, `mtd4`+0x1c0000 reads erased, a second upload is refused (409) and the boot confirm writes nothing; after the restart Bose's software starts from the new slot with name, presets and Wi-Fi kept. Then, back on SoundTap, once more with the power pulled right after that `fw_setenv` (before the `mtd5` write): Bose's software starts under SoundTap's boot chain, and the USB stick with Bose's file finishes the way back | open |
| Bluetooth pairing/playback with a nearby phone; Pi range prevented the prior run (scope) | open: rerun on the release candidate, the Bluetooth code changed since that older build. Earlier: pass 2026-11-24, reported: pairing and playback from a phone (pairing with the Pi passed 2026-11-15) |
| install writes the full chain; a second install leaves mtd0-mtd4 identical | open |
| join a hidden network; visible networks still join | open |
| remote's mute shows in SoundTap | open |
| after a soundtapd start, or after the soundbar restarts while in standby, the speaker stays in standby (no wake, no input change); the power key then wakes it into the module's input (run with `SOUNDTAP_LOG_LEVEL=debug`; log: `lpm status source`, no `lpm picked a source`) | open |
| bar's input remembered across a restart; `GET /api/soundbar/lip-sync` gives the same `ms` before and after a soundtapd restart in standby | open: 2026-11-30, SoundTouch 300 (ginger), development build of main reporting 0.1.0-alpha.9 (STU SHA-256 `763545afa2012647300575ca4745b0607feaaade415065bf5c7adace41b96109`): `GET /api/soundbar/lip-sync` gave the same `ms` (40) before and after a soundtapd restart in standby, then was put back to 0. Still to do: the input across a restart, the release candidate. |
| bar answers ping, follows volume, speakers read | open: rerun on the release candidate, the soundbar link code changed since. Earlier: 2026-11-15: volume 3 and 19 read back, bass module paired and connected |
| speaker scripts under `/opt/soundtap/` log their errors to `/tmp/soundtap.log`: `bt.sh` and `bt-ctl.sh` (`[bt]` lines); on production, `lan-allow.sh` (`[firewall]` lines); on alpha, `ssh.sh` (`[soundtap] ssh failed`). `lan-allow.sh` is silent without a firewall ruleset | open |
| Wi-Fi returns within a minute after a router power cut | open |
| A joined speaker whose only saved network goes away (router switched off, the speaker left running): within about 2 minutes the log has `wifi link lost; starting over`, the setup AP opens, and the speaker joins again when the router is back | open |
| Wi-Fi returns within 30 minutes after a router power cut with a phone left on the setup network | open |
| Wi-Fi through soundtapd's manager (ADR 0063, section E): clean provision, wrong password back to the last network, setup AP channel and country, network kept across `kill $(pidof soundtapd)` with the station and with the setup AP, clock synced after the join, region's wl18xx board configuration in `dmesg`; Wi-Fi beside the wired port | open |
| Go media supervisor: bounded backoff after crashes, immediate deliberate restart, no orphan children after soundtapd restart (ADR 0121) | open: 2026-11-30, SoundTouch 300 (ginger), development build of main reporting 0.1.0-alpha.9 (STU SHA-256 `763545afa2012647300575ca4745b0607feaaade415065bf5c7adace41b96109`): librespot, snapserver, shairport-sync and nqptp each came back 3 s after a kill; repeated librespot kills backed off 3, 6, 12, 24 and 48 s; killing soundtapd left no orphan media child and it was back in 3 s; turning AirPlay off and on in the settings stopped and started shairport-sync at once. Still to do: the release candidate. |
| pick the soundbar's HDMI input (no audio needed) | open: rerun on the release candidate, the soundbar link code changed since. Earlier: 2026-11-15: HDMI activated bar source 1, TV source 8 |
| stock's Wi-Fi carried over by decrypting its profile | open |
| `GET /api/debug?download=1` ZIP includes available install, start, agent, previous-boot and BCO logs | open: rerun on the release candidate, its code changed since. Earlier: pass 2026-12-19, 0.1.0-alpha.36 sha256:acd19194, paired client: the agent log, install log, start log, three previous boots, the kernel log and the previous boot's ramoops record; BCO does not apply |
| current candidate with kernel/ffmpeg and dependency fixes from the dependency updates boots and plays | open: 2026-11-30, SoundTouch 300 (ginger), development build of main reporting 0.1.0-alpha.9 (STU SHA-256 `763545afa2012647300575ca4745b0607feaaade415065bf5c7adace41b96109`): installed, booted and confirmed; preset 1 reported `PLAY_STATE` for 70 s at volume 3 with no underrun, and was heard. Found in this run (bug, fix in progress): in standby the speaker woke by itself and played TuneIn for about 90 s, until a soundtapd restart. The wake came when the processor's first status after the start followed a source pick. Still to do: the release candidate. |
| probe upload `POST /api/firmware` (without `?install=1`, no button press) does not hold the install lock | open: rerun on the release candidate, its code changed since. Earlier: pass 2026-12-19, 0.1.0-alpha.36 sha256:acd19194: with the release's `.stu` held open as a probe upload for 60 s, `POST /api/reboot` with `{"confirm":false}` from a paired client was answered `confirm must be true`, not busy |
| a new slot confirms with the router switched off: the boot confirm checks no network (ADR 0010) | open |
| ROM-USB restore of the release's boot chain (`recovery/scripts/rom-usb-restore.py`, [recovery tools](install-records.md#repairing-the-boot-chain-over-rom-usb)): ROM USB enumerated | open: rerun on the Wireless Link with the release's recovery bundle, the ROM-USB loader and the recovery tool changed since; that run counts for the ST300 by decision of 2026-12-02. Earlier: pass 2026-12-04 on the Wireless Link, counted for this model (no run of its own); the bar's ROM enumerated 2026-11-16 |
| hold confirmation with the remote, five times in a row: remote key 1 down before `GET /api/debug` is sent and held about 3 s confirms every time with producer 2 in the log and no `button store: nothing storable`; the web page asks for a key on the remote while it waits | open |
| snapserver restarted (`kill $(pidof snapserver)`) 10 times while a leader leads a follower: the log shows no `snapclient` exit with `signal: segmentation fault` or `signal: aborted`, and the follower plays again after each restart | open |
| Init boots the mainline kernel only (no stock-kernel branch): the speaker boots to the confirm, the init log (`/tmp/soundtap.log`) has no missing-variable stop under `set -u`, and the audio path and Wi-Fi come up, volume at most 3, standby afterwards | open: rerun on the release candidate, its code changed since. Earlier: pass 2026-12-19, 0.1.0-alpha.36 sha256:acd19194: booted to the confirm after an update and after reboots, no missing-variable stop in the init log, Wi-Fi and the audio path up (TuneIn played at volume 0), standby afterwards |


### Previews

The boards of [ADR 0133](../decisions/0133-more-soundtouch-models-from-stock.md), worked out from
the stock packages. Nothing has run on any of them, so every cell is open. They are not release
models: the release checklist and the counts above leave them out, and a pass here makes a
preview a candidate for support, not a release. Each row needs that board's own owner and
recovery plan under [the contract](../../CONTRIBUTING.md#the-contract); one preview proves nothing
about another, nor about the model it runs as. The Lifestyle 600/650 module (`bardeen`) is refused
by the installers: its column stays read-only until a way back exists. The installers also refuse
an SM2 Lifestyle adapter (`lisa2`), which they cannot tell apart from it.

| Prove on the board | Portable (`taigan`) | SA-5 (`burns`) | SoundTouch adapter (`lisa`, `lisa2`) | Series III (`spotty3`, `mojo3`) | Lifestyle 600/650 module (`bardeen`) |
|---|---|---|---|---|---|
| Read only, under stock: the variant SoundTap's U-Boot would pick (`variant_raw` on the SCM, the name at 0x170 of `NAND.Manufacturing-Data` on the SM2) | open | open | open | open | open |
| A full per-partition NAND backup with OOB and the ROM-USB route checked with `rom-usb-restore.py --dry-run`, before any write | open | open | open | open | open: no ROM-USB route known |
| Install from stock (update feed), with the actual bootloader write set shown first | open | open | open | open | not offered |
| U-Boot loads the board's own tree and Linux runs `/init` | open | open | open | open | not offered |
| Recovery gesture at power-on with a stick (ADR 0130, no `.sig`): a SoundTap `Update.stu` installs and boots the other slot; a file for another board, or one with a broken CRC, writes nothing | open: Volume Down + Preset 4 | open: the one button | open: the one button | open: Volume Down + Preset 4 | none: no gesture in stock or SoundTap |
| Back to Bose (`/api/firmware`, unsigned Bose STU) and back through the update feed | open | open | open | open | not offered |
| Audio at the agreed volume, the codec script copied from the speaker | open | open | open: through the host | open | not offered |
| Keypad, lamps and display as mapped from stock | open | open | open | open: panel, Wi-Fi lamp | not offered |
| Wired Ethernet takes a lease, where the board has a port | unknown: not mapped | open | open: rear port (`lisa2`); unknown: not mapped (`lisa`) | open: rear port | not offered |
| Board-specific: the gauge reads, the charger polarity, charging by stock's rules, standby after 20 idle minutes on battery; SHIP only on stock's three conditions | open | n/a | n/a | n/a | n/a |
| Board-specific: the amplifier controller's state and faults read, writes only at 0x06 and 0x11 | n/a | open | n/a | n/a | n/a |
| Board-specific: the Bose link master selects the adapter, hands the volume over and takes the host remote's keys | n/a | n/a | open | n/a | n/a |

### Prohibited and historical checks

| Model | Outcome |
| --- | --- |
| ST300 | ADAPTiQ start is prohibited on the bench bar. Keep offline coverage; do not schedule a speaker run. |
| ST300 | Preview installation has a later tracker summary. Historical report only; exact candidate approval remains separate. |

## Audio start order on a speaker

A pop at a source start is read from the order of a few log lines in `/tmp/soundtap.log`,
not by ear: `source switch` (with `held=true` for a multiroom follower), `amp power`,
`amp mute`, `multiroom follower in sync` and `source sound reaches the DAC`. With
`SOUNDTAP_LOG_LEVEL=debug` each codec DSP volume write adds a `codec volume` line. A follower
joining from a playing source shows `source switch held=true` and no `amp mute` line at
all. From standby, `amp power on=true` comes first and `amp mute muted=false` at least 3 s
later. Either way the follower's `source sound reaches the DAC` comes after
`multiroom follower in sync`.

From mute, `amp mute muted=false` follows `source sound reaches the DAC` by about 300 ms of
sound without an ALSA underrun: an `underrun!!!` line from aplay right after
`amp mute muted=false` is a pop. An install first puts a playing speaker in standby, so the
log shows `source switch source=STANDBY` and `amp mute muted=true` before the install's
first flash line. Passed on the ST20 on 2026-11-22 (dev STU sha256 f0d64cca): a preset
from standby, by ear.

A start from standby comes back at no less than the wake floor, stock's `thresholdLow`: 10 on
the ST10, ST20 and WLA, none on the ST300, so an ST300 left at 0 or muted wakes at 0 or muted.
A speaker left at 3 reads 10 in `GET /api/volume` right after a preset, AUX or DLNA start,
by design. To test at a lower volume, `POST /api/volume` right after the start; it lands
within about 0.5 s. A follower that joins a group reads the floor and muted at first, then
the leader's volume at the next read; it is silent while muted.

On 2026-11-30, SoundTouch 10, 0.1.0-alpha.9, a preset started after volume 3 was set read 10 after three seconds while playing, consistent with this documented wake floor. A later run read volume 3 muted, then after power on read 10 muted; setting volume 3 returned it to 3 unmuted.

After 0.1.0-alpha.18, as on stock, a volume write lifts the mute only when it raises the level; the same or a lower level is kept for the unmute and the speaker stays muted. To prepare a silent test, set the volume first and mute after it, or mute and then set the same or a lower level: both leave the speaker muted at that level, and a muted wake keeps it there. A reboot still clears the mute, as on stock.

## Report back

For each item record pass/fail, artifact SHA-256, the support archive with its previous-boot
console (the serial log) and failure details; `tools/release/hardware_report.py` turns them into
the model's report ([RELEASING.md](../../RELEASING.md#writing-the-reports)). Any failed item
blocks production release.

The report records evidence after a session; it never grants permission to perform a hardware
action.

A release candidate is a production image and has no SSH
([ADR 0119](../decisions/0119-no-ssh-in-production.md)). Rows that read the speaker over SSH need
the alpha build of the same commit; never approve or publish that alpha artifact. The scripts
in `tools/hil/` run on the production candidate itself, through the HTTP API, and prompt for
the key held on the speaker that each install and reboot needs; the
[install gate's layer 3](../contributors/testing/install-gate.md#layer-3-hardware-in-the-loop-by-hand) says
what an owner runs for each step. Only `rollback-check.sh`'s watchdog route (soundtapd
frozen) needs the alpha build.
