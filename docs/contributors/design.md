# SoundTap technical design

Status: living document, first version 2026-09-30. It describes the system as it is on `main`.
Each architectural choice links to its ADR in [`decisions/`](../decisions/README.md). Change a
choice by updating its ADR (or adding one for a new subject), then update this document
in the same PR.

Everything for contributors starts here. Setup, checks and pull requests are in
[CONTRIBUTING.md](../../CONTRIBUTING.md), with [the contract](../../CONTRIBUTING.md#the-contract):
the rules for touching a speaker. Most of the contract guards the boot chain and the flash, and
most changes never touch either. App and web UI work needs no speaker at all: `make dev` runs a
simulated one ([develop without a speaker](../../CONTRIBUTING.md#develop-without-a-speaker)).
When in doubt, open a draft pull request and ask.

## What to read for your change

| You change… | Read first |
| --- | --- |
| the web UI (`app/frontend/`) | [develop without a speaker](../../CONTRIBUTING.md#develop-without-a-speaker); nothing else |
| a translation | the messages in `app/frontend/src/lib/i18n/messages/`; plain words, as the speaker's own app would say them |
| soundtapd (`app/`) | this document; for files on `/mnt/nv` also [state on the speaker](nv-state.md) |
| the HTTP API | [API stability](../owners/api-stability.md) |
| the OS, kernel or rootfs (`os/`) | [the contract](../../CONTRIBUTING.md#the-contract) and the [hardware test](../hardware/hardware-test.md) |
| the boot chain, flash or updates | the whole contract, ADRs [0009](../decisions/0009-mainline-linux-own-bootloaders.md), [0010](../decisions/0010-ab-slots-boot-confirm-rollback.md) and [0048](../decisions/0048-signed-updates.md) |
| the ST20's network card (`bco/`) | [ADR 0031](../decisions/0031-bco-network-card.md) and [the BCO page](../hardware/st20/bco-network-card.md) |

## Where information belongs

| Question | Maintained in |
| --- | --- |
| How do I set up, run the checks and open a pull request? | [CONTRIBUTING.md](../../CONTRIBUTING.md) |
| What may a contributor do to a speaker? | [the contract](../../CONTRIBUTING.md#the-contract) |
| Which hardware facts must code on a model keep to? | Hardware contracts: [ST10](../hardware/st10/hardware-contract.md), [ST20](../hardware/st20/hardware-contract.md), [infrared](../hardware/st10/remote-control.md#the-infrared-contract), [Wireless Link](../hardware/wla/README.md) |
| What runs now, and why? | this document and the [accepted ADRs](../decisions/README.md); "Bose-free" is [ADR 0049](../decisions/0049-no-stock-bytes.md) |
| How is the Buildroot tree laid out? | [os/README.md](../../os/README.md) |
| What does the speaker keep, and what does soundtapd read from its environment? | [state on `/mnt/nv`](nv-state.md), [environment variables](environment.md) |
| How does stock do it on each model? | [ST10](../hardware/st10/README.md), [ST20](../hardware/st20/README.md), [Wireless Link](../hardware/wla/README.md), [ST300](../hardware/st300/README.md) |
| How does an owner install or restore? | [Install guide](../owners/install.md) |
| What has run on which speaker during install and restore? | [Install records](../hardware/install-records.md) |
| What was read or measured? | Model notes, indexed by the [RE source register](../../os/stock/PROVENANCE.md#reverse-engineering-source-register), under the [evidence rules](evidence.md) |
| Which features have evidence? | [Feature evidence by model](../hardware/hardware-test.md#feature-evidence-by-model), with per-model evidence links or explicit gaps |
| What must a release candidate prove? | [Hardware checklist](../hardware/hardware-test.md) and [release procedure](../../RELEASING.md) |
| Which offline tests cover the code? | [Test map](testing/README.md), [install gate](testing/install-gate.md) |

Update the owning document and link to it from summaries. A checklist is a plan, not a run
record; an ADR's dated observation is a historical report, not approval of later bytes.

## 1. Goal and scope

SoundTap replaces the discontinued Bose SoundTouch software stack with firmware built
from source: bootloader, mainline Linux, drivers, userland, update path and app. Bose-free
has one definition: [ADR 0049](../decisions/0049-no-stock-bytes.md).

| Model | Stock variant | Implemented chain |
|---|---|---|
| SoundTouch 10 (ST10) | `rhino` / sm2 | fully SoundTap incl. SPL/U-Boot |
| Wireless Link Adapter (WLA) | `binky` / sm2 | fully SoundTap incl. SPL/U-Boot |
| SoundTouch 20 (ST20) | `spotty` / scm | fully SoundTap incl. SPL/U-Boot; BCO runs SoundTap's app and WiLD core (its BFL/BSL stay stock) |
| SoundTouch 300 | `ginger` / sm2 | fully SoundTap incl. SPL/U-Boot; the soundbar processor (LPM) keeps its own firmware and drives the bass module, rears and HDMI |

Untested ([ADR 0146](../decisions/0146-untested-models-in-the-ordinary-package.md)), worked out from
the stock packages ([ADR 0133](../decisions/0133-more-soundtouch-models-from-stock.md)) and never run on hardware. The
ordinary package installs on them, after a confirmation of their own, and stays only once the
owner says that sound and network work:

| Model | Stock variant | Runs as |
|---|---|---|
| SoundTouch 30 Series I/II | `mojo` / scm | the ST20 |
| SoundTouch 20/30 Series III | `spotty3`, `mojo3` (stock `spotty`, `mojo`) / sm2 | the ST10, with its panel and rear Ethernet port |

Previews (ADR 0133), worked out the same way and never run either. They have a package of their own,
which the installers offer only after an explicit preview confirmation, and their recovery gestures
are implemented, not proven:

| Model | Stock variant | Runs as |
|---|---|---|
| SoundTouch Portable | `taigan` / scm | the ST20, with its smart battery (`hw/battery`) |
| SoundTouch SA-5 | `burns` / sm2 | the ST10, with its amplifier controller (`hw/stm32amp`) |
| SoundTouch adapter (SA-4, Stereo JC, Wave, CineMate, Lifestyle, VideoWave) | `lisa` / scm, `lisa2` / sm2 | the ST20 or the ST10, master of the Bose link to the host (`abl`); the installers refuse an sm2 Lifestyle, so on a Lifestyle only `lisa` is offered |
| Lifestyle 600/650 module | `bardeen` / sm2 | the ST300; in the code, refused by the installers and the STU installer (no way back) |

What tells the models apart (variant, module type, the modules and boot chain each takes, the
device tree, kernel and codec script each boots) is one table, `os/models.json`
([ADR 0008](../decisions/0008-one-universal-stu.md)); soundtapd's copy is generated from it and
every other copy is tested against it.

This table describes the implementation, not release approval. Per-model observations and
missing runs are in the [compatibility matrix](../owners/compatibility.md); exact-candidate gates are
in the [hardware checklist](../hardware/hardware-test.md).

Out of scope: a HomeKit bridge, a speaker that receives Google Cast (sending to a Cast device
is an output, below) and Sendspin.

The documented HTTP API becomes stable with the first public release, 1.0.0 (originally decided
2026-11-13), under the API-level and deprecation rules of
[ADR 0108](../decisions/0108-http-api-compatibility-for-1-0.md). Alpha builds before that
release could still change it; the promise starts at 1.0.0.

### Stock behaviour is the baseline

Where stock had a feature, SoundTap behaves as stock does, and that needs no ADR
([decision records](../decisions/README.md)). Kept as on stock: bass per model; Wi-Fi sources
attenuated against AUX; holding AUX switches to Bluetooth; Bluetooth selected with nothing paired;
volume keys in a group; volume steps without a glide; start in standby after a power cut; a factory
reset clears user settings and credentials and keeps the speaker's codec calibration and
manufacturing data ([ADR 0012](../decisions/0012-single-dac-writer.md)). Different from stock on
purpose: Snapcast multiroom instead of Bose zones, the ST20 standby clock,
every extra (alarms, sleep timer, notifications, MQTT), optional protected management frames
([ADR 0136](../decisions/0136-every-network-stock-joined-and-wpa3.md); no WPA3, by the owner's decision of 2026-12-01), updates started only by hand, no low-power
standby on a long POWER hold, the Volume down + preset chords only for presets 1, 2 and 4, and no
stock `:8090` API.

## 2. System layers

```mermaid
flowchart TB
  subgraph Clients
    APP[SoundTap web app / phone]
    SPA[Spotify app]
    IOS[AirPlay sender]
    HA[MQTT clients / UPnP]
  end
  subgraph Speaker["Speaker (TI AM335x)"]
    subgraph User["Userland (rootfs, UBI)"]
      RD["soundtapd (Go)<br/>API · web UI · arbiter · update"]
      ROOTD["soundtap-root (Go, root)<br/>NAND · U-Boot env · reboot · WiLink region"]
      LS[librespot]
      SH[shairport-sync]
      SNAP[snapserver / snapclient]
      BA[bluealsa]
      NET[wpa_supplicant · hostapd · avahi · dropbear in alpha only]
    end
    subgraph Kernel["Mainline Linux 6.12 + SoundTap drivers"]
      AUD[McASP + AIC3256 audio]
      IR[IR]
      KEY[keypad GPIO]
      WIFI[wl18xx Wi-Fi]
      NF["IPv4 + IPv6 · nftables inet filter in production"]
    end
    subgraph Boot["Boot chain"]
      ROM[AM335x ROM] --> SPL[SPL] --> UB[U-Boot] --> K[kernel slot A/B]
    end
  end
  APP -->|HTTP :80| RD
  HA --> RD
  SPA -->|Connect| LS
  IOS --> SH
  RD --> AUD
  RD -->|control socket, starts| NET
  RD -->|typed requests, unix socket| ROOTD
  LS & SH & SNAP & BA -->|source bus| RD
  LS -. synchronous sink-close flush acknowledgement .-> RD
```

- **soundtapd** is the one daemon ([ADR 0001](../decisions/0001-soundtapd-one-go-daemon.md)). Packages under `app/internal/`:
  `audio` (mixer and arbiter), `speakerstate` (Bose-compatible speaker model), `web` (API and
  UI), `stu`, `install`, `flash` and `update` (packages and install), `bco` (the ST20 network card), `spotify`, `snapcast`, `snapcontrol`
  (a read-only stand-in for Snapcast's control port, for the Snapcast app), `upnp`,
  `mdns` (avahi over D-Bus, [ADR 0043](../decisions/0043-mdns-through-avahi.md)), `mqtt` (Eclipse
  Paho's client, [ADR 0110](../decisions/0110-mqtt-bridge.md)), `mqttbridge`, `display`, `bluez`
  (the pairing agent) and `btctl` over `sysbus` (D-Bus through godbus,
  [ADR 0114](../decisions/0114-bluetooth-agent-in-soundtapd.md)), `podcasts` (feeds, shows followed
  and places, [ADR 0148](../decisions/0148-podcasts-by-feed-on-every-speaker.md)), `outputs` (other devices that play
  along: AirPlay through `raop`, Cast through `cast`, Bluetooth through `btout`,
  [ADR 0152](../decisions/0152-outputs-of-another-kind.md)), `tunein`, `radiobrowser` (the
  station lookup by uuid and by name for stock's Radio Browser presets, [ADR 0129](../decisions/0129-first-install-keeps-settings.md)), `hw` (keypad, remote, lamps,
  amplifier lines and the hardware watchdog behind small interfaces) with `hw/model` (the
  hardware profile per model), `modeltable` (the model table, generated from `os/models.json`), `player` (radio and UPnP through ffmpeg), `panel` (the ST20 panel), `lpm` (the ST300's
  soundbar processor, [ADR 0109](../decisions/0109-st300-soundbar-processor-link.md)), `hw/battery` (the Portable's
  smart battery: gauge, charger and stock's SHIP rules), `hw/stm32amp` (the SA-5's amplifier
  controller), `abl` (the Bose link master for the SoundTouch adapter, [ADR 0133](../decisions/0133-more-soundtouch-models-from-stock.md)), `supervise`
  (the media daemons' supervisor), `counters` (the counts `/api/health` reports,
  [ADR 0127](../decisions/0127-health-counters-and-alpha-pprof.md)), `lanfilter` (keeps the production filter's IPv6 own-prefix set `lan_nets6`, [ADR 0134](../decisions/0134-ipv6-on-the-speaker.md)) and `wifi` (the Wi-Fi manager: the
  station join over wpa_supplicant's control socket through `wpactrl`, the fallback to the last
  network that worked or another saved network in range, and the hostapd setup AP, [ADR 0063](../decisions/0063-wifi-lease-and-setup-ap.md)). `app/cmd/soundtapd` keeps what wires them together per model:
  the button handler, the arbiter's wiring and the source ownership, the media daemons' table,
  identity, network and setup, and the web server's options (`web.New(web.Options)`,
  [ADR 0091](../decisions/0091-web-api-split-into-lanes.md)). Go modules are vendored in `app/vendor/` and build offline in Buildroot
  ([ADR 0124](../decisions/0124-third-party-code.md), [ADR 0011](../decisions/0011-one-buildroot-pipeline.md)).
- **Spotify track boundaries**: upstream `--disable-gapless` closes and drains the source
  before the sink hook asks the mixer to discard old PCM and acknowledge it. Natural ends
  keep their tail; gapless albums are not guaranteed. See [ADR 0014](../decisions/0014-spotify-through-librespot.md).
- **Supervision**: one supervisor per process ([ADR 0121](../decisions/0121-one-supervisor-per-process.md)).
  `/etc/init.d/soundtap` restarts soundtapd under `soundtapd_loop` (`os/overlay/opt/soundtap/init/supervise.sh`)
  and soundtap-root under a loop of its own; soundtapd restarts the media daemons under one bounded rule, `restartPolicy` (`app/internal/supervise`). The network
  daemons (wpa_supplicant, udhcpc, hostapd, udhcpd, dnsd) are started by the Wi-Fi manager and
  outlive a soundtapd restart: the next soundtapd keeps a joined station or a running setup AP
  ([ADR 0063](../decisions/0063-wifi-lease-and-setup-ap.md)).
- **Persistent state** lives in `/mnt/nv` (UBI volume on `mtd10`), and nothing else is
  writable across reboots.

## 3. Hardware per model

```mermaid
flowchart LR
  subgraph ST10
    A1[AM335x] --- W1[wl18xx Wi-Fi/BT]
    A1 --- C1[AIC3256 + amp]
    A1 --- I1[IR · keypad · 7 LEDs]
  end
  subgraph WLA
    A2[AM335x] --- W2[wl18xx Wi-Fi/BT]
    A2 --- C2[AUX in + line out 3.5 mm]
    A2 --- L2[2 LEDs]
  end
  subgraph ST20
    A3[AM335x SCM] --- C3[AIC3256 + amp]
    A3 --- O3[OLED 128x100]
    A3 -- USB bulk / bcolink --- BCO[BCO DM870<br/>SoundTap app + WiLD core<br/>Ethernet frames, no NAT]
    BCO --- LAN((home LAN))
  end
  subgraph ST300
    A4[AM335x SM2] -- playback / capture --- P4[LPM soundbar processor]
    A4 -- UART control --- P4
    TV4[TV / HDMI / optical] --> P4
    P4 --- OUT4[bar / bass module / rear speakers]
  end
  subgraph Previews["Previews (ADR 0133, never run)"]
    PT[Portable: ST20 board + smart battery on I2C0]
    SA[SA-5: ST10 module + STM32 amplifier controller]
    AD[SoundTouch adapter: SCM or SM2 + Bose link UART to the host]
  end
  subgraph Untested["Untested (ADR 0146, never run)"]
    S3[Series III: ST10 module + panel + rear Ethernet]
    S30[ST30 Series I/II: ST20 board]
  end
  W1 --- LAN
  W2 --- LAN
```

Under the stock BCO app the ST20's main CPU sits behind NAT with selected inbound ports
and no multicast forwarding, so SoundTap does not support that firmware. SoundTap's own BCO app puts it
on the LAN with its own `wlan0` address, and SoundTap serves `:80` there as everywhere (§12,
[ADR 0001](../decisions/0001-soundtapd-one-go-daemon.md)). All four models share one NAND layout,
the table in [the contract](../../CONTRIBUTING.md#nand-and-boot-contract): bootloader copies
written only where they differ from the package, the environment through `fw_setenv` one copy at
a time (ADR 0010), the inactive kernel and rootfs pair, and never `/mnt/nv`, the update staging or
the manufacturing data.

## 4. Boot

```mermaid
flowchart TB
  subgraph SM2[ST10 and WLA: the same sm2 chain]
    r1[ROM<br/>USB RAM boot: development restore] --> s1[SoundTap SPL] --> u1[SoundTap U-Boot<br/>bootcmd picks the slot] --> k1[SoundTap kernel]
  end
  subgraph ST20b[ST20]
    r3[ROM<br/>USB via busy pad: development restore] --> s3[SoundTap SPL<br/>the same SPL, BCO restart] --> u3[SoundTap U-Boot<br/>bootcmd + bootcount] --> k3[SoundTap kernel]
    u3 -. bootcount exceeds bootlimit .-> o3[other slot]
  end
  u1 -. physical button chord .-> USB[USB stick: Update.stu, no signature<br/>SoundTap rootfs, or Bose's file back to stock]
  u3 -. physical button chord .-> USB
```

The ST10, ST20 and Wireless Link run SoundTap's SPL, U-Boot, kernel and rootfs since 2026-09-30
([ADR 0009](../decisions/0009-mainline-linux-own-bootloaders.md)), the ST300 since its first install
(2026-11-15). SoundTap's U-Boot implements
USB-stick recovery with Vol- + Preset 4 (ST10/ST20). The Wireless Link uses ROM USB. The ST300 starts it
with its remote's combo, passed on by the soundbar processor. Holding the keys is the
authorization: no signature is read ([ADR 0130](../decisions/0130-usb-stick-recovery.md)).
`Update.stu` must check out CRC for CRC and is hashed before anything is erased and again
while it is written. It writes the slot that is not booting: the one the environment does not
select, or with the environment lost, the one U-Boot's built-in `bootcmd` (Pong, then Ping)
would not boot, after saving a selection of the booting slot (ADR 0010). A SoundTap package
writes the SoundTap rootfs, including `/boot`, without replacing bootloaders; Bose's own file for the board goes back to stock, its SPL and
U-Boot included. `POST /api/firmware` takes Bose's file in the stick's order: Bose's kernel and
rootfs, the new slot selected under SoundTap's recipes, the environment in Bose's 8 KiB copy, then
Bose's SPL and U-Boot and Bose's recipes; until the restart every environment write keeps that
copy, and once Bose's recipes are in no install runs
([ADR 0009](../decisions/0009-mainline-linux-own-bootloaders.md#the-way-back-to-bose-through-apifirmware)). This implementation
still needs exact-candidate, per-model recovery validation. Below a damaged boot chain,
ROM-USB plus the board's verified NAND backup is the development restore route
(`recovery/scripts/rom-usb-restore.py`, ADR 0009): it writes the release's SPL and U-Boot in the
installer's order and can put back partitions from that backup. A RAM U-Boot of that route that
hears no loader within 60 s resets into the ROM, and the loader then starts the board over, up to
three boots, but never once U-Boot has asked for a restore's blob ([recovery tool](recovery-tool.md)).

The AM335x watchdog is enabled early. Linux feeds it for at most the configured 180 s
userspace-open window. soundtapd then requests a 120 s timeout and checks its own listener
and mixer progress every 10 s; three consecutive failures stop feeding. Device-open or
timeout-setup failure is logged and does not establish this guarantee. The daemon never
uses magic-close to disarm it, and a kernel oops panics and resets the board rather than
leaving a half-dead kernel to be fed ([ADR 0052](../decisions/0052-soundtapd-lifecycle.md)).
Nothing of that timeout crosses a reboot: the kernel's `omap_wdt` shutdown hook stops the
watchdog before the reset, and SoundTap's SPL reloads it for 120 s (nominal, from the internal RC
oscillator) before anything else. U-Boot does not feed it, so SPL, U-Boot and the kernel
share that one window until `omap_wdt` takes over, and a hang in any of them resets into
U-Boot's boot count. U-Boot never waits at its console, which is UART0: on no model is anyone
at the other end (the ST300's soundbar processor, the ST10's and ST20's infrared receiver), and
a byte there would stop autoboot at a prompt until that watchdog fires. Every install writes
`bootdelay=-2` into the environment on every model, and the way back to Bose puts Bose's 1 back
([ADR 0009](../decisions/0009-mainline-linux-own-bootloaders.md)).

On the ST20 SoundTap's U-Boot also switches on the OLED's VDD3 supply and paints soundtapd's first boot frame, the empty bar outline soundtapd then fills, so the panel shows a picture as soon as U-Boot runs, about 2 s after power-on (after the SPL's 1 s BCO restart); the device tree keeps the panel's GPIO2 lines out of ti-sysc's reset so it stays lit through the kernel, and soundtapd takes the lit panel over without resetting it ([ADR 0131](../decisions/0131-st20-boot-frame.md)).

Details: [ADR 0009](../decisions/0009-mainline-linux-own-bootloaders.md),
[`st20/rom-usb-recovery.md`](../hardware/st20/rom-usb-recovery.md).

## 5. Install and update

One file for every model ([ADR 0008](../decisions/0008-one-universal-stu.md)), with two routes
into the speaker:

```mermaid
flowchart LR
  CI[build.yml] --> STU[SoundTap-X.Y.Z.stu]
  CI --> PRE["SoundTap-X.Y.Z-preview.stu<br/>same payloads, preview installer"]
  STU -->|"first install, untested models too"| S17[stock updater :17008] --> INST[soundtap-installer]
  PRE -->|first install, preview models only| S17
  STU -->|upload, key held on the speaker| API["POST /api/firmware"] --> TRIAL{"running slot<br/>on trial?"}
  STU -->|newer signed release, one confirmation, no key| CORE["POST /api/update<br/>downloads and streams"] --> TRIAL
  TRIAL -->|yes| WAIT["409 boot_unconfirmed<br/>nothing written"]
  TRIAL -->|no| INST
  INST --> SLOT[inactive slot] --> RB["reboot<br/>/api/update: by itself"] --> CONF{"alive after 60 s?<br/>ST20: BCO link up<br/>untested model: owner approved"}
  CONF -->|yes| OK["slot confirmed<br/>boot count reset"]
  CONF -->|"no (ST20 without its BCO link:<br/>reboot after 30 min)"| FB["past bootlimit=4,<br/>U-Boot runs altbootcmd"]
```

A/B rules and the confirm sequence: [ADR 0010](../decisions/0010-ab-slots-boot-confirm-rollback.md).
Under stock, the installer stops stock's updater (`SoftwareUpdate` and any `UbootUpdate`) before
it writes the boot chain, so stock's UbootUpdate cannot write Bose's bootloader back over it
([ADR 0008](../decisions/0008-one-universal-stu.md)).
Stock's updater calls the installer on :40015 from 127.0.0.1 (measured on the Wireless Link); the
installer refuses a caller from any other address, so a host on the LAN cannot hand it a package,
and its kept log names the caller ([ADR 0113](../decisions/0113-threat-model.md)). The rows
"Install from stock (update feed)" and "First install from a pristine stock layout" in the
[hardware test](../hardware/hardware-test.md) check that line on each model.
A preview model installs only from the preview package, which differs from the main one in its
installer (module 0) alone and has its own `.sig` and feed ([ADR 0133](../decisions/0133-more-soundtouch-models-from-stock.md)).
An untested model takes the main package and is in the main feed, from the first release whose
installer takes it; `install.sh` and `install.ps1` look for the model's device in the release's feed
before they offer it, since the site they come from is published from `main` ([ADR 0146](../decisions/0146-untested-models-in-the-ordinary-package.md)).
On an untested model (`untested` in `os/models.json`) a trial boot also waits for its owner
([ADR 0146](../decisions/0146-untested-models-in-the-ordinary-package.md); `ownerTrial` in
`app/cmd/soundtapd`): `POST /api/trial` keeps the approval in `trial-approved` on `/mnt/nv`, and this
boot and every later update on that speaker then confirm as on any other model.
`POST /api/trial/back` goes back after a key held on the speaker, and soundtapd goes back by itself
24 hours after power-on without an answer, or one hour after it when wlan0 and eth0 never had an
address. Going back sets `bootcount` to `bootlimit` in the environment, with
`upgrade_available` still 1, and restarts under the operations lock, so U-Boot's next start runs
`altbootcmd`. It writes only while the slot is on trial, at most three times by itself, and not at
all where U-Boot kept no boot count.
"Alive" means soundtapd has run a minute and its API answers on loopback; on the ST20 also
that its BCO install step is over and SoundTap's BCO app's link (`bcolink0`) is up. The network is
never checked, so a speaker on a broken LAN keeps a good image. On every model,
init reboots a NAND boot whose soundtapd never comes up within 300 s; on the ST20, soundtapd
reboots a trial boot whose BCO link is still missing after 30 minutes, never a confirmed one.
U-Boot's boot count (RTC SCRATCH2, and for an unconfirmed slot the environment, which a power
cut does not clear) then carries it to the other slot
([ADR 0010](../decisions/0010-ab-slots-boot-confirm-rollback.md)); an install from stock or the USB
stick starts the RTC count over too, and the RAM U-Boots booted over ROM USB never count. While the running slot is
on trial, the inactive slot is the only proven one, so every install answers 409
`boot_unconfirmed` until the boot is confirmed. An SPL copy on a bad block is skipped, as the
ROM skips it ([ADR 0009](../decisions/0009-mainline-linux-own-bootloaders.md)).
A first install from Bose's software keeps the speaker's name, TuneIn and Radio Browser presets
(the latter looked up by uuid at radio-browser.info once the network is up, and by name on
TuneIn, then Radio Browser, for a uuid Radio Browser no longer knows) and Wi-Fi: the
installer takes the key for ST10/WLA stock's encrypted `NetworkProfiles.xml` from NetManager,
and soundtapd turns every saved profile into `wifi.conf` and `wifi.conf.known` on first boot. On the ST20 it reads the
stock BCO app's settings log before replacing that app, and holds the BCO install until that
read gave an answer or ran out of tries ([ADR 0008](../decisions/0008-one-universal-stu.md),
[ADR 0129](../decisions/0129-first-install-keeps-settings.md)).
Operator steps per model: [the install guide](../owners/install.md).
A SoundTap release contains the whole system ([ADR 0140](../decisions/0140-one-soundtap-release.md)):

```mermaid
flowchart LR
  REL["release.yml: vX.Y.Z, SoundTap-X.Y.Z.stu"] --> UI[Updates page]
  UI --> API["POST /api/update"] --> SLOT[Verified stream into the spare slot] --> REBOOT[Restart]
```

soundtapd ships only inside a SoundTap release: there is no separate app upload, and the init
script removes override files an older release left in `/mnt/nv/soundtap`
([ADR 0052](../decisions/0052-soundtapd-lifecycle.md)). `internal/osapi/level` is the
contract: the OS installs it as `/etc/soundtap/os-api`, the app embeds it. Raise it in any commit that
changes something the app relies on in the OS.

The speaker finds its release on GitHub, over TLS, and so only once NTP has set the clock
since boot: before that the check answers "clock not set" (`clock_not_set`) instead of asking.
The time comes from the DHCP lease's NTP servers, then the owner's list or Cloudflare's and
Google's public services, never the NTP Pool's default zone
([ADR 0125](../decisions/0125-time-sources-and-clock-gating.md)).

## 6. Audio

Sources rendered on the AM335x go into one bus, with soundtapd owning the physical output
([ADR 0012](../decisions/0012-single-dac-writer.md)). On the ST300, TV/HDMI audio stays in the
soundbar processor. When it leads a group, `tv_share.go` captures the processor's return
into the Snapcast tap; the local bar is not delayed to match followers
([ADR 0116](../decisions/0116-st300-tv-input-share.md)).

```mermaid
sequenceDiagram
  participant Src as Source daemon
  participant Bus as source bus FIFO
  participant Mix as Mixer (20 ms blocks)
  participant Sw as Source switch
  participant Arb as Arbiter
  participant DAC as DAC + amp
  Src->>Sw: claim (source starts)
  Sw->>Src: stop previous owner's writer, wait for a quiet bus (ADR 0138)
  Sw->>Arb: source changes
  Arb->>DAC: power amp if needed, keep muted during settling
  loop every 20 ms
    Src->>Bus: PCM S16LE 48 kHz
    Bus->>Mix: block
    Mix->>DAC: channel · bass · duck, volume in codec or PCM
    Arb->>DAC: unmute only with codec, audio and amp ready
  end
  Src->>Arb: release
  Arb->>DAC: mute on idle, power down after standby delay
```

Volume uses the stock dB curve: codec DSP gain on the ST10/ST20, PCM gain where no codec
volume control exists ([ADR 0012](../decisions/0012-single-dac-writer.md)). ST10/ST20 bass
uses a 260 Hz first-order shelf, -9..0 at 1.22 dB per step, after the multiroom tap.
This implements the stock ST20 PCM measurement;
the earlier static-analysis claim that bass did nothing was wrong. The Wireless Link has no
bass control. Amp power sequencing waits three seconds when bringing an amp out of standby, on the
SoundTouch 30 four, as stock does ([values](../hardware/st30-stock-values.md));
unmute also depends on codec readiness and flowing audio (`audio_owner.go`).
Announcements duck the bus.

## 7. Sources and integrations

| Source / integration | Component | Notes |
|---|---|---|
| Spotify Connect, browse and search | librespot + control API on loopback | [ADR 0014](../decisions/0014-spotify-through-librespot.md) |
| AirPlay 2 | shairport-sync + nqptp | Apple Home through AirPlay ([ADR 0139](../decisions/0139-home-tile-through-mediaremote-relay.md)); ST20: SoundTap's BCO app forwards multicast; discovery needs model-specific validation |
| TuneIn / internet radio | soundtapd + SoundTap's shared ffmpeg package (ADR 0041) | presets 1-6 |
| Podcasts | soundtapd `podcasts` + the UPnP player | the show's own RSS feed; shows and places on every speaker ([ADR 0148](../decisions/0148-podcasts-by-feed-on-every-speaker.md)) |
| UPnP/DLNA renderer | soundtapd `upnp` | |
| Bluetooth | bluealsa | ST10 and WLA; the ST300's Bluetooth is the processor's input, picked over its link; not on the ST20 Series I/II; results in the [checklist](../hardware/hardware-test.md#open-hardware-checks) |
| Multiroom | Snapcast | [ADR 0013](../decisions/0013-multiroom-through-snapcast.md) |
| MQTT | soundtapd `mqttbridge` (discovery, transport buttons, update entity) | off until the settings page enables it; ST20: broker must be reachable through BCO |

## 8. Multiroom and discovery

```mermaid
flowchart LR
  P[Phone: soundtap.local] --> any[any speaker]
  any -->|/api/devices via mDNS| list[all SoundTap speakers]
  L[Leader ST10/WLA/ST20] -- snapserver :1704, FLAC --> F1[Follower ST10/WLA]
  L -- snapserver :1704, FLAC --> F2[Follower ST20]
  L -- snapserver :1704, FLAC --> O[Other device: Snapcast app, snapclient]
```

The speaker behind `soundtap.local` has no special place on the page or in the API: every
request about a speaker names it by its id, `/api/devices/{id}/…`, and the answering speaker
passes it on or takes it itself. The browser remembers the speaker last used
([ADR 0145](../decisions/0145-household-address-speakers-by-id.md)).

There is no permanent master. Relations carry a reachable address and, when known, a device
ID to verify the peer; addresses can change through discovery. Stereo pairs are groups with
a channel selected per speaker ([ADR 0107](../decisions/0107-stereo-pair-acts-as-one-speaker.md)).

Every speaker runs snapserver; a snapclient runs only on a follower whose source is
MULTIROOM and, as a muted anchor holding the group, on a leader while it has or is about
to have followers and for a minute after. An idle speaker in standby runs none
([ADR 0013](../decisions/0013-multiroom-through-snapcast.md)). The stream between speakers
is lossless FLAC (level 1, 48 kHz 16-bit stereo), not PCM: the leader encodes once, every
snapclient decodes, and a follower on an image without FLAC cannot follow.

Other Snapcast clients, such as the Snapcast app on a phone or TV and snapclient on a
computer, can play along with a leader. While a speaker leads, and for an hour after a device
the owner added was last seen (unless it follows another speaker), soundtapd announces its
stream port as `Snapcast <name>` over mDNS, opens 1704 and 1705 to the home network, and
answers 1705 with `snapcontrol`, which reads only. A client that is not a SoundTap speaker
starts muted and outside the group; the Group page lists it under Other devices, by its
`kind` ([ADR 0151](../decisions/0151-other-snapcast-devices-in-a-group.md)).

AirPlay speakers of other makers play along as outputs of the speaker that leads ([ADR
0152](../decisions/0152-outputs-of-another-kind.md)). soundtapd sends them classic AirPlay itself
(`internal/raop`): the Mixer's block, before the speaker's own rate conversion, goes through a
delay line in `internal/outputs` tied to the leader's sound delay, is converted to 44100 Hz and
sent `raop.Latency` ahead, so the receiver sounds it with the speakers. An output that is on keeps
the tap and the leader's delay on, as a listener does, unless it did not answer its last call: it
is then called again but adds no delay until it plays. They are found over mDNS while the
Group page looks and, while the speaker plays, when one that is on is away or is about to be
called after 5 minutes without a search; they are kept in `outputs.json`, and listed as rows of
kind `airplay` with a state and a
delay. A receiver whose features ask for AirPlay 2 with transient pairing gets that protocol
instead: a pair-setup, an encrypted control connection, sealed realtime audio and a PTP clock this
speaker is master of ([ADR 0159](../decisions/0159-airplay-2-receivers-as-outputs.md)).

Cast devices are outputs of the same kind of row, `cast`
([ADR 0153](../decisions/0153-cast-devices-as-outputs.md)). soundtapd launches the device's
default media receiver over Cast's TLS connection (`internal/cast`) and has it fetch the mix as
an endless WAV at 48000 Hz from a port of the session's own, which answers the device's address
alone. The device keeps seconds of the stream before it plays; the session measures how much
from the device's status, the delay line holds back only what is left of the leader's delay
after that, and the row says `late` while the device plays later than the group.

Bluetooth speakers and headphones are outputs of kind `bluetooth`
([ADR 0154](../decisions/0154-bluetooth-speakers-as-outputs.md)). soundtapd pairs a device the
owner found with *Add a Bluetooth speaker* (the agent answers for that one device without a
pairing window), connects its A2DP sink and writes the mix, scaled to the row's volume, into
the pipe of bluez-alsa's PCM for it (`internal/btout`). bt.sh runs bluez-alsa with the
`a2dp-source` profile only while `bt-outputs` names a kept device, and restarts bluez-alsa (not
bluetoothd) for a change only when no phone streams. One role at a time: while a phone plays to the speaker, the output
rests and its row says `phone`. The agent, bt.sh and bt-ctl.sh leave outputs out of what they
do for phones.

In 1.0 these outputs are set through the API only. The Group page hides rows of kind
`airplay`, `cast` and `bluetooth`, does not search for them and offers no Bluetooth search
(`OUTPUTS_SHOWN` in `GroupSheet/outputsShown.ts`), and soundtapd starts with every kept
output off (`OffAtStart`), so one switched on before is never left playing with no switch in
sight. Setting both back brings the outputs to the app again.

Snapcast lines up the clients' outputs; what comes after that differs per speaker. Each
speaker measures its own chain (bus FIFO, Mixer queue, aplay's pipe, ALSA ring). A
follower reports it, less the share snapclient's file player already plays early, at
`GET /api/multiroom/downstream`; the leader delays its own output to match in 20 ms blocks
and sets each client's Snapcast latency to that report plus what its blocks miss
([ADR 0013](../decisions/0013-multiroom-through-snapcast.md)).

Anything that has to happen later or for the whole house runs on each speaker, not in
the page ([ADR 0029](../decisions/0029-speaker-side-timers-and-household-prefs.md)): the
sleep timer (`/api/sleep`), the alarms (`/api/alarms`,
[ADR 0147](../decisions/0147-several-alarms-each-with-its-own-sound.md)), the group
preferences (`multiroom` in `/api/settings`), and the power switch (`/api/power`). A leader with `syncVolume`
steps its followers' volume when a `POST /api/volume` carries `"group": true` (the group
slider; a per-room slider does not forward); without `keepGroups` it releases them on
every standby, whatever caused it. A stereo pair keeps its other half and moves it with the
group slider regardless of those preferences, which hold for the other speakers that play
along with it ([ADR 0107](../decisions/0107-stereo-pair-acts-as-one-speaker.md)).
An alarm wakes its own room only: a follower parked in standby does not join a leader whose
alarm plays, and the leader's outputs hold ([ADR 0147](../decisions/0147-several-alarms-each-with-its-own-sound.md)).
Every standby also cancels the sleep timer. The timer fades the leader and each follower out over
its last 30 seconds and gives every level back after standby
([ADR 0155](../decisions/0155-sleep-timer-fades-out-the-whole-group.md)).

A scene is what plays, on which speakers and how loud, started in one go (`/api/scenes`,
[ADR 0149](../decisions/0149-scenes-on-every-speaker.md)). Every speaker keeps all of them in
`scenes.json` and exchanges changes with the others (`POST /api/scenes/sync`), the newest change
per scene winning. The speaker that is asked, by the page or by a preset key, starts it: it asks
each speaker what it does, picks who leads, and uses the same requests a page would.

### Diagnostics

`GET /api/debug` is the support bundle: redacted plain text, or with `?download=1` the zip
the UI's *Support bundle* button saves, with every log in full and the previous boot's ramoops
records, all through one redactor, which replaces credentials, network names, public addresses
and MAC addresses ([ADR 0055](../decisions/0055-household-token-and-windows.md)). With the
owner's opt-in, given behind the press (`POST /api/crash-report/enable`), `GET /api/crash-report`
writes up soundtapd's last panic, a kernel crash of the previous boot or a media daemon's crash
loop through the same redactor, as a GitHub issue link the owner reads in the web UI and submits
from their own browser; there is no server
([ADR 0126](../decisions/0126-opt-in-crash-reports-without-a-server.md)).
`GET /api/checks` turns what the speaker knows about itself into checks the app words in plain
language on *Help and support*, each with one action
([ADR 0157](../decisions/0157-what-is-wrong-in-plain-words.md)).
`GET /api/health` carries `counters`, kept in memory by `app/internal/counters`: soundtapd's
restarts in this boot, each media daemon's restarts, buffer and ALSA underruns, failed installs
and BCO flashes, and boot confirmation retries. An alpha image also serves Go's profiler on
`127.0.0.1:6060`, reached over its SSH ([ADR 0127](../decisions/0127-health-counters-and-alpha-pprof.md)).
Its `boot.ubootCount` is U-Boot's boot count this boot started with, which init keeps before the
confirm clears it; above 1 it is also a warning, since an earlier start hung or was cut
([ADR 0010](../decisions/0010-ab-slots-boot-confirm-rollback.md)). Its `boot.resetCause` is what
reset the SoC before this boot (cold, warm-sw, wdt1, external, icepick), from the AM335x's
`PRM_RSTST`, which init reads and clears early in each boot
([ADR 0052](../decisions/0052-soundtapd-lifecycle.md)).

## 9. Build and release

```mermaid
flowchart LR
  PR[PR and main] --> LINT[build-stu.yml CI: lint, Go, Go -race, frontend, Python, firewall, BCO, vulnerabilities<br/>OS build when a PR touches os/ or bco/]
  main --> MS[build.yml: make os<br/>toolchain · kernel · bootloaders · rootfs · STU<br/>artifact candidate · install gate per model]
  main --> CB[build.yml profile=production<br/>fresh output, downloads + ccache]
  main --> REPRO[reproducible.yml weekly: make repro-check<br/>two clean builds, same SHA256SUMS and STU]
  CB --> HW[hardware test on ST10, WLA, ST20, ST300]
  HW --> REL[release.yml: tag vX.Y.Z, draft exact bytes]
  HW --> REP["hardware reports PR: releases/vX.Y.Z/"]
  CB -. alpha X.Y.Z-alpha.N: no hardware reports, a prerelease .-> REL
  REL --> SIGN[sign.yml in the release environment, main only:<br/>release key secret, still a draft]
  REP -. a SoundTap release X.Y.Z: the four reports on main .-> SIGN
  SIGN --> OWN[maintainer's bench speakers: signed upload]
  OWN --> PUB[sign.yml publish=true; release carries update feeds]
  LINT -. must have passed on the commit .-> REL
```

- Every workflow runs on GitHub-hosted runners and calls the repository's own entry points, `tools/ci/run-ci.sh` and `tools/ci/run-build.sh`, which a developer's own build machine runs too ([ADR 0011](../decisions/0011-one-buildroot-pipeline.md)).
- Only `sign.yml` reads the release key: an encrypted secret of the GitHub Actions environment `release`, whose deployment branches are `main` alone. `release.yml` makes drafts without it and has `sign.yml` sign an alpha's at once; a SoundTap release is signed against its four hardware reports in `releases/vX.Y.Z/` ([ADR 0140](../decisions/0140-one-soundtap-release.md)).
- Speakers trust two compiled release keys, the active one and a reserve, in soundtapd; the USB stick at power-on checks no signature ([ADR 0130](../decisions/0130-usb-stick-recovery.md)). Only a signed release the speaker fetches itself installs without anyone at the speaker, in one tap on the Updates page, and only a release newer than the running one; every upload, signed or not, waits for the hold on the speaker, and an own build or any other `.stu` installs unsigned that way on any profile. The first-install feed `updates/soundtouch` and the preview models' `updates/soundtouch-preview` are held to a signed release by code-owner review and `feed.yml` ([ADR 0048](../decisions/0048-signed-updates.md), [ADR 0133](../decisions/0133-more-soundtouch-models-from-stock.md), [RELEASING.md](../../RELEASING.md#the-first-install-feed)).
- One pipeline: Buildroot, one profile `os/configs/soundtap_defconfig` ([ADR 0011](../decisions/0011-one-buildroot-pipeline.md)). `make os` builds it, `make stu` packages it with
  `os/installer/build-universal-stu.sh`. Neither the repository nor the STU holds Bose files
  ([ADR 0049](../decisions/0049-no-stock-bytes.md)).
- Repository layout: `app/` (the app), `os/` (the OS and Buildroot external tree, with its
  build checkers in `os/support/` and its shell, build and docs tests in `os/tests/`), `bco/`
  (the ST20 network processor), `recovery/` (the ROM-USB loader, `soundtap-recovery` and the
  recovery scripts), `docs/`, and `tools/` (CI, release and bench tooling; nothing that ships)
  ([ADR 0040](../decisions/0040-repository-layout.md)).
- Buildroot builds the musl toolchain once per key (`soundtap_toolchain_defconfig`), keeps it
  under `.cache/toolchain/`, and uses it as an external toolchain. CI keeps no storage
  release: build outputs are artifacts of their run, rebuilt once expired, and `release.yml`
  takes the `candidate` artifact of the Build run on its commit
  ([ADR 0011](../decisions/0011-one-buildroot-pipeline.md)).
- The release publishes only a production-profile candidate from a fresh hosted Buildroot output
  tree, with downloads and compiler cache restored; pushes to `main`
  build an alpha candidate with the same fresh-output policy ([ADR 0140](../decisions/0140-one-soundtap-release.md)).
- The release publishes only a commit CI passed on ([ADR 0140](../decisions/0140-one-soundtap-release.md)).
- A build is reproducible: the same commit and `SOURCE_DATE_EPOCH` give the same images and STU,
  so anyone can check a release against its source. The kernel signs no modules for that reason;
  init closes module loading after boot instead. `reproducible.yml` builds twice and compares
  ([ADR 0011](../decisions/0011-one-buildroot-pipeline.md), [ADR 0048](../decisions/0048-signed-updates.md)).
- Releases are named **SoundTap X.Y.Z**; the version comes from `os/VERSION`
  and every image reports both OS and app versions through `/api/version`
  ([ADR 0140](../decisions/0140-one-soundtap-release.md)). A version `X.Y.Z-alpha.N` is an alpha: a production
  build published as a GitHub prerelease and signed without the per-model hardware reports. Only a
  speaker that runs an alpha is offered one; it moves on to newer alphas and to the release.
- `install.sh` and `install.ps1` admit a stock speaker by one table,
  `docs/installer/versions.json`: the supported models, the untested ones, the previews and the models not
  supported yet, whatever their Bose software version
  ([ADR 0008](../decisions/0008-one-universal-stu.md)).
- The documentation is also a site, <https://stein155.github.io/soundtap/> (`mkdocs.yml`,
  `.github/workflows/docs.yml`): the installer wizard at `/installer/`, which leads to the install commands or the upload page and starts no install itself (`docs/installer/`,
  which also serves `install.sh` and `install.ps1`; their URLs are public, so they stay where
  they are; `?model=st10` picks a speaker beforehand), a landing page (`docs/overrides/home.html`, in the web UI's 25 languages from
  `docs/overrides/landing/`), the web UI itself on pretend speakers at `/demo/`, also in the
  landing page's phone, and the README as its Overview with the changelog, runbook and
  security policy beside the pages of `docs/` (`docs/tools/root_pages.py`). The README's images
  in `docs/assets/` (hero, features, screens and speakers, each light and dark, and the
  1280 × 640 `social-preview.png`) come from `docs/tools/`: a fake speaker with invented music,
  photographed in the real web app with the icons in `docs/assets/icons/` and the model drawings
  in `docs/assets/models/`. `make screenshots` makes them again from the checkout's web UI at
  every release ([RELEASING.md](../../RELEASING.md#steps)) and records in
  `docs/assets/screenshots.source` which UI that was.
- Without Docker at hand, run **Screenshots** (`.github/workflows/screenshots.yml`) by hand
  with `ref` set to the branch or commit: it runs the same `make screenshots` on a hosted runner,
  with the same pinned images, and uploads `docs/assets`, images and `screenshots.source`, as the
  artifact `docs-assets`. Unpack it over a checkout of that ref, look at the images and commit
  `docs/assets`; the record names the ref's trees, so the release check passes as after a local run.
  With `what` set to `e2e` it runs `make update-e2e-screens` instead and uploads the reference
  shots of `e2e/visual.spec.mjs` that differ from the ref's as the artifact `e2e-screens`, under
  their paths in the tree: unpack it over the checkout, look at each shot and commit them.
- Release rules: [RELEASING.md](../../RELEASING.md) and the [hardware checklist](../hardware/hardware-test.md).

## 10. Security

- Two release profiles, chosen with `make SOUNDTAP_PROFILE=alpha|production os`
  ([ADR 0011](../decisions/0011-one-buildroot-pipeline.md)). Alpha (the default) has root SSH
  without a password and a root shell on the USB gadget for bring-up. Production has neither, and root
  cannot log in; nothing replaces SSH there ([ADR 0119](../decisions/0119-no-ssh-in-production.md)). The image names its profile in `/etc/soundtap/profile`, and `make os` checks it.
  soundtapd serves Go's profiler on loopback only when that file says alpha
  ([ADR 0127](../decisions/0127-health-counters-and-alpha-pprof.md)).
- soundtapd runs as its own user `soundtapd` with six capabilities (`CAP_NET_BIND_SERVICE`,
  `CAP_NET_ADMIN`, `CAP_NET_RAW`, `CAP_SETUID`, `CAP_SETGID`, `CAP_KILL`), started by
  `soundtap-root exec-soundtapd`. NAND and environment writes, reboot, U-Boot's boot count, the
  BCO's supply, the host name, GPIO exports, the clock sync, bt-ctl.sh and the factory reset of
  other users' state go to the root helper `soundtap-root` as typed requests it checks against
  the NAND contract (`app/internal/rootd`). The media daemons and bluealsa run as users of their own and get
  no capability unless they need one; soundtapd keeps none inheritable, so a child gets only
  what it is given ([ADR 0066](../decisions/0066-production-hardening.md)).
- The WiLink8 Wi-Fi driver (`wlcore`, `wlcore_sdio`, `wl18xx`) is modules. At boot
  `soundtap-root wifi-board` links the board configuration of the speaker's region under
  `/run/soundtap-root/firmware`, and the init script points the firmware loader there and loads
  the driver before it closes module loading, so the driver's one read of `wl18xx-conf.bin` finds
  the speaker's own values ([ADR 0047](../decisions/0047-wilink8-firmware-and-conf.md),
  [ADR 0132](../decisions/0132-modules-locked-after-boot.md)).
- Bose's updater keeps the last update URL in `/mnt/nv/SoftwareUpdateUrlRetry.xml.dat` and
  fetches it again whenever its network comes up. Every boot, before soundtapd, `soundtap-root
  bose-retry` removes that file when its URL is a SoundTap feed or package, so a speaker that
  goes back to Bose by any route does not install SoundTap again unasked; another URL stays.
- The speaker runs IPv6 next to IPv4: link-local and SLAAC addresses, temporary addresses for
  connections out; IPv4 stays its address for the API, mDNS peers, UPnP and multiroom. A production
  image filters both in one nftables `inet` table that answers only the speaker's own subnets and
  prefixes (`lan_nets` from `lan-allow.sh`, listed in the support bundle; `lan_nets6` from
  soundtapd's `lanfilter`; neither takes a network wider than /8 or /48). The Snapcast port
  answers a follower only on those subnets too, which soundtapd lets in once it answered an
  invite; while a speaker leads, 1704 and the read-only 1705 answer the whole home network
  for other Snapcast clients; and the ST20 BCO bootloader's TFTP replies only on the link a
  flash names `bcoboot0`
  ([ADR 0066](../decisions/0066-production-hardening.md), [ADR 0134](../decisions/0134-ipv6-on-the-speaker.md)).
- Credentials (Wi-Fi, Spotify) stay on the speaker in `/mnt/nv`, with mode 0600. They never go
  to the browser, logs or diagnostics. A factory reset removes them with SoundTap's logs and
  caches, and keeps Bose's own files for the way back to Bose
  ([ADR 0129](../decisions/0129-first-install-keeps-settings.md)).
- Bootloader writes follow the permission gates of [the contract](../../CONTRIBUTING.md#absolute-safety-rules) and need a proven recovery plan,
  including the board's NAND backup and ROM-USB restore path on every model; only the first
  install from Bose's software runs without a backup. The firmware API
  writes shared bootloaders when their bytes differ; A/B protects kernel/rootfs slots only.
- Under SoundTap the BCO runs SoundTap's app; going back to stock restores stock's BCO app
  separately, with the `bcoflash` development tool. The BFL/BSL loaders stay as they are:
  updating the app through them is allowed, replacing them is not. Never use BSL flashing
  tools, raw BCO memory writes or guessed commands (ADR 0031).
- Stock files stay outside git. The public repository starts from one clean commit of the
  tree (ADR 0049), so its history holds no Bose bytes either.

## 11. Open points to steer on

The boot chain, rollback, production profile, Buildroot pipeline and own BCO app are
accepted decisions, documented in the sections above. They are not open architecture items.
Remaining hardware validation is tracked in [hardware-test.md](../hardware/hardware-test.md).

Per-source gain is implemented in `internal/hw/model` / the Mixer, but still needs
model-specific level assessment. ST10/ST20 use 0.39810699 for network sources and unity for
AUX; WLA uses unity and 1.22 respectively, matching its different
[stock audio configuration](../hardware/wla/audio-config.md). Code values are not a measured loudness match.

## 12. Own BCO app as the SCM's network card

[ADR 0031](../decisions/0031-bco-network-card.md): the SCM sees a real `wlan0` and a real `eth0`, as
on the ST10, so SoundTap runs the same network code on both. One vendor USB function carries every message with
a two-byte channel header (`bcolink.h`): 0 control, 1 Wi-Fi, 2 wired.

```mermaid
flowchart LR
  subgraph SCM[SCM Linux, same userspace as ST10]
    WPA[soundtapd: iw / wpa_supplicant / DHCP] --> WL[wlan0: cfg80211]
    HAP[hostapd / udhcpd] --> W1[wlan1: AP, setup only]
    DH[DHCP] --> E0[eth0]
    WL --> DRV[soundtap_bco usbnet driver]
    W1 --> DRV
    E0 --> DRV
  end
  DRV == USB bulk, channel header ==> LINK[BCO bcolink]
  LINK -- ch 0 --> MG[mgmt.c server]
  LINK -- ch 1 --> STA[Wi-Fi station: open, WEP, WPA or WPA2; or the open setup AP]
  LINK -- ch 2 --> GEM[wired port, macb]
  MG --> STA
  STA --> AIR((home Wi-Fi))
  GEM --> LAN((wired LAN))
```

`wlan0` is a FullMAC station: `wpa_supplicant` hands the driver a PMK, no key for an open network or a
WEP key ([ADR 0136](../decisions/0136-every-network-stock-joined-and-wpa3.md); no WPA3, by the owner's decision of 2026-12-01); the BCO runs the 4-way
handshake, management frame protection and
keeps time from the USB frame number ([detail](../hardware/st20/bco-network-card.md#the-cards-clock)). Proven on the ST20 on 2026-10-06: DHCP on
`wlan0` and the SoundTap UI on :80 from the LAN ([measurement](../hardware/st20/bco-network-card.md#lan-and-api-response), [ADR 0001](../decisions/0001-soundtapd-one-go-daemon.md)).

For setup soundtapd's Wi-Fi manager adds `wlan1` as `__ap` and starts `hostapd`, as on the ST10
([ADR 0031](../decisions/0031-bco-network-card.md)). The driver passes hostapd's beacon to the BCO. SoundTap's BCO
app beacons from it with the BCO's own MAC as BSSID (the WiLD core has no beacon timer), answers probes, authentication
and association (AP SME in the device), and holds frames for a client that dozes. Channel 1 then carries `wlan1`'s
frames. `iw dev wlan1 station dump` lists the clients the BCO reports, and soundtapd logs the BCO's view of the setup
AP (`/sys/class/net/bcolink0/bco/ap`) while it runs.

The BCO reports its free Wi-Fi transmit buffers as credit; the driver stops `wlan0`'s (or `wlan1`'s) queue
while there is none, so frames wait in the SCM's qdisc instead of being dropped on the BCO. The BCO's transmit
counters and the flow-control state are in `/sys/class/net/bcolink0/bco/` and in `bco` in `/api/health`
([detail](../hardware/st20/bco-network-card.md#flow-control-and-the-counters)).
The BCO also reports a lost link at once (deauthentication, disassociation, beacon loss), and the driver ends
the connection with the access point's reason; it roams within the SSID below -70 dBm, one channel per visit away
from its own, to an access point at least 8 dB stronger, which the driver reports as `cfg80211_roamed`; the
regulatory domain cfg80211 settles on (soundtapd's country) reaches it through the driver's `reg_notifier` as
channel masks and a TX power limit (recorded, not enforced); and its directed probe takes the scan's SSID for
hidden networks ([ADR 0135](../decisions/0135-bco-standard-firmware-features.md),
[detail](../hardware/st20/bco-network-card.md#link-events-roaming-and-the-regulatory-domain)).
