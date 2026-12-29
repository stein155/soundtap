# 0139. The Apple Home tile shows and steers the speaker's own sources through a MediaRemote relay

Status: accepted — 2026-12-21 (proposed 2026-12-04)

## Context

The speaker is in the Apple Home app as an AirPlay 2 receiver: shairport-sync's AirPlay 2 mode
does the HomeKit pairing, and soundtapd follows shairport's `pvol` so the AirPlay picker,
Control Center and the phone's volume keys set the master volume. The Home tile was left as it
was: no transport buttons and no accurate playback state, on the belief that only certified
receivers get them.

A proof of concept on 2026-12-03 showed otherwise for what the speaker plays itself. An AirPlay
2 receiver that advertises status flag `0x800` (supports relay) gets a remote-control-only
connection from iOS: a `SETUP` for a type-130 stream with no audio and no seed. On it iOS speaks
MediaRemote (MRP), Apple's now-playing protocol, as `POST /command` bodies (a binary plist
`{params: {data}}` holding length-prefixed protobuf messages). A receiver that answers with
device info, a now-playing state and command results gets a working tile and Control Center
entry: title, station or artist, cover, duration and position, play/pause, next/previous, seek
and volume. Two details decide whether iOS
listens: replies go out as `POST /command` on the event channel and carry the `X-Apple-StreamID`
of the relay stream (untagged ones are ignored and the tile hangs on "Connecting"), and the flag
must stay set while the speaker is paused, or the controls vanish on pause.

shairport-sync 5.6 already sets up the type-130 stream and passes `/command` bodies to the
metadata pipe, but has no way to answer on the event channel and sets `0x800` only during an
AirPlay session (`home_relay_flag`).

## Decision

The tile shows and steers the speaker's own sources (radio, Spotify, Bluetooth, DLNA, AUX)
whenever the speaker is not playing AirPlay, in standby too. During AirPlay the sender shows
its own now playing, as before.

The work is split along the existing seam. A small patch to shairport-sync carries the
transport only: it marks a seedless type-130 stream as a relay stream, posts whatever soundtapd
writes to every relay stream on the event channel with the stream id, and sets or clears `0x800`
in its Bonjour TXT record when soundtapd says so. soundtapd talks to it over a FIFO,
`/tmp/shairport-sync-mrp`, in frames of a kind byte, a big-endian 32-bit length and the payload:
`F` with one byte sets the flag, `M` carries MRP messages. What iOS sends comes back through the
metadata pipe soundtapd already reads (`ssnc`/`copl`). The patch is behind a new general
setting, `home_mrp_relay`, off by default like the other `home_*` settings; SoundTap's
`shairport-sync.conf` turns it on.

soundtapd holds all MRP logic in `app/internal/mediaremote` (encode and decode, no protobuf
library) and the bridge in `app/cmd/soundtapd/airplay_mediaremote.go`. The now-playing state
comes from the same enricher as `/api/now`. A radio station shows as "Preset N · station" when
it is a preset, and next and previous step through the presets that hold a station, wrapping
round; a Spotify preset does the same. In standby the tile offers the last preset played,
paused: play starts it and next and previous start the one after or before it. Other sources
use the speaker's transport keys; seek goes to Spotify or the DLNA
renderer; volume goes to the master volume.

### Volume

The tile shows a slider only when the speaker announces volume control, and none showed.
The proof of concept sent `VOLUME_CONTROL_AVAILABILITY` with *both* absolute and relative control
and never saw the iPhone send `SET_VOLUME`; patch 0006 then removed `volumeControlType` from
`GET /info`, which shairport-sync documents as 0 meaning no volume controls. Three things are
announced now:

- `GET /info` carries `volumeControlType` again (patch 0013).
- The state push carries `VOLUME_CONTROL_AVAILABILITY` and `VOLUME_CONTROL_CAPABILITIES_DID_CHANGE`
  for the speaker's output device, both *absolute* only: SoundTap does not act on relative steps
  (HID volume keys), so it does not claim them. A `GET_VOLUME_CONTROL_CAPABILITIES` is answered
  with the announcement again.
- `VOLUME_DID_CHANGE` follows every change of the master volume, whoever made it.

A `SET_VOLUME` sets the master volume for every source, as the speaker's keys do
(`SetHeardVolume`, the level the tile was shown, 0 while muted). The same level or a lower one on
a muted speaker keeps the mute; a higher one is the owner turning it up and ends it. A level
outside 0 to 1 is clamped, and a message that is not a number is ignored. A message the bridge
does not know is logged at info level with its type, so a run on a phone shows what else the tile
asks for.

That was not enough: iOS drew the bar without a knob. iOS keeps the level, whether it can be set
and how per output device, so the state push also carries `UPDATE_OUTPUT_DEVICE` with a descriptor
(the device id the volume messages use, the level, `isVolumeControlAvailable`, `volumeCapabilities`
absolute), and the answer to `GET_VOLUME_CONTROL_CAPABILITIES` does too. With it the Home tile's
slider is live and sends `SET_VOLUME` (message type 51) with the output device's level, as proven
on the iPhone on 2026-12-14. No `SET_PARAMETER` is involved.
Any AirPlay client that has paired, a transient one included, can post MediaRemote messages
and so start a preset or set the volume: no more than streaming audio to the speaker allows.

Alternatives that lost:

- **All MRP in shairport-sync.** C protobuf code in a patch we carry against every upstream
  release, and shairport would need SoundTap's now-playing and presets.
- **A HAP accessory beside shairport.** The Home app renders no HAP speaker service, which is
  why SoundTap has none; the relay rides on the AirPlay accessory already in the home.
- **Showing the presets as a queue.** Tried in the proof of concept: iOS shows no queue for
  this kind of receiver.

## Consequences

- The tile and Control Center work for what the speaker plays itself, with no MFi certificate.
  During AirPlay playback the sending device shows and controls what plays (its own now playing,
  with play/pause, skip and the time bar), and volume from the AirPlay picker, Control Center and
  the phone's keys reaches the speaker.
- SoundTap carries eleven patches on shairport-sync for the tile (`os/package/soundtap-shairport-sync`,
  the `apple-home` ones), about 460 added lines, most in `rtsp.c`; an upstream bump must
  re-apply them.
- MRP is undocumented. Field numbers come from pyatv's published definitions; an iOS release
  can change what it asks for. The bridge acknowledges messages it does not know so iOS does not
  wait on them.
- The bridge drops frames while shairport-sync is not reading the FIFO (AirPlay turned off);
  it resends the flag each time shairport opens it. A restarted shairport-sync opens the FIFO
  whose write end the bridge still holds, so the bridge watches for its last reader leaving
  (`POLLERR`) and reopens; shairport-sync reads the FIFO only once `mdns_register` has returned.

## Code

- `os/package/soundtap-shairport-sync/0002-apple-home-mediaremote-relay.patch`: the relay stream,
  the FIFO reader and the `0x800` flag, behind `home_mrp_relay`.
- `app/internal/mediaremote`: `Decode`, `DeviceInfo`, `States`, `CommandResult`.
- `os/package/soundtap-shairport-sync/0013-apple-home-volume-control-type.patch`: `volumeControlType`
  in `GET /info`.
- `app/cmd/soundtapd/airplay_meta.go:airplayVolumePercent`: shairport's `pvol` onto the master
  volume.
- `app/cmd/soundtapd/airplay_mediaremote.go`: `mrpBridge`, `airplayMediaRemote` (the `copl`
  hook in `airplay_meta.go`), `setVolume`, wired in `startPanelServices`.
