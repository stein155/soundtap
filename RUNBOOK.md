# Runbook

Using a running speaker: teaching the ST10 an infrared remote, adding it to Apple Home and
connecting Snapcast clients and other devices. Installing, the front-panel combinations and the way back to Bose
are in [the install guide](docs/owners/install.md).

## Teaching the ST10 an IR remote

On mainline Linux the ST10 uses `gpio-ir-receiver` and rc-core's `/dev/lirc0`.
soundtapd decodes the raw timings into press/release events; `/dev/ir` is the historical
stock interface. The [dated hardware observation](docs/hardware/st10/remote-control.md) covers
preset, power and volume on one remote. The supplied Bose map is `/etc/soundtap/ir.map`;
`/mnt/nv/ir.map` replaces it for another remote.

The steps below need an alpha (development) image with SSH access. Production images have
no SSH, so this is not an owner procedure. On someone else's speaker, ask its owner before you
restart the daemon or play a preset while learning.

1. **Capture.** Restart soundtapd with `IR_LEARN=1` and press each key you want. Every code is
   logged and nothing is acted on:

   ```sh
   grep 'ir learn' /tmp/soundtap.log
   ```

2. **Map.** Write `/mnt/nv/ir.map`, one `code = ACTION` per line. Codes are decimal or
   `0x`-hex, and `#` starts a comment:

   ```sh
   printf '0x10 = POWER\n0x11 = VOLUME_UP\n0x12 = VOLUME_DOWN\n0x13 = PRESET_1\n' > /mnt/nv/ir.map
   ```

   Valid codes are `0x01`…`0xFF`. `0x00` is the driver's release marker and never arrives as
   a key, so a line binding it is refused. Valid actions are `POWER`, `VOLUME_UP`,
   `VOLUME_DOWN`, `MUTE`, `PLAY`, `PAUSE`, `PLAY_PAUSE`, `STOP`, `NEXT_TRACK`, `PREV_TRACK`,
   `AUX_INPUT`, `SOURCE_TOGGLE`, `BLUETOOTH` and `PRESET_1`…`PRESET_6`. Anything else is
   refused with a log line rather than bound to nothing.

3. **Run.** Restart without `IR_LEARN`. Unmapped codes stay inert and are logged once each,
   which is also a second way to read codes off the remote.

`MUTE` toggles the master mute. `NEXT_TRACK` and `PREV_TRACK` use the current source's
control path: Bluetooth AVRCP, Spotify session commands, AirPlay sender control where
available, or the speaker's UPnP folder queue. A live radio stream and AUX have no next
track. A sender may refuse a command; a decoded key does not prove the sender acted on it.

The decoder synthesises both edges, so a remote gets the front panel's volume ramp and
1750 ms preset hold. On the mainline path it reports a release after 200 ms without another
frame; soundtapd then waits `IR_RELEASE_GRACE_MS` (150 ms by default) and cancels the pending
release if the same code returns. Change the grace only after trying it by hand on the speaker. A
second tap of the same key before the release settles can read as one continued hold.
`IR_DEVICE=off` disables the receiver.

The recovery button combinations in the install guide are deliberately *not* available from
the remote: they are the way back in when the network is gone, and they need two keys at once.

## Adding the speaker to the Apple Home app

The speaker is an AirPlay 2 receiver, not a HomeKit accessory: Home adds it through its own
flow, and there is no setup code to scan.

1. In **Home → Settings → Allow Speaker & TV Access**, choose **Anyone on the Same
   Network** and turn the password requirement off. Skipping this is the usual cause
   of a misleading "could not connect to Wi-Fi" error later.
2. **Add Accessory → More options…** The speaker appears under the name set in
   SoundTap's settings. Pick it and assign a room.

