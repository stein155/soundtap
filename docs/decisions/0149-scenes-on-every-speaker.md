# 0149. Every speaker keeps the household's scenes and can start one by itself

Status: accepted — 2026-12-24

## Context

Playing 538 softly in the living room and the kitchen took picking a speaker, a station, the
speakers to add and a volume for each, every time. Owners want that in one tap, and on a preset
key of the speaker too, where there is no phone.

There is no household master ([ADR 0029](0029-speaker-side-timers-and-household-prefs.md)): any
speaker can be off, and what is left must work.

## Decision

A **scene** has a name, one thing to play (a TuneIn station, the owner's own stream, something
from Spotify or a podcast) and the speakers that take part, each with its volume. Of a podcast it
plays the newest episode not heard yet, as an alarm does
([ADR 0148](0148-podcasts-by-feed-on-every-speaker.md)).

**Every speaker keeps the whole list**, up to 32 scenes, in `scenes.json`. A change goes to the
others at once, and a speaker that was away gets it within half a minute of its return. Per scene
the newest change wins. A deletion is a change like any other, so a speaker that was off does not
bring a deleted scene back. Two speakers whose lists agree send each other nothing.

**The speaker that is asked starts it**, by its key or by the page, also when it takes no part
itself. It asks every speaker what it does now, and then uses the requests a page would make:

- One of the scene's speakers plays the music and the others join it. When the music comes
  from Spotify, a speaker that is linked to Spotify leads, since no other can start it. Then a
  stereo pair leads, because it cannot join; then the one most of the others listen to already;
  then the speaker that was asked (2026-12-26: before, a pair led a Spotify scene even when
  another speaker was linked and the pair was not, and the scene did not play). The second
  speaker of a pair never leads, even linked to Spotify when the first is not: the pair's
  presets and alarms are the first speaker's, and a failed start would leave the pair split.
- A Spotify scene none of whose speakers is linked to Spotify names each of them with the reason
  `spotifyNotLinked`, and the app says to pick one in the Spotify app.
- Half of a stereo pair brings the other half along, at the same volume
  ([ADR 0107](0107-stereo-pair-acts-as-one-speaker.md)).
- A speaker of the scene that listens to another leaves that group. The group plays on.
- Of the speakers linked to Spotify, one whose account opens the scene's playlist leads: with
  two accounts, a private playlist only one of them keeps plays from that one (2026-12-26). Each
  linked speaker is asked for the playlist as the scene starts.
- Speakers that listen to one of the scene's and take no part are let go first, and play on
  together, at their own volume, when they heard a radio station. One that does not leave is
  asked once more. The first that can start the station does, and the others join it, each by
  itself.
- A speaker that does not answer, or does not join, is left out. The rest starts, and the page
  names who is missing.
- Starting another scene ends one that is still starting. The speakers that one let go still
  start their station again, except those the new scene takes.

**A scene can be put on a preset**, which is a second, optional step. Such a preset has the source
`SCENE` and the scene's id as its location. It takes the scene's name and picture, so the
SoundTouch 20's display, Home Assistant and an app that knows no scenes show it as any preset.
The preset follows the scene when that changes, and is cleared when the scene is deleted. Only a
key or a tap starts it: a speaker that is switched on, and AirPlay's next and previous, skip it.
An alarm on that preset plays the scene's music on its own speaker, at the alarm's volume.

Alternatives that lost:

- Scenes on the speaker they were made on: its key works, and no other one's.
- Scenes in the app: a key needs a phone, and the web page has other scenes than the app.
- A sleep timer in a scene: a scene says how something starts, and the timer is one tap away.
- An icon and a colour to choose: one more question before the first scene works.
- One request that has each speaker set itself up: speakers on an older SoundTap could not take
  part.

## Consequences

- A speaker that listened to one of the scene's and takes no part goes silent when:
  - it heard Spotify, AirPlay, Bluetooth, AUX or the TV: that sound came through the speaker the
    scene took;
  - it heard a media server: a speaker reports the track and not the folder it came from, so the
    music would start that track over and stop after it;
  - it heard a podcast: how far that got is kept, so the show goes on from there when it is asked
    for;
  - the station was paused, or the speaker the scene took did not report which station it was;
  - it can neither start the station nor join one that did, within the 25 seconds a start takes;
  - it did not answer when the scene started, so the scene did not know it listened. It hears the
    scene for as long as it stays in the group.
- One that does not leave when asked twice may hear the scene instead, or go silent.
- Two stereo pairs cannot play one scene; the second is named as not playing along.
- A Spotify scene with a speaker linked to Spotify and a stereo pair that is not plays on the
  linked speaker; the pair, which cannot join it, is named as not playing along.
- A speaker that was off for more than a hundred deletions brings the oldest of them back.
- Two changes to one scene at the same moment on two phones: the last one stays, whole.
- The order of two changes made on different speakers follows their clocks. A change always
  counts as newer than what that speaker held, so a wrong clock cannot lock a scene.
- A speaker does not take a change stamped more than a day ahead of its own clock, and drops
  one it took before its clock was set: every later change would have to count up from it.
- A speaker on an older SoundTap takes part, but keeps no scenes. Its page shows none.
- After a rollback the older SoundTap keeps the preset and cannot play it.

## Code

- `app/internal/scenes/scenes.go`: `Store`, `Record` and `Merge`; `app/internal/scenes/plan.go`:
  `Start`, who leads, joins and is let go.
- `app/internal/web/scenes_api.go`: the routes; `app/internal/web/scenes_sync.go`: `syncScenes`;
  `app/internal/web/scenes_start.go`: `runScene`; `app/internal/web/scenes_playon.go`: `letGo`;
  `app/internal/web/scenes_presets.go`: `storeScenePreset` and `followScenePresets`.
- `app/frontend/src/components/organisms/Scenes`, `app/frontend/src/hooks/useScenes.ts` and
  `app/frontend/src/hooks/playback/scenes.ts`.
