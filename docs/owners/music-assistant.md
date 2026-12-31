# Music Assistant

[Music Assistant](https://music-assistant.io) plays to a SoundTap speaker over AirPlay or
DLNA. It needs no add-on and no SoundTap setting. SoundTap does not need Music Assistant to run.

This page describes Music Assistant 2.11.

## One player per speaker

Music Assistant finds each SoundTap speaker on its own and lists it as one player. That
player carries the ways Music Assistant can reach the speaker: AirPlay, DLNA and Sendspin
(over AirPlay).

## Settings

In the player's settings:

| Setting | Where | What it does | Tested with SoundTap |
| --- | --- | --- | --- |
| Preferred output protocol | general | AirPlay, Sendspin (over AirPlay), DLNA or Auto-select | AirPlay and DLNA both play when picked |
| Playback method | AirPlay and DLNA sections | how tracks reach the player, such as Continuous stream or Track by track, queued on the player | the defaults (Track by track, queued on the player for DLNA) |
| Playback quality | AirPlay and DLNA sections | Lossless, uncompressed; Lossless, compressed; or High quality, compressed | the defaults |
| Streaming mode | AirPlay section | Automatic (recommended), AirPlay 2 with PTP or NTP timing, AirPlay 2 compatibility mode, or AirPlay 1 (RAOP) | Automatic, which streams AirPlay 2 with PTP timing |

Playback method, Playback quality and Streaming mode work at their defaults.

## What works

Over AirPlay:

- Play, pause, resume and stop.
- Volume: a volume set in Music Assistant reaches the speaker within a third of a second.
- Mute: muting in Music Assistant sets the speaker's volume to 0; unmuting brings the
  volume back. The speaker itself does not show as muted.

Over DLNA:

- Play, pause and stop.
