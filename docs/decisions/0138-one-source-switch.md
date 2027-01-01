# 0138. One source switch in soundtapd owns the bus handoff and the selected source

Status: accepted — 2026-12-02 (proposed 2026-12-01)

## Context

Every source writes the same bus ([ADR 0012](0012-single-dac-writer.md)): soundtapd's own
decoder (radio, UPnP), the AUX capture, a follower's snapclient, librespot, shairport-sync and
bluealsa-aplay. Two writers at once chop each other into a crackle. Until now a source change
had no single place to go through. The web API's claims ran the receivers' preempt, the
player loop ran it a second time once it saw the new state, a preset or a key ran only the
second, and each source yielded in its own way. Bluetooth did not yield at all, which gave the
crackle on a switch from a phone to Spotify on 2026-12-01. An audit found three more writers
that only stopped once their own loop noticed the new state.

The selected source also lived in more than one place. soundtapd kept it in its state, wrote
a `bt-selected` marker for bt.sh, and each yield reasoned about which of the two preempts of
one change it was in. A marker that lagged the state is how the Bluetooth auto-switch and the
follower re-set races came about.

## Decision

`sourceSwitch` in soundtapd (`app/cmd/soundtapd/source_switch.go`) is the one owner of a
source change. `Handoff(previous, next)`:

1. runs one handoff at a time, so a rapid second switch waits until the first is over;
2. publishes `next` as the selected source, before anything is stopped, so a script woken
   by the stop already reads where the speaker is going;
3. runs the previous source's stop hook (`supervise.Processes.Preempt`): the decoder is
   killed and waited for, the capture ended, snapclient restarted as the anchor, librespot
   paused, shairport-sync stopped (left running when its stream stopped and its sender
   closed its connection: nothing plays over it, and a restart refused a sender connecting
   in that second; a closed connection alone does not count, as a remote-control-only one
   from a sender that still streams closes the same way),
   bluealsa-aplay reaped by bt.sh;
4. waits, bounded at one second, until nothing writes the bus (the Mixer's source bytes stand
   still for 100 ms), unless the previous source was standby;
5. returns: only now may the next source write.

Every path goes through it. The web API's claims call it before the state changes, the player
loop calls it before it starts a decoder, and `sourceSwitch.follow` calls it for every source
change the speaker's state shows, which covers presets, keys and releases to standby. A change
reaches it more than once; only the first stops anything, so a later one cannot wait out the
new source's own audio.

The switch is the only writer of `/run/soundtap/selected-source`, the selected source on one
line, replaced whole. Scripts read that file and keep no selection markers of their own: bt.sh
routes a phone only while it reads `BLUETOOTH`, and is woken on every change. A marker that
reports what a script itself runs (`bt-routed`, written by bt.sh while bluealsa-aplay runs) is
the writer's own state, not the selection, and stays.

Lost: an HTTP endpoint for the scripts to ask the daemon. bt.sh polls in a shell loop and
would add a request per pass; a file read is free and the daemon is still its only writer.
Lost too: moving the selected source out of `speakerstate` into the switch. That is the
whole web API and every key; it is the next step, not one to take before 1.0.

## Consequences

- One place to reason about two writers on the bus, and one test per rule: every source
  kind goes through the switch, rapid switches run one at a time, and no source starts
  while the one before still writes the bus.
- A switch away from a playing source costs up to 100 ms more, the bus wait, which Spotify and
  Bluetooth already paid.
- The selected source a script reads can briefly name the source a claim is switching to
  before the speaker's state does; a claim that then fails leaves it there until the next
  change. A script must act on the file only to stop or start its own writer.
- `speakerstate` still holds the source and is changed from many places; the switch follows
  it. A change that comes and goes between two looks of the follow loop (A, B, A) is seen as
  none, as the player loop already saw it. Moving the source itself behind the switch removes
  that and is left for after 1.0.
- The web API's `POST /api/source` claims are not serialized with each other, only with the
  switch; two receivers claiming in the same instant still race on the state, as before.

## Code

- `app/cmd/soundtapd/source_switch.go`: `sourceSwitch.Handoff`, `sourceSwitch.follow`,
  `writeSelectedSource`, `wireSourceSwitch`.
- `app/cmd/soundtapd/wiring.go`: the web API's `SourceChanging` hook.
- `app/internal/player/player.go`: `Config.Handoff`.
- `app/cmd/soundtapd/bt_follow.go`: `yieldBluetooth`, `followBluetooth`.
- `os/overlay/opt/soundtap/bt.sh`: `bt_selected`.
