# Frequently asked questions

**The project:** [What is SoundTap?](#what-is-soundtap) ·
[Why does it exist?](#why-does-it-exist) ·
[Is it really built from scratch?](#is-it-really-built-from-scratch) ·
[How is it different from other SoundTouch projects?](#how-is-it-different-from-other-soundtouch-projects) ·
[Why a whole new system?](#why-a-whole-new-system) ·
[Is it affiliated with Bose?](#is-it-affiliated-with-bose) ·
[Is it open source?](#is-it-open-source) ·
[What does it cost?](#what-does-it-cost) ·
[What can I expect from the project?](#what-can-i-expect-from-the-project)

**Speakers:** [Which speakers are supported?](#which-speakers-are-supported) ·
[What does "not tested yet" mean for my speaker?](#what-does-not-tested-yet-mean-for-my-speaker) ·
[What if my model is a preview or missing?](#what-if-my-model-is-a-preview-or-missing) ·
[I want to buy a used SoundTouch for this. Which one?](#i-want-to-buy-a-used-soundtouch-for-this-which-one)

**Installing:** [Can I brick my speaker?](#can-i-brick-my-speaker) ·
[Can I go back to Bose's software?](#can-i-go-back-to-boses-software) ·
[USB cable?](#does-the-first-install-need-a-usb-cable) ·
[Do I need Linux?](#do-i-need-linux) ·
[What happens to my presets?](#what-happens-to-my-bose-presets) ·
[Does the Bose app keep working?](#does-the-bose-soundtouch-app-keep-working) ·
[Which Wi-Fi?](#which-wi-fi-networks-does-it-join)

**Everyday use:** [Internet](#does-it-need-the-internet) ·
[Privacy](#does-it-phone-home) ·
[App](#is-there-an-app) ·
[Spotify](#does-spotify-work) ·
[AirPlay and Apple Home](#does-airplay-work-and-apple-home) ·
[Google Cast](#why-no-google-cast-or-google-home) ·
[Alexa](#alexa) ·
[MQTT](#mqtt) ·
[Home Assistant](#i-used-home-assistants-soundtouch-integration) ·
[Multiroom](#multiroom) ·
[Snapcast clients in a group](#can-another-snapcast-client-play-along) ·
[Other speakers in a group](#can-other-speakers-play-along) ·
[Remote](#does-my-remote-work) ·
[Buttons](#what-do-the-buttons-do) ·
[Bluetooth and AUX](#bluetooth-and-aux) ·
[Stereo pairs](#can-i-pair-two-speakers-as-left-and-right) ·
[Languages](#which-languages) ·
[Bug reports](#how-do-i-report-a-bug) ·
[Crash reports](#can-the-speaker-report-its-own-crashes)

**Security:** [Is it safe on my network?](#is-it-safe-on-my-network) ·
[Can I install my own builds?](#can-i-install-my-own-builds) ·
[Why hold a button?](#why-does-the-speaker-ask-me-to-hold-a-button)

---

## The project

### What is SoundTap?

SoundTap is open-source firmware for Bose SoundTouch speakers. It runs on the speaker and
replaces the speaker's own software completely, from the first instruction the chip runs
to the web page on your phone. Afterwards the speaker works on its own, on your home
network, with internet radio, Spotify Connect, AirPlay 2, multiroom, MQTT and presets.

### Why does it exist?

Bose ended its cloud service on 6 May 2026. Browsing music services, cloud presets and new
firmware went with it; Bose's updated app still offers local control
([Bose's announcement](https://www.bose.com/soundtouch-end-of-life-row)). SoundTap gives the
speaker a maintained operating system and its own web app, without a SoundTap account or server.

### Is it really built from scratch?

Yes. Neither the repository nor the package holds Bose files
([ADR 0049](../decisions/0049-no-stock-bytes.md)); every layer is SoundTap's own or open source:

| Layer | SoundTap |
| --- | --- |
| Bootloader | SoundTap's SPL and U-Boot, built from mainline source |
| Kernel | mainline Linux 6.12 with SoundTap's own device trees |
| Drivers | SoundTap's own: audio, keypad, LEDs, infrared, the ST20 display |
| System | built by Buildroot from pinned source |
| Player and web page | `soundtapd` (Go) and a React Native app, written for SoundTap |
| Updates | SoundTap's own installer and A/B slots |

Two things the speaker already carries stay as they are ([ADR 0049](../decisions/0049-no-stock-bytes.md)): ST10
and ST20 retain their own stock codec configuration for the original tuning, and the ST20
retains its BCO boot loaders (BFL/BSL) for recovery. SoundTap's BCO app includes its own WiLD core;
it does not load a stock radio blob. ST10/WLA Wi-Link firmware comes from upstream
`linux-firmware`, with its provenance recorded.

### How is it different from other SoundTouch projects?

Several good projects keep SoundTouch speakers alive. Most of them either **emulate Bose's
cloud** on a computer in your home, or **add a small program on top of Bose's software**. Both
keep Bose's software on the speaker, which is a sensible choice if you want to change as little
as possible.

SoundTap replaces the **whole operating system**. That lets it add Snapcast multiroom,
UPnP/DLNA, MQTT and a web interface, fix problems in the system itself and keep receiving
updates independently of Bose.

### Why a whole new system?

Bose's software stopped changing when Bose stopped. A program added on top of it can change
what the speaker does, but not the system underneath. What replacing it changes:

| | Bose's software | SoundTap |
| --- | --- | --- |
| Kernel | Linux 3.14 on the ST10 and ST20, no further updates | mainline Linux 6.12 LTS |
| TLS and certificates | as Bose last shipped them | OpenSSL and CA certificates from Buildroot; every release is checked for known CVEs |
| Updates | none | signed, into a second slot, kept only once they work ([ADR 0048](../decisions/0048-signed-updates.md)) |
| Radio formats | as Bose last shipped them | ffmpeg 9: MP3, AAC, HLS, Ogg Vorbis, Opus and FLAC streams |
| AirPlay | AirPlay 1 on most models | AirPlay 2 through shairport-sync |
| Multiroom | SoundTouch speakers only | SoundTap speakers through Snapcast, with Snapcast players playing along |

If you want to change as little as possible on the speaker, a project that adds to Bose's
software is the simpler choice; see [How is it different](#how-is-it-different-from-other-soundtouch-projects).

### Is it affiliated with Bose?

No. SoundTap is an independent project. It is not affiliated with, endorsed by or sponsored
by Bose Corporation. *Bose* and *SoundTouch* are trademarks of Bose Corporation, used here
only to say which speakers SoundTap runs on.

### Is it open source?

The SoundTap code (bootloader configuration, drivers, system, `soundtapd`, the web app and all
tools) is licensed under the GNU GPL v3.0. The tree contains no stock firmware, and the
public repository starts from one clean commit, so its history holds none either
([ADR 0049](../decisions/0049-no-stock-bytes.md)). Local stock inputs stay outside git.

### What does it cost?

Nothing. No account, no subscription, no ads, and nothing to buy.

### What can I expect from the project?

SoundTap is a spare-time project for speakers Bose no longer looks after. There is no fixed
schedule. A release goes out once its build has passed the hardware test on every model marked
*Tested on hardware*. An alpha, a test version published before that hardware test, is offered only to a
speaker that already runs an alpha; a speaker on 1.0.0 or later is offered releases only. On the
Updates page *Update* asks once and then installs the offered version. Security fixes come before other work;
[SECURITY.md](../../SECURITY.md) says which versions get them and how fast.

SoundTap builds on Linux, U-Boot, librespot, shairport-sync, Snapcast and other open-source
software, each at an exact version, and a change to any of them goes through the hardware test
on every supported model before a release that is not an alpha. Spotify, TuneIn and Apple can change their services without notice. A feature
can then stop working until SoundTap catches up, or for good. Spotify search is an example:
Spotify can refuse a search from the speaker. The speaker's page then says so and offers
Spotify's own search instead; browsing and playing go on.

If the project stops, your speakers keep working on your network, the source stays available
under its licence, and every supported model keeps its
[way back to Bose's software](install.md#going-back-to-bose).

---

## Speakers

### Which speakers are supported?

SoundTap is firmware for Bose SoundTouch speakers and adapters. The
[compatibility page](compatibility.md) lists the models, the ones not tested yet, the previews and the
models the installers block. Check the series on your speaker before choosing a package.

### What does "not tested yet" mean for my speaker?

SoundTap installs on the SoundTouch 20 Series III and the SoundTouch 30, but nobody has run it on one
yet. The installers tell you so and ask once more, and SoundTap stays on trial until you approve it:
the [compatibility page](compatibility.md#not-tested-yet) says how.

### What if my model is a preview or missing?

A preview model installs from the [preview package](install.md#1-which-speaker-you-have) only,
after you confirm it as a preview. If your model is missing,
[open a device issue](https://github.com/stein155/soundtap/issues/new?template=device.yml).
Start with read-only information from the speaker while it still runs Bose firmware.

### I want to buy a used SoundTouch for this. Which one?

Check the [compatibility page](compatibility.md) before you buy: it lists which models SoundTap
has been tested on, which have not been tested yet and which are previews.

---

## Installing

### Can I brick my speaker?

SoundTap is designed to make that unlikely: updates go into the half of the storage that is
not running, and the speaker keeps a new version only after it has stayed up for a minute;
otherwise it returns to the previous one after a few restarts. SPL/U-Boot and the boot
environment are shared, however: a failed bootloader write is outside that A/B protection.
Below all software, the chip can be started over USB from a computer, with
`soundtap-recovery` ([guide](usb-backup.md)): it backs up all 13 partitions, checks the backup,
repairs the boot chain, installs a `.stu` and rescues the speaker back to a backup, Bose's
software included. It is a tool for developers and careful owners; on the SoundTouch 20 it means
opening the speaker and holding a pad. **Read the [install guide](install.md) first, and do
not start with your only speaker.**

### Can I go back to Bose's software?

Yes. Download Bose's own update file for your model, choose it on the speaker's Updates page,
confirm the return to Bose and hold a button on the speaker. Then choose *Reboot into the new
firmware* and hold a button once more: the speaker restarts into Bose's software. No SoundTap
signature is needed for Bose's file. On a SoundTouch 20 Bose's software then puts its own app back on the network
processor itself, when it finds another one there; the speaker can be off the network for
about 12 minutes meanwhile, so leave it powered and wait. It then joins the Wi-Fi network
Bose's software was on before SoundTap by itself; set up Wi-Fi again in the Bose app only if
your network changed since. It may come back without its presets. A USB stick takes you back too, with
Bose's own update file for your model on a stick as `Update.stu` and the power-on gesture; the
Wireless Link has no stick route: it goes back with SoundTap's recovery tool over USB
([Backing up over USB](usb-backup.md#writing-a-backup-back)). See
[Going back to Bose](install.md#going-back-to-bose).

### Does the first install need a USB cable?

No. A speaker on your Wi-Fi downloads SoundTap itself from the update server. If that does not
work, you can upload the package on Bose's own update page (port 17008, in its setup mode) from
the browser of a phone or a computer. Once SoundTap runs, all later updates
install over Wi-Fi from the speaker's settings page. See the [install guide](install.md).

### Do I need Linux?

No. The one-line install runs in Terminal on a Mac or Linux and in PowerShell on Windows, and
the other routes need only a browser. Building SoundTap yourself does need a Linux machine
with Docker.

### What happens to my Bose presets?

On the first SoundTap start, locally stored radio presets (TuneIn and Radio Browser) are
imported when there is no SoundTap preset file yet. Only radio stations come over: presets for Spotify, other
music services, or music from your computer or a media server stay empty. This needs the stock
`Presets.xml` to still be on the speaker. Existing SoundTap presets are kept, and a factory reset does not import stock presets
again. After a return to Bose's software, the presets you set there replace the SoundTap
presets in the same slots the next time SoundTap starts; slots you did not change on Bose, and
Bose's name and clock, are left as they are. To store a preset, search for a station and hold a preset tile, or choose a Spotify
playlist or album or a media-server item.

### Does the Bose SoundTouch app keep working?

On stock firmware, Bose's updated app still supports local setup, control and grouping
([Bose's announcement](https://www.bose.com/soundtouch-end-of-life-row)). After installing
SoundTap, use the web page served by the speaker. Bose's app is not a supported SoundTap interface.

### Which Wi-Fi networks does it join?

The networks Bose's software joined: open, WEP, WPA and WPA2, and on the SoundTouch 20 only on
2.4 GHz. No speaker joins WPA3 (Bose's software did not either): a network that
mixes WPA2 and WPA3 is joined over WPA2, one that is WPA3 only is not, and the setup page and settings say to set the router to WPA2 or WPA2/WPA3. The SoundTouch 20 also joins
networks that require protected management frames. See
[Put the speaker on your Wi-Fi](install.md#put-the-speaker-on-your-wi-fi).

---

## Everyday use

### Does it need the internet?

Internet services include radio, Spotify, album artwork, time synchronisation and
update checks/downloads. AirPlay with a local source, Bluetooth, AUX, your own media server
and multiroom use the home network; an online sender or service still needs its own internet
connection. With no time sync, the speaker may not have an accurate clock after power loss.
Until its clock has been set after a start, the speaker skips its alarms, shows no standby clock
(SoundTouch 20) and does not check for updates; the Alarms page then says that
the speaker has no time yet, and the Updates page that the clock is not set yet.

### Does it phone home?

There is no SoundTap account, telemetry service or tracking server. Besides selected media
services, the speaker synchronises its clock automatically and contacts GitHub when checking
for updates. These are the external contacts:

| What | Where |
| --- | --- |
| Radio search and streams | TuneIn and the station you play |
| Podcasts | the servers of the shows you follow or play. The search in the app goes from your phone or computer straight to Apple's public podcast search |
| Spotify | Spotify. A speaker with your Spotify key also downloads Spotify's own player from Spotify (`soloist-builds.spotifycdn.com`), and looks for a newer one once a day |
| Album artwork | Apple's public iTunes search |
| Clock | the NTP servers your router names through DHCP, then Cloudflare's and Google's public time services (`time.cloudflare.com`, `time.google.com`), which allow any device without registration. Servers of your own in `/mnt/nv/ntp-servers` replace those two |
| Checking for updates | GitHub releases, once the clock is set |
| Radio Browser presets brought over from Bose | Radio Browser (`api.radio-browser.info`), to find each station's stream |

[Crash reports](#can-the-speaker-report-its-own-crashes) are off unless you turn them on, and
do not send anything by themselves: *Report this crash* opens a pre-filled GitHub issue in your
browser that you read before sending.

### Is there an app?

Yes. There is an [Android app on Google Play](https://play.google.com/store/apps/details?id=app.soundtap)
and a desktop app for macOS, Windows and Linux (on Windows also in the
[Microsoft Store](https://apps.microsoft.com/detail/9p9xnv4phv3n)).
You need neither: the speaker's web page is the same app. Open it on any phone, tablet or
computer and add it to the home screen. It installs like an app, has light and dark mode, and
needs no app store, no account and no updates of its own: every speaker serves the current
version.

SoundTap 1.0 has no app for iPhone or iPad; use the web page there. An iOS app with widgets is
planned. Whether and when it reaches the App Store depends on sponsors, who can help through
[GitHub Sponsors](https://github.com/sponsors/stein155).

The Android app adds two widgets for the home screen: a large one with your six presets and
what plays, and a small one with only what plays. Hold an empty spot on the home screen, choose
Widgets and then SoundTap, and pick the speaker it is for. A widget looks again about every half
hour, after each tap on it and when you leave the app, so in between it can lag behind what
someone else started; the button beside the speaker's name looks at once.

### Does Spotify work?

Yes, as **Spotify Connect**: the speaker shows up in the Spotify app like any other Connect
speaker. You never type your Spotify password into SoundTap. Once you have played to it from
the Spotify app, you can also search Spotify and browse your playlists, albums and liked songs
from the speaker's page, and store them as presets. Spotify's podcasts are there too: search
for one, or open one you follow on Spotify, and tap an episode to play it. An episode cannot go
on a preset. The speaker sends what you search for to
Spotify, with the account it is linked to. Spotify Connect on third-party speakers needs **Spotify
Premium**.

Spotify may not play for some accounts, mostly newer ones: the speaker connects, but no music
plays. This comes from the account, not from the speaker. For those accounts Spotify refuses the
music to [librespot](https://github.com/librespot-org/librespot/issues/1649), the open-source
player SoundTap uses.

On a skip, the speaker closes and reopens the Spotify audio stream so buffered sound from the
previous track cannot come back. A track that ends by itself plays to the end, but fully
gapless transitions (as on live albums) are not guaranteed. Audio already queued at the output
still causes a short delay before a change is heard, especially in multiroom.

### How do I set up Spotify?

Open Settings, Integrations, Spotify and choose *Set up Spotify*. Spotify plays on the speakers
with its own player, Soloist, which each speaker downloads from Spotify. For that you need
Spotify Premium and a key of your own (an API key), which you make once on Spotify's site; the
page links there. Paste the key, choose the speakers, and wait until each has installed the
player. Then choose each speaker once in the Spotify app, with the same account: the page shows
which are linked. If you used Spotify on your speakers before this update, set it up once.

The key stays on your speakers. SoundTap never shows it again, leaves it out of the support
archive and removes it at a factory reset. A version of Spotify's player works for 90 days; the
speakers fetch a newer one themselves, but not while Spotify plays. If Spotify refuses the key,
the page says so: paste it again or make a new one, and choose the speakers in the Spotify app
again. Replace key on the same page gives every speaker a new key, and Add puts Spotify on a
speaker that does not have it yet.

### Does AirPlay work? And Apple Home?

Most SoundTouch models had AirPlay 1 with Bose firmware. SoundTap includes **AirPlay 2** for
iPhone, iPad and Mac. Add the speaker to **Apple Home** as an AirPlay speaker. The SoundTouch
20 Series I and II had no AirPlay 2 from Bose; with SoundTap they have AirPlay 2 and Apple Home,
like every other model. Home shows the speaker's volume and sets it.

While the speaker plays its own sources (radio, Spotify, Bluetooth, DLNA, AUX), the Home tile shows
what plays and its play/pause and skip buttons work, with skip stepping through the radio
presets ([ADR 0139](../decisions/0139-home-tile-through-mediaremote-relay.md)). During AirPlay
playback the sending device shows and controls what plays: its own now playing, with
play/pause, skip and the time bar. The volume slider in the AirPlay picker or Control Center
and the phone's volume keys set the speaker's volume. On the SoundTouch 20
it needs SoundTap's own BCO app (ADR 0031), which the install puts on it.

When you stop AirPlay on the sending device, or pick that device itself to play on, the speaker
goes to standby about 3 seconds later. A pause keeps the speaker on AirPlay for 10 minutes, so
you can go on where you were.

### Why no Google Cast or Google Home?

Because it cannot be done honestly.
This is about casting to a SoundTap speaker; the other way round, a SoundTap speaker playing
along to a Cast device, is in the API only ([Can other speakers play along?](#can-other-speakers-play-along)).
Google Home only adopts speakers that hold a certificate signed by Google; there is no open
mode, and faking one is not something SoundTap would ship. Casting itself
also needs the service's own receiver app, a web page that needs a browser the speaker does not
have. Android phones can use Spotify Connect, Bluetooth or UPnP/DLNA apps such as BubbleUPnP
instead, and Music Assistant plays Deezer, Tidal, Qobuz, YouTube Music and
Apple Music to the speakers over AirPlay or UPnP/DLNA (see [Music Assistant](music-assistant.md)).

### Alexa?

No. There is no open way to make a speaker an Alexa device.

### MQTT?

Yes. Enter your MQTT broker under *Settings → Integrations → MQTT* and the speaker publishes
its state and listens for commands, so any MQTT client can use it (Node-RED, openHAB, Domoticz,
ioBroker, scripts). While the bridge is enabled, it also publishes discovery configuration
for compatible hubs. Hubs can also send it audio through UPnP/DLNA, and announcements
through the speaker's notify API.

**Topic reference.** `<base>` is the base topic from the settings page (default
`soundtap/<deviceID>`). State topics are retained; payloads are plain text except for the JSON update state.

| Topic | Direction | Payload |
|---|---|---|
| `<base>/availability` | state | `online` / `offline` (last will) |
| `<base>/volume/state` | state | `0`..`100` |
| `<base>/power/state` | state | `ON` / `OFF` (`OFF` = standby) |
| `<base>/mute/state` | state | `ON` / `OFF` |
| `<base>/preset/state` | state | name of the preset that plays, `None` when none does |
| `<base>/station`, `/track`, `/artist` | state | current station, track, artist |
| `<base>/status` | state | `playing` / `paused` / `stopped` / ... |
| `<base>/sw_version`, `/model` | state | SoundTap version, speaker model |
| `<base>/update/state` | state | JSON `installed_version`, `latest_version`, optional `release_url` |
| `<base>/volume/set` | command | `0`..`100` |
| `<base>/power/set` | command | `ON` / `OFF` (anything else is ignored) |
| `<base>/mute/set` | command | `ON` / `OFF` (anything else is ignored) |
| `<base>/preset/set` | command | the name of one of the six presets |
| `<base>/transport/<key>/set` | command | any payload; `<key>` is `play`, `pause`, `stop`, `next` or `previous` |
| `<base>/update/install` | command | any payload; installs the latest offered SoundTap release |

The retained discovery configs go under the *discovery prefix* (default
`homeassistant`, the prefix compatible hubs listen on; change it if your hub uses another).

### I used Home Assistant's SoundTouch integration

That integration talks to Bose's API on port 8090, which SoundTap does not have. Add the speaker
with the [SoundTap integration for Home Assistant](https://github.com/stein155/soundtap-ha),
which *Settings → Integrations → Home Assistant* links to. Without it, Home Assistant's **DLNA
Digital Media Renderer** integration gives a media player, and [MQTT](#mqtt) gives power, volume,
presets and what is playing.

### Multiroom?

Yes, through [Snapcast](https://github.com/badaix/snapcast): grouped SoundTap speakers play the
same music in sync, each at its own volume. As on stock, the volume buttons and the
remote change only the speaker they belong to; play, pause and skip on a grouped speaker act
on the whole group. Any SoundTap speaker can lead. Another Snapcast client, for example
`snapclient` on a computer, can play along too: see the next question.
The stream is lossless FLAC, which Snapcast clients play as built upstream. Who groups with whom,
how many, how close in sync and what happens when the network drops is under
[what works on which model](features.md#multiroom).

A group whose speakers go to standby together stays a group: switching on the speaker that led
brings the others back with it. A speaker of that group that you start on its own, with a key
on it, its remote or the app, leaves the group; a stereo pair stays together. An alarm wakes
only its own speaker, or both of a stereo pair: the others of its group, and the devices under
*Other devices*, stay off while it sounds, and join again once you pick another source.

### Can another Snapcast client play along?

Yes, another Snapcast client can, for example `snapclient` on a computer. Only a speaker that
leads a group lets it in, so group two speakers first.

1. In the SoundTap app, open the player, tap *Group* and turn on a second speaker.
2. On a computer on the same Wi-Fi, run `snapclient`. It finds the speaker that leads by
   itself, or give it the address with `snapclient --host SPEAKER_ADDRESS`. The speaker that
   leads announces itself as *Snapcast* followed by its name.
3. Back on the *Group* page, open *Other devices*. The client is listed by its name, not yet
   playing along and muted. Turn its switch on to play along, and set its volume or mute it
   there.

A device that is gone shows *Not connected*; *Forget* takes it off the list until it connects
again. A device you added keeps the speaker findable while it is gone, for an hour after it was
last seen: a client that was stopped or went to sleep finds the speaker again and plays along
when it comes back, also when it was the only device playing along. The speaker takes no
changes a client sends it: volume, name and latency set in a client's own controls do nothing
on the speaker, so set the volume and mute on the *Group* page. A computer that plays a little
behind the speakers can start `snapclient` with `--latency` and the milliseconds to play
earlier, for example `snapclient --latency 100`. While the group plays, and for an hour after a device you added
dropped off, the speaker lets every device on your home network connect to it, and lists each
one on the *Group* page.

### Can other speakers play along?

Not from the app in 1.0. The speaker can play along to AirPlay speakers of other makers, Cast
devices and Bluetooth speakers, but only through its HTTP API, for those who script it: the
multiroom calls in the [API reference](api-stability.md). The app does not show these devices,
and a restart of the speaker switches them off. A Bluetooth speaker or headphones added as
such a device before 1.0 stay paired to the speaker until you forget them through the API
(`DELETE /api/devices/{device}/multiroom/clients/{id}`). Another Snapcast client plays along
from the app as before ([Can another Snapcast client play along?](#can-another-snapcast-client-play-along)).

### Does my remote work?

The remote works as before on the SoundTouch 10, 20 and 300, including holding a preset to
store it, except the thumbs up and down keys on the SoundTouch 10 and 20 remote: they do nothing,
because no SoundTap source takes a rating. On a SoundTouch 300 in standby a preset switches the
soundbar on and plays. Teaching the speaker another
infrared remote needs a development image with SSH; published releases cannot do it
([runbook](../../RUNBOOK.md#teaching-the-st10-an-ir-remote)).

### What do the buttons do?

- **AUX** (the source key): a tap switches between AUX and Bluetooth. Holding it picks
  Bluetooth, as on stock. A paired phone is forgotten on the speaker's Bluetooth page, one at
  a time. On a SoundTouch 20 Series I or II, which has no Bluetooth, it only picks AUX.
- **Bluetooth** (Wireless Link): a tap picks Bluetooth; holding it opens pairing.
- **POWER**: acts on the press. Holding it does nothing more: stock's low-power standby,
  which turns the network off, is not supported, because the speaker could then no longer be
  reached or woken from the app.
- **Volume −** with **Preset 1** for ten seconds resets the speaker; with **Preset 2** it
  opens the setup network; with **Preset 4** it installs a newer release if there is one.

During an update from the app, the buttons or a file uploaded on the Updates page, the Wi-Fi
light on a SoundTouch 10 or Wireless Link blinks white slowly (about once every one and a half
seconds) and the other lights are off. After the
Volume − and Preset 4 update or *Update* in the app it keeps blinking until the speaker restarts
into the new firmware. A file uploaded on the Updates page, Bose's own included, blinks while it
is written; the speaker then waits for you to restart it from that page. Leave the speaker
powered while it blinks. An amber light means something is wrong, not that an update is
running. The SoundTouch 20 shows the update on its display.

### Bluetooth and AUX?

Both work on the models that have them. Bluetooth is on the SoundTouch 10, the Wireless Link
and the SoundTouch 300; AUX on the SoundTouch 10, 20 and the Wireless Link. The SoundTouch 20
Series I and II have no Bluetooth.

A speaker left on AUX with nothing playing goes to standby after 20 minutes, as on stock,
unless auto-off is switched off under Settings → Speaker. The input's own hiss does not count
as sound; quiet music does.

To pair a phone, pick Bluetooth on the speaker: with nothing paired yet it opens pairing by
itself, as the Bose software did. Holding the Bluetooth key, or the button on the web page,
opens pairing for another phone. On a SoundTouch 300, use the button on the web page: holding
the remote's Bluetooth key does not open pairing once a phone is paired.

Press play on a paired phone and the speaker plays it, whatever it was playing: AirPlay,
Spotify, the radio, DLNA or AUX, as soon as its sound starts. From standby, or when nothing
plays, the phone's sound alone is enough. Over a source that plays, the phone has to say that it
plays as well: a notification sound does not end the radio. A phone that does not say so takes
over only when nothing plays; pick Bluetooth by hand then. A phone that says it plays but sends
no sound takes nothing: an iPhone with the Spotify app open says it plays while Spotify plays on
the speaker; when you then move Spotify's playback to the phone, the speaker's Spotify stops
and the phone's sound takes over. Connecting or pairing a phone that does not play takes
nothing that plays; a phone that connects or pairs while it already plays takes the speaker as
one you start.
When you start something else while the phone plays, that wins: the phone is paused and stays
connected for a minute.

One phone is connected at a time. When a second paired phone connects for audio, it takes
over: the speaker disconnects the first phone, without going to standby, and plays the new
phone once it sends audio.

### Can I pair two speakers as left and right?

Yes, any two SoundTap speakers, also of different models. In a
speaker's settings, open *Stereo pair*, pick the partner and the side this speaker plays. The
pair is a multiroom group in which each speaker plays one channel
([ADR 0107](../decisions/0107-stereo-pair-acts-as-one-speaker.md)). It acts as one speaker: the
power key, a preset key pressed or held, and an alarm set on either speaker act on both, also
from standby. The volume keys change only the speaker they belong to.

### Which languages?

The language picker offers 25 languages, including English, Nederlands, Deutsch, Français,
Español and Afrikaans. The page follows a supported browser language and falls back to English
otherwise. Choose another under *Settings → Language*. Translations are a good first
[contribution](../../CONTRIBUTING.md#ways-to-help).

### How do I report a bug?

Open *Settings → Connection and maintenance → Help and support → Support bundle* and hold a button on the speaker (not volume) for two seconds when the page asks; on a
SoundTouch 300, switch the soundbar on, then hold a preset key on its remote for about three seconds. Music keeps playing while the file is made. The browser saves one ZIP file; attach it to an
[issue](https://github.com/stein155/soundtap/issues/new). Nobody has to log in to the speaker
(release builds have no SSH), because the file holds what support would otherwise look up there:

- the diagnostics page: version, model, network, memory and disk, audio, multiroom, discovery
  and the state files;
- the versions and the health report, and the kernel's messages;
- every log in full: this boot's, and the last three boots' the speaker keeps;
- what the kernel kept of the previous boot: how it ended and, after a crash, its record.

Before the file leaves the speaker, every part of it goes through one filter: Wi-Fi passwords
and keys, the names of Wi-Fi networks, the MQTT password, Spotify's stored login, tokens, API
keys, passwords in stream addresses, public IP addresses, and the MAC addresses and serial
numbers of this speaker and the others it knows are replaced by placeholders such as
`<wifi-ssid-1>`. IP addresses on your home network stay: they show how the speaker sees it.
Everything inside is plain text, so you can read it before you post it.

### Can the speaker report its own crashes?

Only if you ask it to, and only through you. Turn on *Settings → Connection and maintenance → For developers → Offer crash reports*
and hold a button on the speaker to confirm; it is off until you do. When the speaker then finds a crash (the app stopped with an error, the
previous start ended in a kernel crash, or a music service kept failing and was put to rest), its
settings page shows a notice. *Report this crash* shows you the report word for word: what
happened, the SoundTap versions, the model, how long it had been running and the error itself,
with the same placeholders as the support bundle. *Open on GitHub* opens it as a new
issue in your browser, where you submit it yourself; attach the support bundle there, since the
report holds only the start of the error. There is no SoundTap server: the speaker sends nothing.
A crash you reported or dismissed is not offered again
([ADR 0126](../decisions/0126-opt-in-crash-reports-without-a-server.md)).

---

## Security

### Is it safe on my network?

Like the original Bose software, it lets anyone on your network control the speaker, and
there is no login on its web page. Published
packages, alphas included, have no SSH at all, so you never need to log in to the speaker
(only self-built development images accept a root login without a password): for a bug report, attach the [support bundle](#how-do-i-report-a-bug). Use
SoundTap on a network you trust; see [SECURITY.md](../../SECURITY.md). Published updates are signed, and only a signed release the speaker fetches itself installs without you. A
file you upload, signed or not, installs only when you press a button on the speaker
(ADR 0048).

### Can I install my own builds?

Yes, without a key. Build SoundTap yourself, open the speaker's Updates page, choose *Other
ways* → *Upload a file* and pick your `.stu`. The speaker checks it and says it is not signed;
choose *Install firmware* and hold a button on the speaker to confirm. Every upload waits for
that press, so nobody else on the network can install one without it
([RELEASING.md](../../RELEASING.md#installing-your-own-builds),
[ADR 0048](../decisions/0048-signed-updates.md)). Once SoundTap runs, the USB stick at power-on takes
your build too, renamed `Update.stu` ([USB stick](install.md#usb-stick)).

### Why does the speaker ask me to hold a button?

Resetting, rebooting, changing Wi-Fi, forgetting a paired Bluetooth device or clearing all
Bluetooth pairings, pairing or removing an app, turning crash reports on, installing an uploaded
file and reading debug data only go ahead after someone holds a button on the speaker for two
seconds within a minute. Any button on the speaker itself counts except volume, which keeps
working while it waits; a short press and the remote do not count. A button you pressed just
before the page asked counts too: keep holding it for two seconds after the request appears. A
SoundTouch 300 has no buttons, so there you switch the soundbar on, then hold a preset key on
its remote for about three seconds. The soundbar only tells a hold from a short press while it
is on, and that hold then stores nothing. An app paired with the speaker took that hold once,
when it was paired, and goes ahead without one.

Choosing a Wi-Fi network from a phone on the speaker's own setup network needs no hold, as on
Bose's software: in setup mode after a reset or before the first setup, or after you put it in
setup mode with the buttons, also when you try again after a mistyped password. The hold is
still asked when the speaker opened its setup network by itself because Wi-Fi it was on is
gone, such as while the router restarts, and when the speaker is also on your network by
cable. Everything else from the setup network still needs the
hold ([ADR 0144](../decisions/0144-setup-ap-wifi-join-without-hold.md)).

While it waits, the lamps blink (the ST20 display says what the hold will do, such as *Hold a
button to reset*) and the web page shows the same request. The SoundTouch 300's lamps show
nothing, so there the page tells you when to hold. If another request comes in
meanwhile, it replaces the first, and the first request's page says so. Everything else, such
as volume, sources and presets, works without a hold.

Choose *Update* to have the speaker fetch a newer signed release. Confirm once in the app.
The speaker updates and restarts without a button hold. Every file you upload asks for the
hold, with or without its `.sig`, unless a paired app sends it: your own build, Bose's update
file, or a release you downloaded. These are the production rules; on a self-built development
image, which has root SSH, a device confirmation token can stand in for the hold.
See [ADR 0055](../decisions/0055-household-token-and-windows.md) and
[ADR 0118](../decisions/0118-update-button-without-press.md).
