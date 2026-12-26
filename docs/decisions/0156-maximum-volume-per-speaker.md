# 0156. A maximum volume per speaker holds for every source, key and controller

Status: accepted — 2026-12-25

## Context

Owners want to keep a speaker from going loud: a child's room, a flat with thin walls, a
speaker by a bed. A limit in the web app alone does not do it, because the level is set from
many places: the web and mobile apps, Spotify Connect, AirPlay senders and the Home tile, a
phone over Bluetooth, UPnP, MQTT, presets, scenes, alarms, notifications, the group slider, the
speaker's own buttons, its IR remote, and on the SoundTouch 300 the soundbar's processor, which
its remote and the TV turn up by themselves.

Stock firmware has no such limit. Its volume `thresholdHigh` and `thresholdLow` in BoseApp's
per-product XML only bound the level a speaker wakes at; SoundTap already does that as the wake
bound (`SetWakeVolumeMax`, `SetWakeVolumeMin`), and in use the level goes past it.

## Decision

The speaker's state in soundtapd (`speakerstate.Speaker`) holds the maximum, and every level it
stores is held to it there. Every way of setting the level goes through that state, so no
source, key or controller is left out: the volume writes (`writeVolumeIf`, behind `SetVolume`,
`SetHeardVolume`, `SetUnmutedVolume` and `SetBluetoothVolume`), the volume keys, a
notification's own level, the start volume and the wake floor. The mixer, the soundbar's
processor, the host link and librespot all follow that state through the volume hooks, so they
get the held level too.

One that asks for more while the speaker already sits at the maximum is told the maximum: the
hooks fire even though the stored level did not change. Without that, the soundbar's processor
turned up by its own remote would play above the maximum, and Spotify's slider would stay where
it was dragged.

The maximum is the `maxVolume` setting, 1 to 100, and 0 (the default) is none. `PUT
/api/settings` sets it live and a lower maximum brings a louder level down at once; boot applies
it before the saved volume; backups carry it. `POST /api/volume` answers the level it set. The
speaker's settings page has a *Maximum volume* row with a switch, off by default, and a slider
while it is on; switching it on starts at 60.

The group slider's step to the followers is measured from the level last asked while the leader
sits at its maximum, as it already was at 100, so followers move by each step once. Each
follower holds its own maximum through its own API.

Alternatives that lost: holding the level in the mixer only would leave the stored level, the
apps and the soundbar's processor showing and playing a louder one. Checking in each handler (web,
AirPlay, Bluetooth, keys, LPM) would need a check in a dozen places and miss the next one.

## Consequences

- A new way of setting the volume is held to the maximum as long as it goes through
  `speakerstate`; nothing may write the level around it.
- Alarms and notifications play no louder than the maximum, also when they ask for more. An
  alarm's fade and the volume it gives back on dismiss count from the level it plays at.
- A raise on a muted speaker is measured by the level asked, so asking past the maximum
  unmutes at the maximum, as a raise below it does.
- The Home tile is sent the level heard after its slider asked for more.
- The volume of other Snapcast devices (ADR 0151) and of AirPlay, Cast and Bluetooth outputs
  (ADR 0152, ADR 0153, ADR 0154) is theirs: the leader's maximum does not hold them.

## Code

- `app/internal/speakerstate/sim.go`: `SetVolumeMax`, `topLocked`, the wake floor.
- `app/internal/speakerstate/backend.go`: `writeVolumeIf`, which holds every level and sets back
  who asked more.
- `app/internal/speakerstate/keys.go`, `backend_meta.go`: the volume keys and notifications.
- `app/internal/settings/settings.go`: `Audio.MaxVolume`.
- `app/internal/web/settings.go`, `volume.go`, `backup.go`: the setting, the answer of `POST
  /api/volume`, the restore.
- `app/internal/multiroom/followers.go`: `LeaderLevel`.
- `app/cmd/soundtapd/prefs.go`: `restoreAudioPrefs` applies it at boot.
- `app/frontend/src/components/organisms/settings/SpeakerSettings/groups.tsx`: `MaxVolumeRow`.
