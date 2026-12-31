# Music Assistant

[Music Assistant](https://music-assistant.io) plays Deezer, Tidal, Qobuz, YouTube Music,
Apple Music, your own library and radio to a SoundTap speaker. It needs no add-on and no
SoundTap setting. SoundTap does not need Music Assistant to run.

This page describes Music Assistant 2.11.

## One player per speaker

Music Assistant finds each SoundTap speaker on its own and lists it as one player. That
player carries the ways Music Assistant can reach the speaker: AirPlay, DLNA and Sendspin
(over AirPlay). Each has its own section in the player's settings.

## Settings

In the player's settings:

| Setting | Where | What it does | Tested with SoundTap |
| --- | --- | --- | --- |
| Preferred output protocol | general | AirPlay, Sendspin (over AirPlay), DLNA or Auto-select | Auto-select chose AirPlay; AirPlay and DLNA both play when picked |
| Playback method | AirPlay and DLNA sections | Track by track, started by Music Assistant; Track by track, queued on the player; or Continuous stream | the defaults: Continuous stream for AirPlay, Track by track, queued on the player for DLNA |
| Playback quality | AirPlay and DLNA sections | Lossless, uncompressed; Lossless, compressed; or High quality, compressed | the defaults |
| Streaming mode | AirPlay section | Automatic (recommended), AirPlay 2 with PTP or NTP timing, AirPlay 2 compatibility mode, or AirPlay 1 (RAOP) | Automatic, which streams AirPlay 2 with PTP timing |

The defaults work. You do not need to change anything for SoundTap.

## What works

Over AirPlay:

- Play, pause, resume and stop.
- Volume: a volume set in Music Assistant reaches the speaker within a quarter of a second.
- Mute: muting in Music Assistant sets the speaker's volume to 0; unmuting brings the
  volume back. The speaker itself does not show as muted.

Over DLNA:

- Play, pause and stop.

## Groups

Group SoundTap speakers in the SoundTap app, not in Music Assistant. Then play to the
group's leader from Music Assistant. Every speaker that follows the leader plays along, in
sync, through SoundTap's own multiroom.

Do not put the same speaker in a Music Assistant group and a SoundTap group at once. They
are two systems driving one speaker.
