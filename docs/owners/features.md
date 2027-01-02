# What works on which model

What SoundTap does on each model it is tested on. **Yes**: SoundTap does it on that model.
**No**: the model has no hardware for it, or SoundTap does not offer it there. ST20 means the
SoundTouch 20 Series I and II, WLA the Wireless Link adapter. Which feature has run on which
model's hardware, and on which build, is in the
[hardware test](../hardware/hardware-test.md#feature-evidence-by-model); the release tests, with a
tick per speaker, are in [what we tested](../hardware/tested.md).

| | ST10 | ST20 | WLA | ST300 | |
| --- | --- | --- | --- | --- | --- |
| [SoundTap on the model](compatibility.md) | Tested on hardware | Tested on hardware | Tested on hardware | Tested on hardware | |
| **Feature** | | | | | **Note** |
| Web app and JSON API | Yes | Yes | Yes | Yes | |
| Internet radio (TuneIn, Radio Browser, your own links) | Yes | Yes | Yes | Yes | |
| Podcasts | Yes | Yes | Yes | Yes | Any show with a public feed: follow it, go on where you were on any speaker, and hold a preset while it plays to keep the show there. Spotify's own podcasts are under Spotify |
| Spotify Connect | Yes | Yes | Yes | Yes | Needs Spotify Premium. Search, your playlists, liked songs and the podcasts you follow on the speaker's page |
| AirPlay 2 | Yes | Yes | Yes | Yes | |
| Apple Home | Yes | Yes | Yes | Yes | As an AirPlay speaker, with volume |
| Bluetooth | Yes | No | Yes | Yes | ST300: picked over the processor link. One phone at a time: a second paired phone that connects takes over and the first is disconnected |
| Multiroom (Snapcast) | Yes | Yes | Yes | Yes | SoundTap speakers of any of these models in one group, any of them leading ([multiroom](#multiroom)). ST300: the TV input can be shared with a group |
| Other devices in a group | Yes | Yes | Yes | Yes | Under *Other devices* on the Group page: another Snapcast client, for example snapclient on a computer. AirPlay speakers of other makers, Cast devices and Bluetooth speakers play along through the API only, not from the app in 1.0 |
| Stereo pair | Yes | Yes | Yes | Yes | Any two SoundTap speakers, also of different models |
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
| Factory reset | Yes | Yes | Yes | Yes | In the app |
| Firmware update from the web app | Yes | Yes | Yes | Yes | One universal STU, written to the inactive slot and booted from it. After an update the speaker checks itself once, silently, and keeps what it found in the support bundle |
| What's wrong? | Yes | Yes | Yes | Yes | Under Settings → Connection and maintenance → Help and support: what is wrong with the speaker in plain words, with what to do about it |
| USB-stick recovery | Yes | Yes | No | Yes | ST300: started from the remote. WLA: recovers over ROM USB with `soundtap-recovery` |

The web page has no login: anyone on the network can control the speaker
([ADR 0055](../decisions/0055-household-token-and-windows.md)).

The SoundTouch 20 Series III and the SoundTouch 30 are not tested yet, and the other models
on the [compatibility page](compatibility.md) are previews: no row of this table is promised
for them.

The Wireless Link runs the same features as the ST10 except where it has no hardware for them:
no loudspeaker, and two buttons instead of a keypad. It has a 3.5 mm AUX in and a 3.5 mm
[analog line out](../hardware/wla/bluetooth-and-analog-output.md). SoundTap does not use S/PDIF on that jack.

## Multiroom

- **Who groups.** SoundTap speakers group with each other; they do not group with speakers that
  still run Bose's software. A group is one speaker that leads and the speakers that follow it.
  Keep every speaker on the same SoundTap version: one on an older version may stay silent when
  it follows an updated one.
- **How many.** SoundTap sets no limit on the speakers in a group. The leader sends each follower
  a stream of its own, over Wi-Fi or cable, so its network and processor set how many it can
  carry. The leader's Wi-Fi carries every follower's stream, so with a weak signal at the leading
  speaker the whole group can drop out for a few seconds; let a speaker with a good signal, or
  one on a cable, lead.
- **In sync.** Each follower plays in step with the leader: SoundTap measures every speaker's
  audio chain and corrects for it ([ADR 0013](../decisions/0013-multiroom-through-snapcast.md#sync-from-each-speakers-measured-audio-chain)).
  It promises no figure in milliseconds.
- **Snapcast players.** Another Snapcast client, for example `snapclient` on a computer, plays
  along with the group, at the volume and mute you set on the Group page. `snapclient` can be
  shifted with `--latency`. Speakers of other makers never lead a group.
- **When the network drops.** A follower that loses the leader goes silent within about a second and
  plays again when the stream comes back. After five minutes in which the follower is on the
  network but cannot reach the leader at all, it leaves the group and goes to standby; an outage
  of the follower's own network, such as a router restarting, does not end the group.
- **Stereo pair.** Two speakers grouped, one playing the left channel and the other the right
  ([ADR 0107](../decisions/0107-stereo-pair-acts-as-one-speaker.md)).

How to group, add a Snapcast player and make a pair is in the [FAQ](faq.md#multiroom).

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
