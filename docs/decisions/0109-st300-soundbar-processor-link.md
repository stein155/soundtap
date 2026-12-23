# 0109. The ST300: the Wireless Link's module, and soundtapd speaks to the soundbar processor

Status: accepted — 2026-11-07

## Context

The SoundTouch 300 is a soundbar. Its network module is the same sm2 board as the Wireless Link
(variant `ginger`). Everything else belongs to a second processor in the bar, the LPM: the DSP,
HDMI and TV control, the bass module and rear speakers, ADAPTiQ, the buttons, the remote's IR and
the lamps. The module talks to the LPM over UART0. On stock that is the job of `A4VServer`, which
is Bose code and cannot ship ([ADR 0049](0049-no-stock-bytes.md)).

The requirement: the universal STU installs on the ST300, and the bar, the bass module and the TV
keep working as on stock. What the link does is read from stock `A4VServer`'s behaviour and from
the running bar, never copied from its code: 921600 baud raw, fixed 128-byte frames with an XOR
checksum.

## Decision

1. **The ST300 takes the Wireless Link's kernel and boot chain** with its own device tree
   (`ginger_sm2.dtb`). The installer and soundtapd map `ginger` to the model `st300` and boot it
   with the `ginger` recipes.
2. **U-Boot does not listen on UART0.** On the ST300 that UART is the LPM link, and a byte from
   the processor during `bootdelay` would stop autoboot. The environment carries `bootdelay=-2`,
   written by both the on-box installer and soundtapd, as on every model
   ([ADR 0009](0009-mainline-linux-own-bootloaders.md)); here U-Boot's board code also sets it at
   run time, so an environment without it still boots.
3. **soundtapd speaks the LPM protocol itself** (`app/internal/lpm`, on `/dev/ttyS0`):
   - It answers the processor's echo and health requests, as stock does.
   - The processor owns the volume. The remote and the TV change it there and soundtapd follows
     the reports; soundtapd sends its own changes as stock does (0..100, 0 while muted).
   - A source picked on the bar, its remote or the TV is followed and acknowledged as stock does.
     soundtapd selects the module's input when it starts playing.
   - Keys and preset requests from the bar act like the other models' buttons and presets.
   - It reads the speaker list (bass module, rears) and the tone levels, and can set the tone.
   - soundtapd remembers the last source itself, because the processor reports a source only
     when it changes, and keeps playing while the module restarts.
   - The radio status (op `0x15`) carries the network value the bar's Wi-Fi lamp shows: 0 none,
     1 setup network, 2 connected, 3 connecting, as stock reports them, and 4 while the bar runs
     on its rear Ethernet, which turns the lamp off as stock does on a cable. Wired means `eth0`
     has carrier and an IPv4 address; a cable still waiting for its lease, or one pulled out,
     reports the Wi-Fi state. The status goes out when it changes, when the processor restarts,
     and once a minute unchanged.
4. **Standby is a source**, as on stock: SoundTap's standby selects source 0, waking selects the
   module's input again. Going idle does not, because that must not switch off a bar that plays
   the TV.

Alternatives that lost:

- **Running stock `A4VServer`.** Bose code; not allowed in the image.
- **Treating the ST300 as a Wireless Link and leaving the link alone.** The bar shows its error
  lights after a minute, and the remote, TV volume and source changes never reach SoundTap.
- **A kernel driver for the link.** The protocol is small and stateful in ways soundtapd already
  models (volume, source, presets); a driver would move that logic into C for no gain.

## Consequences

- The bar keeps its own audio path: TV, HDMI, the bass module and the rears work without
  SoundTap in the signal path.
- `app/internal/lpm` is the only ST300-specific runtime code. The rest of soundtapd treats the
  ST300 as a model with an external volume owner.
- The rear Ethernet is the AM335x CPSW switch (`ti_cpsw_new`, `davinci_mdio`, `phy-gmii-sel`),
  built as modules that the init script loads on the ST300 only.
- A serial console on the ST300 is not available from U-Boot. Recovery goes through the same
  routes as the other models.