Once added, play to it from Control Center or the AirPlay button in any app
([FAQ](docs/owners/faq.md#does-airplay-work-and-apple-home)).

When the speaker plays radio, Spotify, Bluetooth, DLNA or AUX, the Home tile and Control
Center show what plays (a radio preset as "Preset N · station") with play/pause,
next/previous (radio: the next or previous preset) and seek where the source allows it
([ADR 0139](docs/decisions/0139-home-tile-through-mediaremote-relay.md)). If the tile stays on
"Connecting", check that shairport-sync runs and that soundtapd logs `home tile relay=true`;
if it shows no controls, remove the speaker from Home and add it again.

During AirPlay playback the sending device shows and controls what plays: its own now playing,
with play/pause, skip and the time bar. Volume from the AirPlay picker, Control Center and the
phone's keys reaches the speaker.

## Snapcast clients

External Snapcast clients connect to `tcp://SPEAKER_IP:1704`. On a release image the stream
port lets in an address that asked first with `POST /api/multiroom/listen` from that
address (refused while the speaker follows another); the entry lasts 10 minutes unless it is
asked again. While the speaker leads a group, and for an hour after a device the owner added
under *Other devices* was last seen (unless the speaker follows another), it also announces
`_snapcast._tcp` as `Snapcast <name>` and opens the port to the whole home network (the
`snap_open` set, renewed every minute, gone 10 minutes after that ends), and answers
`Server.GetStatus` read-only
on port 1705 of its own IPv4 address, which some Snapcast clients need before they play
([ADR 0151](docs/decisions/0151-other-snapcast-devices-in-a-group.md)). Connected SoundTap speakers, laptops and
other clients are listed by `GET /api/multiroom` with their `kind`, and
`PUT /api/multiroom/clients/{id}/membership` and `PUT /api/multiroom/clients/{id}/volume` set
grouping, volume and mute; `DELETE /api/multiroom/clients/{id}` forgets another device that is
no longer connected. A client that is not a SoundTap speaker starts outside the group and muted.
The app's Group sheet, opened from the player, groups SoundTap speakers and lists the other
clients under *Other devices*. Add a client to this speaker's group to
receive its source: discovery alone does not enable audio distribution. The tap stays quiet
without a follower and stops feeding prolonged digital silence to avoid unnecessary traffic
([ADR 0013](docs/decisions/0013-multiroom-through-snapcast.md)). Docker Desktop clients are
listed there but need a separate host audio bridge to play through macOS CoreAudio.

## AirPlay, Cast and Bluetooth devices

The speaker that leads plays to AirPlay speakers of other makers, Cast devices and Bluetooth
speakers as outputs ([ADR 0152](docs/decisions/0152-outputs-of-another-kind.md),
[ADR 0153](docs/decisions/0153-cast-devices-as-outputs.md),
[ADR 0154](docs/decisions/0154-bluetooth-speakers-as-outputs.md)). In 1.0 they are set
through the API only: the app's Group page does not show them, and each start of the speaker
has them all off until the API switches one on again (`OUTPUTS_SHOWN` in
`app/frontend/src/components/organisms/GroupSheet/outputsShown.ts` and `OffAtStart` in
`app/cmd/soundtapd/outputs.go` bring them back). It searches while a client calls
`POST /api/multiroom/find` (AirPlay and Cast, 30 s each call) or
`POST /api/multiroom/bluetooth/find` (Bluetooth, 15 s; what it finds is listed for 30 s). While
the speaker plays it also searches for an AirPlay or Cast output that is on and away, 10 s
apart and then less and less often, up to once a minute, and before it calls an output
after 5 minutes without a search. The
rows are in `GET /api/multiroom` with kind `airplay`, `cast` or `bluetooth`; their `state` says
what to do:

- `unreachable`: the device did not answer; it is tried again while the speaker plays, first
  after 10 s (Bluetooth 30 s), the pause doubling at each call in a row that fails, up to
  2 minutes. Check that it is on and on the same network or in range.
- `busy`: something else plays on it; tried again after 30 s, the pause doubling the same way.
- `refused`: it wants a password or a code, a Cast device would not start its media receiver,
  or a Bluetooth device would not pair. Turn the password off on the device, or put a
  Bluetooth device in pairing mode and add it again.
- `lost`: it hung up, because something else took it, a Cast device was paused or stopped
  from a phone or its maker's app, or a Bluetooth device was switched off or went out of
  range; switch it on again.
- `moved`: it was found at another address; switching it on again plays there.
- `late`: a Cast device that keeps more of the stream than the group's delay; it plays behind
  the speakers.
- `phone`: a Bluetooth device rests while a phone plays to the speaker over Bluetooth.

At most 4 outputs play at once, one of them over Bluetooth. A follower's outputs rest until it no
longer follows another speaker. In the support bundle's log, each change of an output is a line that starts with
`output`.
