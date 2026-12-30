# 0154. Bluetooth speakers and headphones play along as outputs, one role at a time

Status: accepted — 2026-12-25

## Context

[ADR 0152](0152-outputs-of-another-kind.md) made AirPlay speakers of other makers outputs of the
speaker that leads, and [ADR 0153](0153-cast-devices-as-outputs.md) Cast devices. The owner
asked for plain Bluetooth speakers as well: many homes have one, with nothing on it but
Bluetooth. Every SoundTap model with Bluetooth only takes sound today: bluez-alsa runs as an
A2DP sink, a phone is the source, and soundtapd's agent pairs a phone only inside the pairing
window ([ADR 0055](0055-household-token-and-windows.md),
[ADR 0114](0114-bluetooth-agent-in-soundtapd.md)). Sending is the same stack with the roles
turned around: bluez-alsa's `a2dp-source` profile encodes SBC and offers a PCM per connected
speaker, which hands a pipe to whoever opens it. The controllers in the speakers do not care
which side of A2DP the host plays; one radio does have one air time, shared with Wi-Fi.

## Decision

- **Bluetooth speakers and headphones are outputs of kind `bluetooth`**, with the same row,
  switch, volume, mute, delay and states as the other kinds, in the same `outputs.json`, under
  the same limit of four on at once. A row's id is `bluetooth-` and the device address in
  lower-case hex. Only a model with Bluetooth (its source list holds `BLUETOOTH`) and a running
  agent offers them; elsewhere the search answers 404 and the page shows no search.
- **One Bluetooth output at a time.** A second one cannot be switched on beside the first
  (409): one radio, one stream, and the Wi-Fi keeps its share.
- **One role at a time, and the phone comes first.** While Bluetooth is the speaker's source
  (a phone plays to it), a Bluetooth output that is on rests: its session is closed, the row
  says `phone` ("Paused while a phone plays over Bluetooth"), and it plays again when the source
  changes. Sending the phone's music back out over the same radio would halve both links, and
  the speaker that plays the phone is the one the owner chose. An output plays only while the
  speaker plays something else: a phone that is started then takes the speaker once its stream
  carries sound, as it takes any source that plays, and the output rests; its stream alone,
  without a play, is refused, as is a started phone that streams only silence.
- **The source role only when it is needed.** soundtapd writes the kept Bluetooth outputs to
  `/mnt/nv/soundtap/bt-outputs`, one address a line, and removes the file when there are none.
  bt.sh starts bluez-alsa with `-p a2dp-sink -p a2dp-source` while the file names a device,
  and with `-p a2dp-sink` alone otherwise, as every speaker ran before. When the file changes
  it starts bluez-alsa again with the other role, but never while a phone streams or Bluetooth
  is selected: the restart waits until then. bluetoothd keeps running: a device that was found
  but not yet paired lives only in its memory. A phone that is only connected loses its audio
  link and comes back. A dial waits up to 30 s for the role and is tried again 30 s later.
- **Found when the owner asks.** *Add a Bluetooth speaker* on the Group page has the speaker
  search for 15 s, classic Bluetooth only (A2DP is not on Low Energy). Devices that offer the
  A2DP sink, or call themselves audio devices before they say what they offer, and are not
  paired, are rows for 30 s, as long as BlueZ remembers a device it found. Nothing searches on
  its own: a search takes the radio.
- **Pairing without a press.** Switching a found row on pairs it from soundtapd at once, also
  while nothing plays, and while a phone plays to the speaker (the one use of the radio then;
  the device rests for the phone once paired): BlueZ forgets a found device 30 s after the
  search. For that one device, for one minute, the agent answers yes without a pairing window
  (`Expect`): the confirmation, the authorization and the audio profiles, and `0000` to a
  device that asks for a PIN, which is what a speaker without a keypad expects. Any other
  device is still refused outside the window, so the speaker cannot be paired from outside the
  home this way, and is never made discoverable for it. The device is trusted, so it may
  connect back by itself, and the A2DP sink profile is connected once there is music. A row
  forgotten while it pairs is unpaired again when the pairing ends. A kept device that a new
  search lists is not paired, for instance one that had left pairing mode when it was switched
  on: while it is on, it is paired again at once, while BlueZ knows it, whatever pause its
  failed calls had grown to; a Bluetooth session marks it paired, as its dial pairs it. The
  owner already picked the device on the Group page, which only the home network reaches; a
  phone still pairs only in the window.
- **An output is no phone.** The agent, bt.sh and bt-ctl.sh leave a kept output out of what
  they do for phones: it takes nothing over and is never taken over (a newer phone
  takes over an older one), its link does not select Bluetooth or count as the phone that
  plays, *Forget all* and the eight-pairing limit leave it, selecting Bluetooth does not call
  it, leaving Bluetooth does not drop it, standby after a phone left and auto-off do not take
  it for a connected phone, and `/api/bluetooth` does not list it.
- **Forgetting needs no press**, owner decision: *Forget* on a Bluetooth row that is off stops
  it, removes it from the list and unpairs it; a found row that was never paired just leaves
  the list. `POST /api/bluetooth/forget` answers 404 for an output: it is forgotten from its
  row.
- **The stream.** The mix as the Mixer hands it over, 48000 Hz 16-bit stereo, scaled in
  soundtapd to the row's volume on the speaker's own volume curve, and written to bluez-alsa's
  pipe without waiting. bluez-alsa picks 48000 or 44100 Hz with the device; at 44100 the
  session converts. The pipe holds at most 100 ms: a block that would stand behind more is
  dropped, so a mix whose clock runs a little fast never piles up. The device's own volume is
  left where it is.
- **In time, by bluez-alsa's word.** The delay line holds a block back for what is left of the
  leader's delay after the device's buffer, which bluez-alsa reports as the PCM's `Delay`, or
  200 ms while it reports none; the row's delay slider sets the rest, as on an AirPlay row.
- **Gone is lost.** A device that is switched off, goes out of range or is taken by another
  source ends the PCM; the session ends as hung up and the row switches off with "stopped by
  the device". One that does not answer a call is tried again after 30 s while the speaker
  plays, then less often, up to every 2 minutes (ADR 0152): each call pages on the radio the
  Wi-Fi shares. One that will not pair, or whose PCM is not one the speaker can play,
  switches off as refused.

## Consequences

A Bluetooth speaker plays with the group, a little behind or ahead until its delay is set,
without anything added to the image: BlueZ and bluez-alsa were there already. The speaker's
bluez-alsa restarts once when the first output is kept and once when the last is forgotten;
bt.sh starts it again if it does not come back, under the restart budget it keeps for
bluetoothd. While an output plays, a phone cannot also play to the speaker, and while a phone
plays the output rests. When bt.sh restarts a bluez-alsa that died while an output plays, the
output's stream breaks as it would when the device goes, so the output is switched off as lost
and the owner switches it on again. Telling the two apart needs bluez-alsa's bus name tracked
next to the stream, and the broken stream can come before the name goes; that is left until a
restart under a playing output is seen. If `outputs.json` is lost or set aside while BlueZ keeps an output's
pairing, that device is a trusted phone again: it counts toward the eight and can be taken
over, until the owner forgets it or adds it again. CI covers the D-Bus side against a stand-in
BlueZ and bluez-alsa (`internal/btout`), the agent's exemptions (`internal/bluez`) and the
shell side (`os/tests/playback`); pairing, the role restart and the sound of a real device are
left to the hand tests ([hardware test](../hardware/hardware-test.md), D 9).
