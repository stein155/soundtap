# Apple Home tile: proof-of-concept checklist

What this tests: whether the Home app's tile for a SoundTap speaker stops saying
"Controls unavailable" (NL: "Regelaars niet beschikbaar") and shows artwork, title,
play/pause/skip and volume, once shairport-sync copies airplay-esp32's HomeKit identity:
it keeps its home state, flags relay during a session, and announces model
`AirPlaySpeaker1,1`, airplay-esp32's feature bits and a manufacturer (ADR 0003). Test build
only, on the WLA.

In this build the SoundTap app shows no AirPlay title: the copied feature bits turn off the
plist metadata soundtapd reads.

Mark each row **pass**, **fail** or **not run**, with what you saw. A row needing the iPhone
counts as not run until someone does it on the iPhone.

## Already checked from the bench (no iPhone)

| # | Check | How | Result |
|---|---|---|---|
| B1 | Test build installed and confirmed | `/api/version`, `/api/health` boot confirmed | see worker report |
| B2 | mDNS says `model=AirPlaySpeaker1,1`, `features=0x401D4A00,0x1C340`, `manufacturer=SoundTap`, `flags=0x4` before Home adds it | one-shot mDNS query of `_airplay._tcp` | see worker report |
| B3 | Normal AirPlay discovery still lists the speaker | same query | see worker report |

## On the iPhone (owner)

Keep the speaker at 3% volume or less while testing.

1. **Remove the old entry.** Home app, long-press the speaker's tile, scroll down, **Remove
   Accessory**. It was added under the old identity (model `ShairportSync`).
2. **Add it again.** Home app, **+**, **Add Accessory**, **More options…**, pick the speaker,
   assign a room. Note any error text exactly.
   - Pass: added without an error. Afterwards the bench query shows `flags=0x404`.
3. **Tile while idle.** Open the speaker's tile. Note what it says.
4. **Play from this iPhone.** Music app, any track, AirPlay button, pick the speaker only.
   Open the speaker's tile in Home.
   - Artwork shown? Title and artist? Progress bar moving?
   - Play/pause, back, forward greyed or active?
   - Volume slider greyed or active?
   - Pass: artwork, title and active controls (as in airplay-esp32's screenshots).
5. **Controls from the tile.** Tap pause, then play, then forward.
   - Pass: the Music app on the iPhone follows each tap.
6. **Volume from the tile.** Move the tile's slider a little.
   - Pass: the speaker's volume in the SoundTap app follows, and the sound does not get
     quieter than the SoundTap number says (no second attenuation).
7. **Bench check during playback.** Tell the worker; the query should show `flags=0xC04`
   or `0x20C04` (relay while the session runs). After stopping it drops back to `0x404`.
8. **Restart keeps the home.** Unplug the speaker for 10 s and plug it back in.
   Wait until the speaker is back.
   - Pass: the tile is not "No Response", the bench query shows `flags=0x404` again, and
     step 4 still passes without re-adding.
9. **Second device.** On another iPhone or iPad in the same home, open the tile while the
   first iPhone plays.
   - Pass: it shows the same artwork and title.
10. **Local TuneIn.** Stop AirPlay. Play preset 1 from the SoundTap app. Open the tile.
    - Expected not to show: nothing in this build serves the speaker's own now-playing to
      Home. Note what it shows.
11. **Spotify Connect.** Play to the speaker from the Spotify app. Open the tile.
    - Expected not to show, as row 10.
12. **Presets from Home.** Not built in this PoC (no HomeKit TV accessory yet).
13. **Multiroom.** Group the WLA with another SoundTap speaker in the SoundTap app and play
    a preset. Pass: both play in sync as before.
14. **Load.** Bench: soundtapd and shairport-sync memory and CPU in `/api/health` and `top`
    before and after a 10-minute AirPlay play. Pass: no growth beyond a few hundred KiB.

## Undo

Reinstall the current release on the WLA, then remove and re-add the speaker in Home. The
state file `/mnt/nv/airplay/homekit` stays behind on a factory reset in this PoC; remove it
by hand.

## Bisect

If step 4 passes, find which change matters. Each is one line in `general` of
`/run/soundtap/shairport-sync.conf` on the speaker (`home_state_file`, `home_relay_flag`,
`home_model`, `home_features`, `home_manufacturer`, `home_vv2`, `home_accessory_info`,
`home_mrp_relay`). Remove one, stop shairport-sync (soundtapd
starts it again with that file), and repeat steps 1, 2 and 4. A reboot brings all of them back.