- CEC and HDMI selection have code paths; auto power-down and screensaver reports are read, with
  no setting exposed. ADAPTiQ and tone frames are implemented but never run on the bench bar, and
  implementation is not evidence that calibration works. No line for the processor's console
  (op `0x09`, stock's TAP passthrough) is sent.
- The processor is the module's watchdog (stock ginger.bin 1.16.7, W41): after one unanswered
  health ask it asks every second, and after 60 more misses, about a minute, it gives the module
  up (orange lamps) and ignores health messages until the bar is reset. Stock avoids that state
  with a small process that only answers, and reboots the module when it dies. soundtapd answers
  health and echo in the link's reader goroutine, before any other handling and behind nothing
  playback holds; other frames wait in a queue that drops them when full, key frames in one of
  their own, 1024 deep, so a release is not lost behind a busy handler. The tty stays open
  through a graceful shutdown. The link counts up in `/run/soundtap/lpm.alive` every 5 s only
  while it can still answer: no tty write hangs over 10 s, its silence check turns (apart from
  the radio status, whose Wi-Fi reads may be slow), and its reader runs, if the processor talked
  in that run (a tty that fails from the start must not get every run killed). On the ST300
  init.d kills a soundtapd whose count stays the same for 20 s.
- When the processor has said nothing for two minutes anyway, soundtapd sends stock's reboot
  request (op `0x08`, `SendRebootRequest`). The processor takes it as a reboot of the whole bar,
  which power-cycles the module (a cold boot) and can switch the TV on over HDMI-CEC. So it is
  written to the `lpm-reboot` mark (synced) before it goes out, goes out at most once an hour,
  and not again until the processor answered after the last one: an unanswered mark blocks
  every later reboot, so a bar that did not come back waits for its owner to power it off and
  on. It is never sent while `/mnt/nv` is the volatile fallback, where the mark would not
  survive. Silence is measured on the monotonic clock, so a clock step after a power cut
  (restored clock, then NTP) cannot fake it. Before the mark it writes the last 32 KiB of
  the log to `current-boot.log` itself, waiting at most 5 s: init keeps that tail only every
  15 minutes, and the bar reboot cuts the module's power. Not yet proven on the bar.
- The reader takes only frames addressed to the module: every frame from the processor on
  record has header `0x26` (2026-12-23 logs). The checksum holds for every rotation of a
  frame, and the processor repeats equal health asks, so after one lost byte the reader once
  took a rotation for a frame and kept to it: on 2026-12-23, leading multiroom, it read the
  asks as op `0x07`, answered none, and the processor gave the module up, twice in one
  evening (bar reboots after 28 and 71 minutes). A frame ends before a pause on the line
  (20 ms; the asks come seconds apart): bytes before a pause that make no frame, or that
  directly followed a frame, are dropped, so the next frame is read from its start; each
  resynchronisation logs `lpm reader skipped bytes`.
- The processor answers each activation from the module with 0x51 {source, 0, status}. A
  working bar answered status 1 and then 3; on the silent first boot after Bose's updater had
  installed SoundTap it answered 0 and nothing after it, and did not switch (2026-12-18). Stock
  ends every update with op `0x08`, SoundTap's installer reboots only the module, so the
  processor likely stays in its update state until its next reset. soundtapd logs every 0x51
  with its status. When the last activation of one of the module's own sources (its input or
  Bluetooth) got only status 0 for 10 s, and the processor has not switched by itself since,
  `/api/health` warns that the soundbar refuses SoundTap's input, and while the speaker plays a
  source of its own soundtapd sends the same `0x08`, through the same mark, as
  the run's one bar reboot: not in standby, not before the boot is confirmed (a cold boot in
  the first minute counts towards U-Boot's rollback), and not while a firmware operation holds
  the operation lock, which the silence reboot now checks too. Stock's update-state frames
  (0x83, 0x0c, 0xb1) stay unsent until an owner-approved test shows which one ends that state.
- Op `0xa4` with byte 5 = 1 (the power microcontroller's "module power on", which rearms the
  processor's watchdog) might bring the processor back without a reboot. It is unverified and
  not stock behaviour: soundtapd sends it only on `POST /debug/lpm/rearm` on the alpha image's
  loopback debug port, for an owner-approved bench test.
- Do not derive a fixed link timeout from an estimate; the processor's health cadence is recorded
  in the [install records](../hardware/install-records.md#soundtouch-300). Tests on the bar follow
  [the ST300 candidate validation](../hardware/hardware-test.md#soundtouch-300-candidate-validation).

## Code

- `app/internal/lpm/lpm.go`: the frames and checksum, `lpm.Link.Run` and the session that answers
  health requests and follows volume, source and keys.
- `app/internal/lpm/frames.go`: `lpmRadioStatusFrame` and the radio status loop (op `0x15`).
- `app/internal/lpm/state.go`: `lpm.New`, `lpm.Link`, the saved input, tone, HDMI/TV choice and
  standby as a source (`lpmPowerSource`).
- `app/cmd/soundtapd/home.go`: starts the link on the ST300.
- `app/internal/flash/recipes.go:InstallMainlineRecipes` and `os/installer/module/installer.c`:
  `bootdelay=-2`, on every model (ADR 0009).
- `os/board/common/dts/ti/omap/am335x-soundtap-st300.dts`: the ST300's device tree.
- `os/overlay/opt/soundtap/init/network.sh`: `start_wired` loads the rear Ethernet modules on the ST300.
