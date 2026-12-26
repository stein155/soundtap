# 0155. The sleep timer fades out the whole group over its last half minute

Status: accepted — 2026-12-26 (proposed 2026-12-25)

## Context

The sleep timer ([ADR 0029](0029-speaker-side-timers-and-household-prefs.md)) runs on the
speaker, survives a closed page and a reload, and on expiry does what `POST /api/stop` does. The
music then stops mid-sentence at full volume, which wakes the person it was set for. The Bose stock
firmware had no sleep timer to compare with: neither its BoseApp nor its web resources carry one.

In a group the UI already sets the timer on the leader, and the leader's standby already takes the
group with it: followers are released, or with *keep groups* follow it into standby
(`WatchLeaderPower`). The leader's volume does not reach its followers' sound, though: on every
model the snapserver tap, like the mix for AirPlay, Cast and Bluetooth outputs, carries the music before the
leader's volume.

## Decision

The sleep timer fades out over the last 30 seconds before it turns the speaker off.

- The timer's first attempt starts 30 s before its end (`sleeptimer.Timer.Set`'s lead); the API
  still shows the end itself, so the countdown on the page does not change.
- The leader turns its own volume down in a straight line to 0, a step a second, and each follower
  it streams to the same way from that follower's own level (`POST /api/volume` with the
  forwarded-volume header, as the group slider sends). AirPlay, Cast and Bluetooth outputs that are on and
  other Snapcast devices in the group go down the same way by their own volume, as the Group page
  sets it (`PUT /api/multiroom/clients/{id}/volume`), and get it back under the same rules as a
  follower. A muted speaker or device, one at 0 and a follower that does not answer are left
  alone.
- Then standby, exactly as before, for the leader and so for the group.
- When the timer has turned the speaker off, or another standby, a cancel or a new timer ended
  it, each faded speaker gets back the level it had, unless someone set another meanwhile. The
  next morning starts at the evening's level, not at 0. A timer whose standby attempts all fail
  leaves the music faded rather than turning it up again at night; the next standby or timer gives
  the levels back.
- Somebody who sets the leader's volume or mutes it during the fade takes over: the fade stops, the
  timer still ends at its time. The leader's writes are a compare-and-set that never lifts a mute
  (`speakerstate.Speaker.SwapVolume`), so a level or mute set between the fade's read and its
  write wins, and a leader muted during the fade gets its level back and stays muted.
- A follower is read back before each step and drops out of the fade once someone sets or mutes
  it. A muted follower is not given its level back, because a higher level over the API would lift
  its mute; it keeps the level the fade reached.
- Durations stay 15, 30, 60 and 90 minutes in the UI, 1 to 240 in the API. State stays in
  soundtapd's memory: a reload shows the timer, a reboot ends it. The level each speaker saves
  for its next start is the one from before the fade while the fade's level stands
  (`web.Server.VolumeToSave`; a follower gets its own with each step, in the
  `X-SoundTap-Sleep-From` header), so a restart or a power cut during the fade does not bring
  a speaker back at a faded level or at 0.

Alternatives that lost: fading only the leader (followers, outputs and other devices keep full
volume, and the group does not end together); fading in the snapserver stream (one code path, but
a follower muted or turned down by hand would come back louder after the timer); an *end of the
episode or track* choice (TuneIn streams have no end, and an episode's end moves with a pause or a
seek; left for the owner to ask for).

## Consequences

- The last 30 seconds of a timer change the volume visibly on every page and sender (AirPlay,
  Spotify), with origin `sleep` in the log; the level comes back after standby.
- A follower can still be set by hand between the fade's read and write and be turned down once
  more; the follower API has no compare-and-set.
- A volume write lands on a speaker in standby when the level is given back. That stores the level
  and does not wake it.
- An output or another Snapcast device keeps its level where it is stored (`outputs.json`,
  snapserver's own file), so a power cut during the fade, or a restore that does not reach it,
  leaves it at the faded level until someone raises it; a Cast device at 0 is muted on the
  device itself.
- After standby an output or device gets its level back 10 s later, not at once: it plays the
  mix a second or more late and would otherwise play the last of the music at its old level.
- Only a level or mute set through SoundTap takes an output out of the fade: SoundTap does not
  read an AirPlay or Cast device's own volume back, so one turned down with its own buttons or
  app is set again by the next step and given its level back after standby. A Bluetooth
  output's level is SoundTap's own gain on the samples: the fade never sets the device's own
  volume, and its own buttons neither take it out of the fade nor are touched by it.
- The leader's maximum volume does not hold outputs and other devices
  ([ADR 0156](0156-maximum-volume-per-speaker.md)); the fade only turns them down.

## Code

- `app/internal/sleeptimer`: `Timer.Set` with a lead, `FadeLevel`.
- `app/internal/speakerstate/backend.go`: `Speaker.SwapVolume`.
- `app/internal/web/sleep_fade.go`: `fadeOut`, `fadeStep`, `restoreSleepFade`;
  `app/internal/web/sleep.go`: `sleepExpired`, `postSleep`, `standbyHappened`.
- `app/internal/web/sleep_fade_devices.go`: `stepDevices`, `restoreDevices`.
