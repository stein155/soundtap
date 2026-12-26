# 0152. AirPlay speakers of other makers play along as outputs of the speaker that leads

Status: accepted — 2026-12-25

## Context

[ADR 0151](0151-other-snapcast-devices-in-a-group.md) lets other Snapcast devices play along
with a group, and left room for other kinds of device in the same list. Owners also want the
speakers they already have from other makers in a SoundTap group: AirPlay speakers first,
then Cast devices and Bluetooth speakers. None of those runs a Snapcast client, so the speaker
has to send to each in the device's own protocol, timed so that it sounds with the speakers.

The leader's own sound is already late by design: the Mixer's block sounds after the leader's
delay blocks and its sink (`chainReport`, ADR 0013), about a second, so that followers can play
it in time. An output that needs less than that between "sent" and "heard" can sound with the
group if it gets the block from a delay line tied to the same delay.

Classic AirPlay (RAOP) is enough for most AirPlay speakers of other makers: they announce
encryption type 0 or 4 (`auth-setup`), take uncompressed ALAC over RTP with the timing the
sender chooses, and need no pairing. Apple's own boxes and receivers that only take HomeKit
pairing need more, and come later.

## Decision

- **An output is the leader's.** soundtapd keeps a list of outputs of another kind in
  `outputs.json` on nv (`internal/outputs`): id, kind, name, last address, volume, mute,
  delay and whether it is on. A follower's outputs rest until it leads again. At most 4
  are on at once.
- **The mix, delayed in soundtapd.** The Mixer hands each block as mixed, before the speaker's
  own rate conversion and without an announcement, to `audio.MixTapper` (48000 Hz on every
  model). The outputs keep the newest 2.56 s in a ring and feed each session the block the
  leader sounds `raop.Latency` (750 ms) from now, plus the output's own delay (±1000 ms, set
  on its row): held back in whole blocks, with the rest told to the receiver as its lead. The
  hold moves only when the lead leaves 700 to 900 ms, so the leader's delay settling by a block
  repeats or skips nothing. The leader's sound delay comes from the chain meter's own window
  (`chainReport.SoundDelay`), and is 1 s until the chain is measured.
- **An output keeps the delay on.** An output that is on counts as a listener for the leader's
  delay (`playsAlong` in soundtapd): the delay is on while a Snapcast listener or an output
  plays along, so the watch's tick does not switch it off. The tap into snapserver is on only
  while a Snapcast listener plays along: an output takes the mix from the Mixer itself. The
  ST300's TV share into snapserver, which never reached outputs, follows listeners too. A
  speaker that plays only to an output is announced for Snapcast devices too, as for a listener
  (ADR 0151).
- **Classic AirPlay, in Go.** `internal/raop` sends RAOP: `OPTIONS`, `POST /auth-setup` for a
  receiver that announces type 4 (a random 32-byte key; nothing later depends on the answer),
  `ANNOUNCE` with uncompressed ALAC 44100 Hz 16-bit stereo and no key, `SETUP`, `RECORD`, the
  volume as `SET_PARAMETER`, `TEARDOWN`. Audio goes as RTP packets of 352 frames; a timing
  port answers the receiver's clock questions from the moment `SETUP` is sent; a control port
  sends the sync packet once a second (frame to NTP time, counted from the frames written on
  the monotonic clock and smoothed) and sends lost packets again from the last second, never
  more than were sent. The UDP ports drop every packet that does not come from the receiver.
  A receiver that wants a password or pairing is not offered. No package is added to the image.
- **Found while somebody looks.** soundtapd browses `_raop._tcp` through Avahi only while the Group
  page asks (`POST /api/multiroom/find`, a 30 s lease, a search every 10 s) or, while the speaker
  plays, an output that is on cannot be reached or is about to be called after 5 minutes without a
  search (ADR 0153). The searches for an output that stays away come ever less often, the pause
  doubling up to a minute, and start again at 10 s the next time the speaker plays. SoundTap
  speakers are left out by their AirPlay model, by the addresses of the speakers soundtapd knows
  and its own, and by the MAC in the receiver's name, at any address: the MAC device id a speaker
  reports in `/api/info` (`deviceId`), which the liveness probe of the speaker list reads anyway.
  Discovery's own id is the factory serial on most models, so it matches only on a speaker without
  one, such as the ST300. A speaker that said goodbye, went stale or misses its probes no longer
  counts. One that discovery learns of after a search found it, or that an older version kept,
  leaves the list and the outputs file by that MAC and is not dialled; a kept output is not
  forgotten for its address alone, which a speaker may have taken after a new lease, nor called
  there: it says unreachable until a search finds it elsewhere. Only private and link-local IPv4
  addresses are dialled. Nothing is kept until a row is switched on.
- **Rows like any other.** `GET /api/multiroom` gives each output as a row of kind `airplay`
  with `state` (idle, connecting, playing, unreachable, refused, busy, lost, moved; ADR 0153
  adds late and ADR 0154 phone) and `delayMs`.
  Switch, volume and forget are the calls ADR 0151 has; `PUT /api/multiroom/clients/{id}/delay`
  sets the delay. The volume is the receiver's own (RAOP volume, 0 mutes), and a session starts
  at the row's volume, 20 % for a new one. Forgetting an output needs no press on the speaker,
  as for a Snapcast device.
- **Released when idle.** A session closes after 3 s without a block (the Mixer rests 30 s
  into standby; a follower's outputs rest at once) or 2 minutes of digital silence, and opens
  again when sound comes; what the ring held before is never played. A receiver that closes
  the connection itself was taken by someone else: its row switches off and says so, and
  SoundTap does not take it back. A session the network ends (no answer to the keep-alive,
  the audio port refused) stays on and is tried again after 10 s, a busy receiver after 30 s.
  The pause doubles with each call in a row that fails, up to 2 minutes, and the log notes
  the first only: an output left on that stays away is not called every few seconds for as
  long as the speaker plays. It starts short again once the output plays, is switched on
  again, or a search finds it back.
- **Not while the ST300 shares its TV input.** That sound does not pass the Mixer; outputs get
  nothing then.

## Consequences

An AirPlay speaker of another maker that takes classic RAOP plays in time with the speakers when it
honours the sender's timing, which is what the protocol is for; the delay knob covers one that does
not. Each output costs a rate conversion to 44100 Hz and 1.4 Mbit/s of the leader's Wi-Fi. A
speaker that plays alone with an output on behaves like a leader: its own sound starts about a
second after play. An output that does not answer, gone from the network or switched off at the
wall, adds no delay while it is called again, and adds it once it plays again (2026-12-26): before,
it held the speaker's own sound about a second back for nothing. Announcements and the leader's own
mute reach outputs as they reach followers: not at all, and as silence. While only outputs play
along, snapserver gets nothing to read: it encoded the tap for nobody before, 13-15 % of a
single-core speaker's CPU, and fell up to 880 ms behind on a Wireless Link sending to an AirPlay
speaker (2026-12-26). CI proves the sender against a stand-in
receiver and against an unpatched classic shairport-sync (`make raop-check`), sample for sample;
receivers of other makers are proven by hand. Cast devices ([ADR
0153](0153-cast-devices-as-outputs.md)) and Bluetooth speakers ([ADR
0154](0154-bluetooth-speakers-as-outputs.md)) are outputs in the same list; receivers that play
only AirPlay 2 get the AirPlay 2 sender of [ADR 0159](0159-airplay-2-receivers-as-outputs.md).
