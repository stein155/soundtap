# Install records

The dated runs, per-route notes and developer recovery tools behind the
[install guide](../owners/install.md). Owners follow the guide; this page says what has run on which
speaker, with which build and when. A record here is a historical report, not approval of a
later candidate: release approval is the per-model [hardware checklist](hardware-test.md).

## Contents

1. [Install records per model](#install-records-per-model)
2. [Route notes](#route-notes)
3. [SoundTouch 300](#soundtouch-300)
4. [Going back to Bose](#going-back-to-bose)
5. [Developer recovery tools](#developer-recovery-tools)

## Install records per model

Back to the guide: [Before you start](../owners/install.md#before-you-start).

Older Bose software works too: the oldest tested is 20.0.6 (Wireless Link adapter) and 22.0.3 (SoundTouch 10). You do not have to update to 27.0.6 first.

| Model | Update server | Upload to port 17008 |
| --- | --- | --- |
| **SoundTouch 20** | 2026-11-11, Bose 27.0.6 → SoundTap: API answered after 336 s; its BCO app was then replaced and Wi-Fi/Ethernet returned. No audio test. 2026-11-14, again from 27.0.6: after 534 s, Wi-Fi taken over from Bose's software | 2026-10-17: installed from Bose's software 27.0.6 over its setup network (`Bose SoundTouch Wi-Fi Network`, upload to `192.168.1.1:17008`, HTTP 200 after 196 s), then booted SoundTap with its own bootloaders |
| **Wireless Link adapter** | 2026-11-06: installed from Bose's software 27.0.6, also from GitHub over HTTPS. 2026-11-11: again, started from the browser installer in Chrome, and with the Wi-Fi taken over from Bose's software. 2026-11-14, from Bose's software 20.0.6: Wi-Fi taken over. 2026-11-17: put back on Bose's 27.0.6 from SoundTap's firmware page (up in 50 s), then back to SoundTap through the update feed in 233 s, with its name, presets, volume and Wi-Fi kept | 2026-10-23: installed from Bose's software 27.0.6 over its setup network (`Bose ST WLA (…)`, upload to `192.0.2.1:17008`, HTTP 200 after 202 s), then rebooted into SoundTap by itself 46 s later with its settings intact |
| **SoundTouch 10** | 2026-11-12, from Bose's software 27.0.6: SoundTap answered after 262 s, Wi-Fi taken over from Bose's profile. 2026-11-14, from Bose's software 22.0.3: after 259 s, Wi-Fi taken over. 2026-11-17, back to Bose 27.0.6 through the Updates page (unsigned Bose package) and returned through the feed: after 336 s, name, presets, volume and Wi-Fi kept | 2026-10-23: installed from Bose's software 27.0.6 over its setup network (`Bose ST 10 (…)`, upload to `192.0.2.1:17008`, HTTP 200 after 211 s), then rebooted into SoundTap by itself 44 s later with its settings intact |
| **SoundTouch 300** | 2026-11-15: installed from Bose's software, started from the browser installer, with the Wi-Fi taken over from Bose's software; the same day back to Bose through the Updates page and returned through the feed ([checklist](hardware-test.md#release-checklist-per-model)) | 2026-11-06, one bar: see [SoundTouch 300](#soundtouch-300) |

## Route notes

Back to the guide: [the three routes](../owners/install.md#route-1-the-installer).

- **Update server.** Recorded first installs took about four to six minutes to reach
  SoundTap. The ST20 then replaces its BCO network app and restarts again. The update server
  starts answering with the first public release. It has so far been proven on ST10, ST20,
  Wireless Link and ST300 with test feeds.
- **Packages.** The first stable release (`v1.0.0`) is still going through its per-model
  hardware gates, including the ST300. Until it is out, packages are development candidates
  for testers.
- **Upload to port 17008.** A first request has sometimes returned HTTP 500. This can also
  indicate a real failure: wait for any ongoing install to finish before retrying; do not
  submit another package while the speaker is still writing or restarting. A cold start has
  recovered a known stall on the first restart after an install, but elapsed time alone does
  not establish that writes have finished. If it has not returned after ten minutes and you
  cannot tell whether it is still installing, keep it powered and use the support route.
- **The same over USB.** On the SoundTouch 10 the exact micro-USB service connector is still
  being confirmed. The route has not been tested on Windows yet; reports are welcome.
- **USB stick.** SoundTouch 20: the SoundTap file and the way back to Bose both passed
  (2026-12-14, on 0.1.0-alpha.32's U-Boot). SoundTouch 10: the SoundTap file installed (2026-11-28,
  alpha.7) and the way back to Bose passed on 2026-12-04, on a development build of alpha.13 with
  the environment allow-list fix (before it, Bose's file was refused: by the board table, then
  by an environment too large for Bose's bootloader), and again on 2026-12-18 from
  0.1.0-alpha.35, on the current U-Boot.
  SoundTouch 300: the SoundTap file passed on 2026-12-31 (1.0.0), started from the remote; Bose's
  file has no run on a bar. Wireless Link: no stick route
  (dropped 2026-12-01); it recovers over ROM USB. See [USB stick runs](#usb-stick-runs). Bose's
  own stick gesture does not install SoundTap: Bose's bootloader takes only Bose's own file.
- **ROM-USB recovery tool.** Proven on the Wireless Link: `detect`, `backup` of all 13
  partitions and `verify` (2026-12-03), and the repair of the boot chain, a restore of a partition,
  a `.stu` install and a rescue to a backup (2026-12-04). By the owner's decision of 2026-12-02 a
  step that works on the Wireless Link counts for the ST10, ST20 and ST300 as well; the ST20
  additionally needs its BUSY pad held to reach ROM USB mode. See
  [Developer recovery tools](#developer-recovery-tools).
- **Wi-Fi takeover.** A first install attempts to take over the saved Wi-Fi. Historical runs
  on [ST10, ST20 and Wireless Link](hardware-test.md#open-hardware-checks) recorded this
  working; they are not a guarantee for every firmware version or network. ST10/WLA can import
  WPA or open profiles. The ST20's own BCO station has joined WPA2, WPA/WPA2 mixed, WPA (TKIP),
  WPA2 with TKIP, PMF-required and WEP networks on 2.4 GHz, saved through the API; a
  hidden network and an open one have no verdict there (WPA3 is not offered, by the owner's decision of 2026-12-01), and the kinds of network of
  [ADR 0136](../decisions/0136-every-network-stock-joined-and-wpa3.md) have not run on the other
  models ([Wi-Fi security runs](#wi-fi-security-runs)). The setup
  network is proven on the SoundTouch 10, 20 and Wireless Link (see the table above). The
  SoundTouch 20's restart onto your Wi-Fi was seen on 2026-11-14 after an install from Bose's
  software 27.0.6.
- **Updates and rollback.** After an update the new version has to run for a minute and then
  answer its local API check before the speaker confirms it. This does not test audio or
  Wi-Fi. If the boot remains unconfirmed, the speaker returns to the previous one after four
  unconfirmed restarts, so up to three power cuts during those first minutes do not undo a
  good update (proven on the SoundTouch 10, 20 and Wireless Link with the earlier limit of
  three restarts; four is not proven on a speaker yet, nor the SoundTouch 300 at all;
  [evidence](hardware-test.md#release-checklist-per-model)).
  Developer runs behind the design of [ADR 0010](../decisions/0010-ab-slots-boot-confirm-rollback.md):
  - Wireless Link, 2026-10-08, with the limit then in force (3): the environment was set to a broken
    `bootcmd` (Ping kernel with `init=/bin/false`, `panic=10`), `altbootcmd=run nand_boot;`,
    `bootlimit=3`, SCRATCH2 cleared. Three broken boots followed; the fourth ran `altbootcmd` and
    came up with `init=/init` after 105 s, SCRATCH2 reading `0x040001B0` (count 4). soundtapd,
    hot-swapped in, logged "booted by fallback; selecting the running slot" and "boot confirmed"
    about 60 s after its start, cleared SCRATCH2 and armed `altbootcmd=run nand_boot2;` with
    `bootlimit=3` for the other slot. The environment was then restored byte for byte from the
    backup taken before the test.
  - Wireless Link, 2026-10-27: a cold reset or power cut clears RTC SCRATCH2, so U-Boot's RTC
    boot count alone starts over after each one.
  - Offline: Debian's libubootenv 0.3.5 against a copy of the WLA factory dump; a script set and
    deleted as intended, and a broken CRC made both tools exit 243 with the file untouched.
- **Buttons.** Browser pairing and its old Preset 6 chord have been removed.

### Wireless Link runs, 2026-11-28

A Wireless Link, on a development build of SoundTap main of 2026-11-28 (with SSH,
reporting 0.1.0-alpha.9, no SHA-256 recorded; U-Boot `1128c502`), tested from a test computer.
Release approval stays with the [hardware checklist](hardware-test.md#open-hardware-checks).

- **Users and capabilities (ADR 0066).** soundtapd ran as `soundtapd` (uid 107) with `CapEff`,
  `CapPrm` and `CapBnd` `00000000000034e0` and `CapAmb` 0; snapserver, librespot and
  shairport-sync ran as their own users with `CapEff` 0, nqptp with `CAP_NET_BIND_SERVICE` only;
  every `soundtap-root` request logged `exit=0`. Still root: bluetoothd, bluealsa, `bt.sh`,
  dropbear (development build), syslogd and a getty shell on `ttyS3`; soundtapd also had `CapInh`
  `34e0`.
- **Warm reboots.** Ten `reboot`s over SSH, each after `boot.confirmed`: all ten came back on the
  same slot and confirmed. Eight logged U-Boot boot count 1 (health after about 34 s, confirmed
  after about 86 s); two logged boot count 2 (health after about 132 s, confirmed after about
  183 s), with no kernel console from the first attempt. The cause is open.
- **Supervisor (ADR 0121).** A killed librespot, snapserver, shairport-sync or nqptp came back
  after 3 s; repeated kills backed off 6, 12, 24, 47 and 59 s. After `kill $(pidof soundtapd)` no
  media child was left, everything was back in 4 s and `wlan0` kept its address with no
  reassociation. The kernel logged `watchdog: watchdog0: watchdog did not stop!` at the kill.
- **Wi-Fi (ADR 0136).** Each profile saved with `POST /api/wifi` on a test access point; a pass
  is a DHCP lease, then 5 minutes of ping and `GET /api/info` every 10 s with no failure.

  | Network | Lease after | Speaker reported |
  |---|---|---|
  | WPA2-PSK CCMP | 19 s | CCMP, WPA2-PSK |
  | WEP-40 ASCII, open system and shared key | 10 s | WEP-40 |
  | WEP-104 hex, shared key only (`auth_algs=2`) | 12 s | WEP-104 |

  Saved as WPA2 after WEP-104 on a clean access point: a lease after 11 s, then 5 minutes with no
  disconnect. With only an open network of a saved WEP network's name in range, the speaker did
  not associate and stayed on the home network. With the test network gone right after a save, it
  went back to its saved home network within about 10 s. After the first join the clock was
  0.4 s from the test computer's.

### Wireless Link runs, 2026-11-29

A Wireless Link, on the signed draft of 0.1.0-alpha.9 (sha256
`1af06ac5397c267db1f83f75c01091dc1cf273188b871df6a1666080e06588bf`), tested from a test computer.
Release approval stays with the [hardware checklist](hardware-test.md#open-hardware-checks).

- **Install.** Over a development build, with
  [`install-candidate.sh`](../../tools/hil/install-candidate.sh): the signed package through
  `POST /api/firmware?install=1` with the SSH device token, then `POST /api/reboot`. PONG to
  PING, back after 38 s, boot confirmed, U-Boot boot count 1, the SPL and U-Boot hashes
  unchanged.
- **No shell afterwards.** The draft is a production image: port 22 did not answer and no client
  was paired, so the rows that need a shell or a button press were not run.
- **Sound.** Line out only, muted before the start from standby (which read the wake floor, 10)
  and then set to volume 3. Nobody listened: playback results are what the HTTP API reported.
  The two notification clips played at volume 10 although 3 was asked: `/api/speaker/notify`
  raises a lower volume to 10.
- **Paired client, 2026-11-30.** One press on a speaker button answered `POST /api/pair` in the
  first 60 s window; the paired client then read the support bundle and passed the press gate on
  `POST /api/reboot` (sent with `confirm` false, so nothing restarted).

### Wireless Link runs, 2026-11-30

The same speaker, tested from a test computer with the paired client.

- **Signed draft first.** Before the install below, on the draft of the 2026-11-29 runs: a
  notification for a URL answering 404 got HTTP 502 and the speaker stayed in standby at volume 3;
  the support bundle failed the MAC check (below).
- **Install.** A development build of main (0.1.0-alpha.9, sha256
  `763545afa2012647300575ca4745b0607feaaade415065bf5c7adace41b96109`, SSH open) through
  `POST /api/firmware?install=1` with the paired client and no press, then `POST /api/reboot`.
  PING to PONG, boot confirmed, U-Boot boot count 1, the SPL and U-Boot hashes unchanged, one
  saved Wi-Fi network, volume 3.
- **Support bundle: fail.** No MAC address is written out, but the speaker's own can be read from
  its IPv6 link-local (EUI-64) address in Avahi's log lines, in the ZIP and the text snapshot.
- **Bluetooth: fail.** bluealsa exited at every boot with `Couldn't acquire D-Bus name`, on this
  build and in the boot logs of the signed draft: the image installed no D-Bus policy for the
  `bluealsa` user. With the repository's `bluealsa-user.conf` on a RAM overlay, one start of
  bluealsa owned `org.bluealsa`; a reboot removed the overlay. No phone streamed.
- **Pass:** one watchdog arming line and one U-Boot boot count in the live boot log; no mDNS NSS
  warning, the speaker answered an mDNS browse for `_soundtap._tcp` and listed the three other
  speakers (their own lists were not read); a notification for a URL answering 404 got HTTP 502
  with the volume unchanged. No sound was played.
- **Spotify disconnect: fail.** With no Spotify login stored, `POST /api/spotify/disconnect`
  answered 500: soundtapd may not remove the login in `/mnt/nv/spotify/system`, which belongs to
  the `spotify` user with mode 0700.

### Wireless Link evening runs, 2026-11-30

The same speaker, later that evening, tested from a test computer with the paired client. The test
computer ran ReadyMedia, Music Assistant and, for the Wi-Fi checks, a test access point on its own
radio. No other speaker played, and no loudspeaker was attached to the Wireless Link.

- **Install.** A later development build of main, reporting 0.1.0-alpha.9 (sha256
  `1f2b8bb66eb5a37b17e68919b1b120ffec7443f1e06671729a0d494d5d3584a6`, SSH open), installed through
  `POST /api/firmware?install=1` with the paired client and no press. PONG to PING, confirmed
  about 108 s after the reboot at U-Boot count 1. The SPL and U-Boot hashes were unchanged, and
  one Wi-Fi network was saved. Each boot log had one watchdog arming line of each kind, no
  context-canceled warning and no mDNS NSS warning. bluealsa ran as `bluealsa` and owned
  `org.bluealsa`.
- **20 warm reboots.** Each `POST /api/reboot` came back at U-Boot count 1 with reset
  cause cold and no warning. Health answered after 58-59 s and the boot confirmed after
  107-109 s. `/sys/kernel/reboot/mode` read `cold` once, not before each reboot.
- **USB: pass.** With the port powered, the test computer saw the gadget. The console streamed and
  `GET /api/info` answered over RNDIS.
- **Bluetooth.** The test computer was used as a phone; the iPhone's pairing was left alone. The web
  interface showed the findable hint while the window was open and dropped it when the window
  closed. Outside the window the speaker was connectable by address and not found by a scan.
  Bluetooth selection gated the test computer's stream. Volume had no verdict: the test computer
  offers no absolute volume. Found: the test computer paired with `bonded=false`, and at the next
  disconnect the speaker marked it not paired, so `/api/bluetooth` no longer lists it and it cannot
  be forgotten there. It stayed trusted, however, and connected again after the window had closed.
- **Media: pass,** apart from the position of a queue's first track. A ReadyMedia folder of five
  60 s WAV files played as a queue with no underrun, and an empty folder browsed as `[]`. The
  first track's position read 60000 of 60000 ms from its start; the other tracks' positions
  were right. Music Assistant 2.6.3, which streams classic AirPlay (RAOP): pause, resume and the time bar worked; an AirPlay 2 sender is still to do. A
  notification for a URL answering 404 got HTTP 502 in standby and while playing, with the
  volume unchanged.
- **Wi-Fi on the test computer's access point.**
  - A wrong password went back to the home network after 100 s.
  - WPA2 on channel 13 joined in 16 s, and `/api/info` gave the new address on its first answer.
  - A hidden network joined in 16 s.
  - A network that requires PMF was refused (`pmf_required`) and the speaker went back home.
  - A WEP profile did not join the open twin.
  - WEP-40 (`key_mgmt=NONE`, `group_cipher=WEP-40`) and WEP-104 with shared key each gave a
    lease and answered mDNS.
  - With the home network forgotten and the access point down for 60 s, the speaker never went
    back home. It answered 20 s after the access point came back.
- **Read-ahead: fail.** Dropping TuneIn's traffic for 8 s showed buffering after 3 s. The
  read-ahead held only the station's first burst.
- **Boot confirm without network: pass.** A second install of the same file was followed by a
  reboot with the access point taken down. The new slot confirmed without a network. The setup
  AP opened as an open network on channel 11 with country GB, not the household's NL. The
  saved network was tried again about every minute. When the access point returned, the
  speaker joined and synced its clock.
- **Support bundle: fail.** The speaker's IPv6 link-local (EUI-64) address is still in Avahi's
  log lines.

### Wi-Fi security runs

A SoundTouch 20, on SoundTap main of 2026-11-27/28, between 0.1.0-alpha.7 and
alpha.8 (a development build, no SHA-256 recorded). Release approval stays with the
[hardware checklist](hardware-test.md#open-hardware-checks), whose ST20 rows keep what these runs did not
check.

- **Setup network, 2026-11-27.** After alpha.7's setup-AP fixes (beacon timing, RTS/CTS, QoS
  data), a phone joined `SoundTap-ST20-…` and got an address. Saving the home network through
  the setup page from the phone was not recorded.
- **Security matrix, 2026-11-27/28.** A test computer as test access point on 2.4 GHz; each profile
  saved with `POST /api/wifi`. A pass is a DHCP lease, then after 5 minutes a ping and an answer to
  `GET /api/info` on the test network, with no disconnect.

  | Network | Result |
  |---|---|
  | WPA2-PSK, CCMP | pass (lease 16 s after the save) |
  | WPA/WPA2 mixed, TKIP and CCMP | pass |
  | WPA-PSK (WPA1), TKIP | pass |
  | WPA2-PSK, TKIP only | pass |
  | WPA2-PSK and PSK-SHA256, PMF required | pass |
  | WPA2-PSK, PMF optional | probably a pass: on the test network after 5 minutes, ping and the API answered; the lease was not logged |
  | WPA2-PSK, channel 13 | pass |
  | WEP, open system | pass |
  | WEP, shared key | pass |
  | WPA3-SAE only; SAE transition | not offered since: no WPA3, by the owner's decision of 2026-12-01 (the run had no verdict: the test computer's brcmfmac access point could not offer SAE properly) |
  | Hidden SSID | no verdict: the access point failed to start once, then no lease; which side failed is unclear |

- **Found in that run and fixed on main since** (in 0.1.0-alpha.8; not yet run again on
  a speaker): a saved WEP profile joined an open access point of the same SSID; the setup network
  opened while another saved network was in range, when the saved access point associated and
  then refused; saving an SSID again as WPA2 after WEP did not take.
- After short outages of the network it had chosen, the ST20 moved to the other saved network and
  stayed there. Noted, not counted as a failure.
- **Throughput, 2026-11-28.** By IP address, ~200 kB files came down at 0.85-1.3 MB/s, in line with
  [2026-10-22's 16 MB in 10-16 s](st20/bco-network-card.md#throughput-with-the-cipher-engine). An
  earlier apparent 40 kB/s was a 5 s wait for an mDNS AAAA answer on a Mac, fixed since (the
  speaker keeps its IPv6 link-local address).

## SoundTouch 300

Back to the guide: [SoundTouch 300](../owners/install.md#soundtouch-300).

The SoundTouch 300 takes the same package as the other three and installs the same way, from
Bose's software through the browser installer (2026-11-15). It is supported like them; what has
run on it:

- Recorded on the bar: the install, the way back to Bose and again to SoundTap, updates over
  the web UI, radio, Spotify, TV input, volume/mute, Wi-Fi lamp and presets, tone from the app,
  picking HDMI or TV from the app, playing as a DLNA renderer, multiroom follower and
  Bluetooth (2026-11-17), and by report ADAPTiQ (2026-11-20) and AirPlay
  (2026-11-22). Multiroom leader and rollback still need recorded runs.
- After the install the bar takes over the Wi-Fi Bose's software was on (2026-11-15).
- The soundbar processor link ([ADR 0109](../decisions/0109-st300-soundbar-processor-link.md)): a
  capture of stock on 2026-11-06 recorded the processor's health requests every 5 s (capture
  summary only). An earlier one-second estimate was never verified.
- The rear Ethernet: on 2026-11-16 `eth0` took a DHCP lease and carried traffic on the bar, and
  soundtapd sent the processor net 4. The lamp going off and the return to Wi-Fi after pulling
  the cable are not yet recorded.
- The TV input's return ([ADR 0116](../decisions/0116-st300-tv-input-share.md)): measured on the bar
  on 2026-11-08, with no processor opcode sent, McASP0's serializer 0 (AXR0) received I2S from
  the processor on its own bit and frame clocks while the bar was awake: two 32-bit slots,
  left-aligned samples, 44100 Hz (44239 frames/s against the speaker's uptime over 15 s),
  carrying the TV's audio at full scale and zeros when the TV was quiet.
- SoundTap's own bootloader replaces Bose's, as on the other models. Its unconfirmed-boot
  counter selects the other slot after the boot limit is exceeded (ADR 0010). This is an
  implemented fallback, not a recorded ST300 recovery pass. The other slot's contents and
  shared bootloaders determine what can boot; do not assume it will return to Bose.
- If the bar does not return, keep it powered while installation or automatic fallback may
  still be in progress. Open an
  [install or recovery issue](https://github.com/stein155/soundtap/issues/new?template=install.yml)
  with the last response and elapsed time before attempting another recovery route.

## Going back to Bose

Back to the guide: [Going back to Bose](../owners/install.md#going-back-to-bose).

- **From running SoundTap:** `POST /api/firmware?install=1` accepts a model-compatible original
  Bose `Update.stu` on ST10, ST20, Wireless Link and ST300. It writes the inactive kernel/rootfs
  and restores the **shared** SPL/U-Boot when different. Bootloaders are outside the two slots;
  a previous rootfs does not protect a failed bootloader restore. Returns are recorded on the
  WLA and ST10 (2026-11-17), ST20 (2026-11-11) and ST300 (2026-11-15)
  ([checklist](hardware-test.md#release-checklist-per-model)); they do not approve another
  candidate.
  On the Updates page: choose Bose's `Update.stu` on its own (no `.sig`), confirm the return to
  Bose and press a button on the speaker. From the command line this is
  `X-SoundTap-Confirm: stock` without `X-SoundTap-Signature`; the confirmation value `install` is
  refused for Bose's firmware ([ADR 0048](../decisions/0048-signed-updates.md)). A file that
  contains any SoundTap module is refused before anything is written. This is not a complete
  factory NAND restore.
- **ST20 additionally:** the return writes only the SCM, the main processor. The network
  processor (BCO) keeps SoundTap's app: `/api/firmware` does not flash BCO payloads. Bose's
  software then puts its own BCO app back when it finds SoundTap's (as
  [ADR 0130](../decisions/0130-usb-stick-recovery.md) and
  [ADR 0048](../decisions/0048-signed-updates.md) record). A round trip of 1.0.0 on 2026-12-30
  showed it: Bose 27.0.6 was back on the network about 12 minutes after its restart, with its
  name, presets and Wi-Fi kept. The round trip of 2026-11-11 (to Bose and back through
  the update feed) does not show it either way.
  Restoring Bose's BCO app by hand is a development step with the `bcoflash` tool; see
  [Developer recovery tools](#developer-recovery-tools).
- **ST300 additionally:** the installer accepts the stock package but skips its soundbar
  processor and bass-link payloads (an offline installer test covers that), so the processor
  keeps the firmware it has. The round trip ran on one bar (2026-11-15). Do not
  treat it as a full soundbar factory restore.
- **When SoundTap does not start but its SPL/U-Boot still work:** SoundTap's bootloader has a
  USB-stick route (ADR 0130). Put an `Update.stu` (a SoundTap release, or Bose's file for that
  model; no `.sig`) on a FAT32 USB stick, plug it into the micro-B port through an OTG adapter,
  and hold **Volume Down + Preset 4** (ST10, ST20) while powering on (the Wireless Link has no
  stick route: it goes back with `soundtap-recovery` over ROM USB). A SoundTap package's `soundtap-rootfs`, with its `/boot` files, goes into the
  other slot and is selected after verification; SPL and U-Boot stay as they are. Bose's file
  for the model goes back to Bose, its bootloaders included. What has run is under
  [USB stick runs](#usb-stick-runs); prove the route on the exact model and candidate before
  relying on it. ST300's remote-triggered path passed with the SoundTap file on 2026-12-31. Stock ST10/ST20 USB recovery is a
  different implementation that takes only Bose's own file, so it does not install SoundTap;
  stock Wireless Link has no USB-stick update gesture.
- **Slot limits:** a normal update preserves the running kernel/rootfs, but bootloaders and
  environment are shared. After another update both slots may hold SoundTap. A/B rollback
  alone does not restore the stock boot chain or the ST20's stock BCO app.

Proving each of these from the release candidate is part of the [checks before the first release](hardware-test.md#checks-before-the-first-release).

### USB stick runs

The first runs of ADR 0130's stick route, 2026-11-28. Lamps: a slow blink per MiB read while it
writes, solid when done; refused is three slow blinks (about 3.6 s in all, easy to miss); no
stick, no file, a CRC or read error is ten fast blinks.

- **SoundTouch 10, SoundTap file: installed.** FAT32 stick through an OTG adapter, `/Update.stu` =
  the 0.1.0-alpha.7 package (70,216,976 bytes, SHA-256 `dee3f367…5ff01`), no `.sig`, Volume
  Down + Preset 4 at power-on, on alpha.7's bootloaders. The Wi-Fi lamp blinked slowly for
  minutes, then stayed on; the speaker came up on the other slot (PONG to PING) and confirmed its
  boot. The slot it ran before is read from the logs, not from that boot's command line. The time
  from power-on to the new slot was not measured.
- **SoundTouch 10, Bose's file: refused, nothing written.** `/Update.stu` = Bose's ST10 27.0.6
  package (95,906,856 bytes, SHA-256 `c384719d…64fe96`): `soundtap.recovery=-8`, the old slot
  booted with its bootloaders unchanged. Cause: U-Boot's board table maps the ST10 (rhino) only to
  the stock variant `binky`, while Bose's own ST10 package tags its rootfs `@sm2/rhino` (27.0.1
  and 27.0.6 alike). Bose's WLA/ST20 package (`@sm2/spotty+mojo+binky`), its SCM package and the
  ST300's 27.0.6 package match their rows; the ST300's 27.0.1 package names its host firmware
  `ginger_1.16.7.4378403.bos`, which the table's exact name does not match. Open: let rhino take
  `rhino` as well as `binky`, then run it again with a NAND backup of the board.
- **SoundTouch 10, Bose's file on alpha.12 (2026-12-02): refused, nothing written.** FAT32 stick
  with Bose's ST10 `Update.stu`, Volume Down + Preset 4 at power-on. The Wi-Fi lamp stayed on for
  a while (the package being read and checked), then blinked fast about ten times, and SoundTap
  started again on the slot it ran before. The debug page read `soundtap.recovery=-27`: the
  check before anything of Bose's is written found that the environment, written as the 8 KiB
  copy Bose's U-Boot reads, would not leave the room the selection needs. A stock ST10's own
  entries take 6486 of those 8192 bytes, our boot recipes and selection about 1100 more, and the
  entries our U-Boot sets again at every boot and stores with each save (its board row, version,
  control device tree, extra network addresses, serial number) about 270: within the last
  128 bytes or past them. Fixed by leaving those entries out of that copy, in the stick's U-Boot
  and in the way back from the web interface alike; an offline probe holds an ST10-sized
  environment to at least 256 bytes free beyond that room.
- **SoundTouch 10, Bose's file on alpha.13 (2026-12-03): refused again with -27, nothing
  written.** Same stick, file and gesture; alpha.13's U-Boot carries the fix above. The speaker's
  environment holds at least 400 bytes more than the stock-plus-SoundTap model, most likely
  entries left by its development history, which every writer carries forward. Fixed by writing
  only the entries Bose's U-Boot and the way back read into that copy (an allow-list instead of
  leaving out a known few), in the stick's U-Boot and the web interface's way back alike; the
  web interface now refuses before it writes anything when that copy would not fit, and the debug
  page reports the copy's size and the largest entries left out. The same leftovers explain an
  ST20 whose stock environment (7662 bytes) holds about 1.2 KB of them: without them it fits,
  as the way back of 2026-11-26 showed. Those ReTouch leftovers, and what other
  development builds left, are now removed at the environment's next write. An offline probe
  holds the copy the way back leaves to each model's stock environment, entry for entry, from the
  NAND backups of the WLA, ST10, ST20 and ST300: only bootcmd differs, naming the slot just
  written. The rerun with the fix is the next entry.
- **SoundTouch 10, Bose's file on a development build of alpha.13 with the allow-list fix
  (2026-12-04): the way back to Bose passed.** Tested with the fix above, the allow-list for the
  copy Bose's U-Boot reads. It went back to Bose by stick again on 2026-12-18, from
  0.1.0-alpha.35 on the current U-Boot.
- **Wireless Link: a boot with both environment copies erased started PONG**, the slot U-Boot's
  built-in boot command tries first, and soundtapd confirmed it (0.1.0-alpha.8 candidate U-Boot
  with the lost-environment fix). The stick route itself was not taken in that run: with a
  SoundTap `Update.stu` on the stick and both buttons held at power-on, the speaker started
  normally and wrote nothing. A run with the stick in through an OTG adapter and both buttons
  held had `soundtap.recovery=-19` on its command line: U-Boot saw the gesture and found no USB
  storage device ([USB on the Wireless Link](wla/README.md#usb)). The Wireless Link has no stick
  route since 2026-12-01 (the owner's decision); it recovers over ROM USB, below.
- **SoundTouch 20 (2026-12-14): the SoundTap file and the way back to Bose both passed.** FAT32
  stick through an OTG adapter, Volume Down + Preset 4 at power-on, on 0.1.0-alpha.32's USB
  recovery. The panel showed USB recovery, Reading, then Checking and Installing with a progress
  bar, then Installed. With Bose's ST20 `Update.stu` on the stick the speaker went back to Bose.
  Both results were confirmed on 2026-12-15.
- **SoundTouch 300 (2026-12-31): the SoundTap file passed.** 1.0.0 (sha256:475d7768), the
  package as `Update.stu` on a stick in the bar's USB port. With the power off, the remote's
  SoundTouch key pressed once, then CC alone held while the power came back: the Wi-Fi lamp
  blinked slowly while it wrote, and the bar answered 3 min 29 s after the power came back, on the
  other slot, with `/api/debug` saying `usb stick at power-on: 0 (installed from the stick)`;
  Wi-Fi, presets and pairings were kept. Two earlier tries with SoundTouch and CC held together
  were not taken as the gesture and started normally. Bose's file, a file for another model and a
  broken CRC have no run on a bar.

## Developer recovery tools

Back to the guide: [Going back to Bose](../owners/install.md#going-back-to-bose).

- **If SPL/U-Boot are damaged:** the gesture cannot run. Development recovery is the board's
  mask ROM over USB with `recovery/scripts/rom-usb-restore.py`, below, and that board's verified
  NAND backup. It is not an owner-ready recovery guarantee for any candidate.
- **ST20 BCO app:** restoring Bose's BCO app by hand is a development step with the `bcoflash`
  tool, before the stock SCM boot. Plan and verify independent SCM access first: replacing SoundTap's
  BCO app removes SoundTap's normal LAN path. See [BCO recovery limits](st20/bco-recovery.md).
- Every write, reset and power cycle follows the rules in [the contract](../../CONTRIBUTING.md#the-contract).

### Backing up over ROM USB

`recovery/soundtap-recovery` (`detect`, `backup`, `verify`; [owner page](../owners/usb-backup.md),
[contributor note](../contributors/recovery-tool.md)) reads the whole NAND with OOB over ROM USB
and writes `mtdN-<name>.oob` files with a manifest, the form the restore script below reads. It
writes nothing to the board. Decision: a Wireless Link run of `detect` and `backup` is the hardware proof for all four models, the ST20 needing the BUSY pad as its extra step to reach ROM USB mode; a run on each other model is not required. On the Wireless Link, 2026-12-03: `detect` named the model and board and found no bad blocks; `backup` read all 13 partitions in five rounds and `verify` passed. Against an earlier `nand-backup-ssh.sh` copy of the same speaker, every partition that had not changed since was identical byte for byte, OOB included, and no page differed in its OOB alone. The speaker booted normally afterwards.

### Repairing the boot chain over ROM USB

`recovery/scripts/rom-usb-restore.py` brings a board up from its mask ROM over USB and writes the
release's boot chain the way the installers do ([ADR 0009](../decisions/0009-mainline-linux-own-bootloaders.md#repairing-a-damaged-boot-chain-over-rom-usb)):
the spare U-Boot in `NAND.U-Boot` blocks 8-13, SPL copies 1, 2, 3 and 0, then the first U-Boot
copy in blocks 0-7. Block 14 (the redundant environment) and `NAND.U-Boot-Env` stay as they
are unless `--erase-env` is given. The release's images come from a built `output/os/images`
(`--images`, checked against its `SHA256SUMS`) or from the release's STU (`--stu`).

```sh
recovery/scripts/rom-usb-restore.py --model st10 --images output/os/images --dry-run
recovery/scripts/rom-usb-restore.py --model wla --stu SoundTap-X.Y.Z.stu \
    --backup ~/nand-backups/wla-binky-20260903 --partition NAND.Kernel-Pong --dry-run
```

- `--dry-run` prints every erase and write with its flash range, the blob and the build it
  would make, and touches nothing; `--json` prints the same plan as JSON.
- `--backup DIR --partition NAME` also restores partitions from this board's own
  `nand-backup-ssh.sh` backup, in place, in sessions of at most 16 MiB. Anything stock comes from
  that backup and nowhere else ([ADR 0049](../decisions/0049-no-stock-bytes.md)). With `--backup-only`
  the release's chain is not written and the backup's own `NAND.SPL*` and `NAND.U-Boot` may go
  back, which together with the other partitions is the way back to the board's own NAND.
- Each session builds a RAM U-Boot bound to its blob (Docker), checks the loader's inputs
  without USB, asks for `write` to be typed, then runs the loader. `--power-cycle CMD` runs
  `CMD off` and `CMD on` around the loader start; without it, power the board on when told.
- The run stops before the first erase when a block it would program is marked bad, and after
  the first block that does not read back. It ends with `RU-complete` and a reset. A run whose
  loader did not see that marker is unconfirmed, not done: read the ranges back
  (`recovery/scripts/rom-usb-read.sh`) before trusting them.
- `rom-usb-read.sh <name> <offset> <length> <new-dir>` reads one range of at most 16 MiB and
  checks it against the CRC the board prints; it never writes NAND. It ran on the Wireless Link,
  and by the owner's decision of 2026-12-02 that counts for the ST10, ST20 and ST300; on the ST20
  hold its R/B# pad at power-on, which the script does not ask for. `ROM_USB_POWER_CYCLE` takes the same command
  as `--power-cycle`, and `ROM_USB_PROTECTED_BACKUP` names a directory, such as the board's
  backup, that it refuses to write into. Its header lists every setting.

The Wireless Link's runs of this script and of `soundtap-recovery` are in the
[hardware checklist](hardware-test.md#open-hardware-checks) (rows "ROM-USB restore of the release's
boot chain" and the `soundtap-recovery` rows, 2026-12-04). By the owner's decision of 2026-12-02 they
count for the other models too, with no run of their own. Bose's software did not start after the
ROM-USB install and rescue of 2026-12-04 and 2026-12-05; it did after a rescue to a stock backup
of the speaker's own and after an install of Bose's `.stu` on 2026-12-15.

#### SoundTouch 10

Its ROM tries USB before NAND (SYSBOOT 01011b, measured 2026-09-19): a plain cable to the micro-B
port, no OTG adapter, and power on ([ST10 notes](st10/usb-recovery-and-rom.md)). The ROM gets
the RAM SPL of the tool's U-Boot build, the WLA's sm2 SPL. No run of its own: by the owner's
decision of 2026-12-02 the Wireless Link's runs of 2026-12-03 and 2026-12-04 count for the ST10.

#### SoundTouch 20

Its ROM boots NAND first; the busy pad held low at power-on sends it to USB
([ST20 ROM-USB recovery](st20/rom-usb-recovery.md#forcing-the-rom-to-usb0)). The ROM gets the
RAM SPL of the tool's U-Boot build, as on the other models, which takes the tool's RAM U-Boot.
No run of its own: by the owner's decision of 2026-12-02 the Wireless Link's runs of 2026-12-03 and
2026-12-04 count for the ST20, which additionally needs its BUSY pad held.

#### Wireless Link adapter

Same straps as the ST10: the ROM takes USB first. The loader and the RAM U-Boot path were
developed on this board ([loader notes](../../recovery/loader/README.md)); the restore
script and `soundtap-recovery` ran on it on 2026-12-03 and 2026-12-04 (backup of all 13 partitions,
verify, boot-chain install, restore of a partition, `.stu` install, rescue to a backup).

#### SoundTouch 300

The ROM enumerated as `AM335x USB` (RNDIS) on 2026-11-16 with a test computer connected to the
micro-USB port. SYSBOOT read `0x0040030B`, matching the Wireless Link. On 2026-11-28 the
owner chose to treat ROM-USB recovery like the Wireless Link and ST10, using the sm2 SPL, and
on 2026-12-02 that a step that works on the Wireless Link counts for the ST300 with no run of its
own. Make that bar's NAND backup before relying on it. Disconnect micro-USB for normal reboots: with it
connected the bar stayed in ROM USB boot until mains power was removed.
