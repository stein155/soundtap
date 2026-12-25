# 0155. The sleep timer fades out the whole group over its last half minute

Status: proposed — 2026-12-25

## Context

The sleep timer ([ADR 0029](0029-speaker-side-timers-and-household-prefs.md)) runs on the
speaker, survives a closed page and a reload, and on expiry does what `POST /api/stop` does. The
music then stops mid-sentence at full volume, which wakes the person it was set for. The Bose stock
firmware had no sleep timer to compare with: neither its BoseApp nor its web resources carry one.

In a group the UI already sets the timer on the leader, and the leader's standby already takes the
group with it: followers are released, or with *keep groups* follow it into standby
(`WatchLeaderPower`). The leader's volume does not reach its followers' sound on every model,
though: where the master volume sits in the codec DSP, the snapserver tap carries full scale.

## Decision

The sleep timer fades out over the last 30 seconds before it turns the speaker off.

- The timer's first attempt starts 30 s before its end (`sleeptimer.Timer.Set`'s lead); the API
  still shows the end itself, so the countdown on the page does not change.
- The leader turns its own volume down in a straight line to 0, a step a second, and each follower
  it streams to the same way from that follower's own level (`POST /api/volume` with the
  forwarded-volume header, as the group slider sends). A muted speaker, one at 0 and a follower that
  does not answer are left alone.
- Then standby, exactly as before, for the leader and so for the group.
- However the timer ends -- its standby, any other standby, a cancel, a new timer, or its attempts
  running out -- each faded speaker gets back the level it had, unless someone set another or muted
  it meanwhile. The next morning starts at the evening's level, not at 0.
- Somebody who sets the leader's volume or mutes it during the fade takes over: the fade stops, the
  timer still ends at its time.
- Durations stay 15, 30, 60 and 90 minutes in the UI, 1 to 240 in the API. State stays in
  soundtapd's memory: a reload shows the timer, a reboot ends it.

Alternatives that lost: fading only the leader (followers on a codec-volume leader keep full
volume, and the group does not end together); fading in the snapserver stream (one code path, but
a follower muted or turned down by hand would come back louder after the timer); an *end of the
episode or track* choice (TuneIn streams have no end, and an episode's end moves with a pause or a
seek; left for the owner to ask for).

## Consequences

- The last 30 seconds of a timer change the volume visibly on every page and sender (AirPlay,
  Spotify), with origin `sleep` in the log; the level comes back after standby.
- A follower someone turns by hand during the fade is turned down again by the next step.
- A volume write lands on a speaker in standby when the level is given back. That stores the level
  and does not wake it.

## Code

- `app/internal/sleeptimer`: `Timer.Set` with a lead, `FadeLevel`.
- `app/internal/web/sleep_fade.go`: `fadeOut`, `fadeStep`, `restoreSleepFade`;
  `app/internal/web/sleep.go`: `sleepExpired`, `postSleep`, `standbyHappened`.
