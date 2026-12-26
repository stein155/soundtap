# 0147. A speaker keeps a list of alarms, each with its own days, sound and volume

Status: accepted — 2026-12-24

## Context

A speaker had one alarm: a time and a preset, every day, at the volume the speaker happened to
be at ([ADR 0029](0029-speaker-side-timers-and-household-prefs.md)). Waking at seven on workdays
and later at the weekend took changing it twice a week, and a speaker turned down in the evening
woke nobody in the morning. A phone's clock has a list of alarms, and that is what owners expect.

## Decision

Each speaker keeps a list of up to 32 alarms in its settings file (`alarms`) and acts on them
itself, with every phone asleep. An alarm has:

- a time and the days it comes back on. Without days it goes off once: the speaker gives it the
  date its time next comes round, and switches it off after it went off or when that day passed
  without power;
- what it plays: a preset, or an item of its own (a TuneIn station, something from Spotify) that
  is on no preset. An alarm whose preset was cleared plays the first preset there is;
- a volume. The speaker's own level comes back when the alarm is dismissed. With `fadeMinutes`
  the alarm starts at 3 and climbs to its volume over those minutes;
- a name, optional.

An alarm wakes its own room only (owner, 2026-12-26). With *keep groups* on, a follower parked in
standby joins its leader as soon as the leader plays, and outputs left switched on (ADR 0152) open
again as soon as it sounds; an alarm on a speaker that led a group the evening before woke the
whole group. While the speaker plays what its ringing alarm started, or its tone, `GET /api/now`
says `alarm: true`, as `/api/events` does: a parked follower does not join it by itself, and the
outputs hold. The Home and Group pages show such a follower as a room of its own meanwhile, not as
playing along. Half of a stereo pair is the same room and joins. Adding a speaker by hand still
works, and a follower that already played along when the alarm went off plays on; the outputs
hold either way. The tone of
an alarm that started nothing sounds over the source the speaker woke into, which counts as the
alarm's. Another source or standby ends it for good: going back to the alarm's source later does
not bring it back. Another station on the alarm's own source does not end it: the owner said
another source. A follower or leader from before this change joins as before, and so does a bar
that rebooted when its run did not read (ADR 0029's replay only). Other Snapcast devices (ADR
0151) are not held: one plays only while its own app or snapclient is connected.

The rest of ADR 0029's alarm holds for each of them: the 20-second check, the time zone, the
nights a clock changes, and the beeps when nothing plays after a while. Of several alarms at one
time the first plays; the others count as gone off with it.

The API is a list with an id per alarm (`/api/devices/{device}/alarms` and `/{id}`), each saved
on its own, so two phones that change different alarms do not undo each other. `alarm` in
`/api/settings` stays: it shows and sets the first alarm on a preset, for an app from before the
list, and it is what an older build reads after a rollback. The alarm a speaker had becomes the
first of the list, for every day.

The page asks three questions for a new alarm, one a screen (when, what, how loud), and folds
the soft start and the name away under Advanced.

Alternatives that lost:

- One form with everything on it: too much on one screen, most of it left alone.
- Snooze and holidays: the speaker has no key that says snooze, and an alarm is switched off in
  one tap.
- The whole list in `PUT /api/settings`: the last phone to save would win over the others.
- One list for the household: any speaker must work alone (ADR 0029), and an alarm belongs to
  the room it wakes.

## Consequences

- An alarm no longer depends on the volume left behind the evening before.
- An older SoundTap after a rollback knows the first alarm on a preset only, and lets it go off
  every day.
- A page newer than the speaker it shows only switches that speaker's one alarm, and says to
  update it.
- A new kind of sound (a podcast) is a new `source` of an alarm's item, not a new sort of alarm.

## Code

- `app/internal/settings/alarms.go`: `WakeAlarm`, `Settings.WakeAlarms`, `SetWakeAlarms` and
  `SetFirstAlarm`.
- `app/internal/web/alarm.go`: `checkAlarm`, `alarmsAt` and `startAlarm`;
  `app/internal/web/alarm_volume.go`: `alarmVolume` and `alarmFade`;
  `app/internal/web/alarms_api.go`: the routes.
- `app/internal/web/alarm.go`: `AlarmSounds`; `app/internal/multiroom/group.go`: `matchLeader`;
  `app/cmd/soundtapd/outputs.go`: the outputs' `Hold`.
- `app/frontend/src/hooks/useAlarms.ts`, `app/frontend/src/lib/alarms.ts` and
  `app/frontend/src/components/organisms/settings/AlarmSettings`.
