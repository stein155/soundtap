# Features

What SoundTap does on each model. **No** means the model has no hardware for it.
ST20 means the SoundTouch 20 Series I and II.

| Feature | ST10 | ST20 | WLA | ST300 | Note |
| --- | --- | --- | --- | --- | --- |
| Web app and JSON API | Yes | Yes | Yes | Yes | |
| Internet radio (TuneIn, Radio Browser, your own links) | Yes | Yes | Yes | Yes | |
| Podcasts | Yes | Yes | Yes | Yes | Any show with a public feed: follow it, go on where you were on any speaker, and hold a preset while it plays to keep the show there. Spotify's own podcasts are under Spotify |
| Spotify Connect | Yes | Yes | Yes | Yes | Needs Spotify Premium. Search, your playlists, liked songs and the podcasts you follow on the speaker's page |
| AirPlay 2 | Yes | Yes | Yes | Yes | |
| Apple Home | Yes | Yes | Yes | Yes | As an AirPlay speaker, with volume |
| Bluetooth | Yes | No | Yes | Yes | ST300: picked over the processor link. One phone at a time: a second paired phone that connects takes over and the first is disconnected |
| Multiroom (Snapcast) | Yes | Yes | Yes | Yes | ST300: the TV input can be shared with a group |
| Other devices in a group | Yes | Yes | Yes | Yes | Under *Other devices* on the Group page: AirPlay speakers of other makers, Cast devices, Bluetooth speakers and headphones (on a model with Bluetooth, one at a time), and the Snapcast app or snapclient. Up to 4 AirPlay, Cast and Bluetooth devices at once, each with its own volume and delay |
| Stereo pair | Yes | Yes | Yes | Yes | Any two speakers, also of different models |
| UPnP/DLNA renderer and media-server browsing | Yes | Yes | Yes | Yes | |
| Presets | Yes | Yes | Yes | Yes | Radio, podcasts, Spotify and media-server items, and scenes. All but media-server presets can be copied to your other speakers |
| Scenes | Yes | Yes | Yes | Yes | Up to 32: radio, Spotify or a podcast on the speakers you choose, each at its own volume. Started from the web page, the app or a preset key |
| Recently played | Yes | Yes | Yes | Yes | Up to 50 entries |
| MQTT | Yes | Yes | Yes | Yes | |
| Alarms and sleep timer | Yes | Yes | Yes | Yes | Up to 32 alarms per speaker, each with its own days, sound (a preset, TuneIn, Spotify or a podcast) and volume. The sleep timer fades the music out over its last half minute, on every speaker and device of the group |
| Front-panel keypad | Yes | Yes | No | No | WLA: two buttons. ST300: the bar has no buttons; its remote's keys arrive over the processor link |
| Status lamps | Yes | Yes | Yes | Yes | ST300: network status goes to the bar's processor, which drives its lamp |
| Display with standby clock | No | Yes | No | No | |
| IR remote | Yes | Yes | No | Yes | ST300: through the processor |
| Wired Ethernet | No | Yes | No | Yes | ST20: the BCO's port. ST300: the rear port |
| Wi-Fi setup network | Yes | Yes | Yes | Yes | |
| Wi-Fi security | Yes | Yes | Yes | Yes | Open, WEP, WPA and WPA2 ([ADR 0136](../decisions/0136-every-network-stock-joined-and-wpa3.md)); a WPA2/WPA3 network joins over WPA2. Management frame protection on the ST20 |
| Backup, restore and factory reset | Yes | Yes | Yes | Yes | Factory reset is in the app. Backup and restore are API only (`GET /api/backup`, `POST /api/restore`) |
| Firmware update from the web app | Yes | Yes | Yes | Yes | One universal STU, written to the inactive slot and booted from it. After an update the speaker checks itself once, silently, and keeps what it found in the support bundle |
| What's wrong? | Yes | Yes | Yes | Yes | Under Settings → Connection and maintenance → Help and support: what is wrong with the speaker in plain words, with what to do about it |
| USB-stick recovery | Yes | Yes | No | Yes | ST300: started from the remote. WLA: recovers over ROM USB with `soundtap-recovery` |

The web page has no login: anyone on the network can control the speaker
([ADR 0055](../decisions/0055-household-token-and-windows.md)).

The Wireless Link runs the same features as the ST10 except where it has no hardware for them:
no loudspeaker, and two buttons instead of a keypad. It has a 3.5 mm AUX in and a 3.5 mm
[analog line out](../hardware/wla/bluetooth-and-analog-output.md). SoundTap does not use S/PDIF on that jack.

## SoundTouch 300 only

| Feature                                           | Note                                                     |
| ------------------------------------------------- | -------------------------------------------------------- |
| TV input                                          | Picked over the processor link, like HDMI and Bluetooth  |
| Lip-sync, audio mode, CEC mode, HDMI input button | Read from and written to the processor as stock does     |
| Bass module and volume                            | The processor applies the volume, as stock's S/PDIF path |
| ADAPTiQ, tone controls                            | Run by the processor, as on stock                        |

Auto-off (standby after 20 minutes without sound or a button press, as on stock) is a switch
under Settings → Speaker. On AUX the hiss of the input does not count as sound, so a speaker
left on AUX with nothing playing switches off too, as on stock. The screensaver has no setting in SoundTap.

*Maximum volume*, under Settings → Speaker, keeps a speaker from going louder than a level you
set, whatever turns it up: the app, Spotify, AirPlay, Bluetooth, presets, alarms, the group
slider, its buttons, its remote or the soundbar's own remote. Stock has no such setting. It is
off until you switch it on.
