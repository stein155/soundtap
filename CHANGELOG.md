# Changelog

What changed for owners of a speaker running SoundTap, release by release. The format follows
[Keep a Changelog](https://keepachangelog.com/en/1.1.0/), and versions follow
[Semantic Versioning](https://semver.org/). SoundTap releases use the `vX.Y.Z` tag
(`os-vX.Y.Z` up to 0.1.0-alpha.22); earlier releases also had separate `app-vX.Y.Z` sections.

## [Unreleased]

### Added

- Spotify: set up Spotify's own player, Soloist, under Settings, Integrations, Spotify. You make a key of your own on Spotify's site (Spotify Premium is needed), paste it once, choose the speakers, and each downloads the player from Spotify; then you choose each speaker once in the Spotify app, and the page shows which are linked. A speaker where the install fails can try again while the others go on. The page can add a speaker later, link one not chosen yet and replace the key on all of them. The speakers fetch a newer player themselves before the old one stops working after 90 days, but not while Spotify plays. The key never leaves the speaker through the app or the support archive, and a factory reset removes it. If you used Spotify on your speakers before, set it up once after this update.

### Removed

- Spotify: searching Spotify and browsing your playlists, artists, albums, liked songs and Spotify's podcasts have left the app. Find and play them in the Spotify app instead; presets and scenes with Spotify keep working.

## [v1.0.1] - 2027-01-02

### Security

- A program on the speaker can no longer forge the answer to a question another program asks over the system's message bus (D-Bus), for example to accept a Bluetooth pairing that SoundTap would refuse, nor use up the real answer. The speaker carries D-Bus's upstream fixes (CVE-2026-143951 and CVE-2026-143952). This was a known limit of 1.0.0.
- Only SoundTap and its Bluetooth audio service may now talk to Bluetooth on the speaker. Before, any program on it could, for example to pair a device.

### Fixed

- Bluetooth: a minute after the speaker left Bluetooth, the phone that was connected then is disconnected, also when a second phone connected in that minute. Before, the second phone kept the first one connected as well.
- Spotify: two long songs in a row, such as two of six or seven minutes, now both play to their end. Before, the second could stop or be skipped, because the speaker held both songs whole in its small memory at the change of track.
- SoundTouch 20: a join whose access point never sent the handshake's first message, or whose keys
  the network card never took, no longer reports a wrong password: it ends as a timeout, which
  the speaker reports as refused. This changes the network card's image, so the update on a
  SoundTouch 20 takes longer.
- The Wi-Fi list no longer shows a network that was switched off up to about 40 s ago, or a
  network with the security it had before: it holds only what the scan just heard. This fixes the
  first half of a known limit of 1.0.0 on the SoundTouch 20; playback from the network can still
  pause briefly during the search.
- SoundTouch 300: the remote's power-off no longer leaves the volume at the level the soundbar
  reports on its way to standby, so the volume the app shows no longer jumps. This was a known
  limit of 1.0.0.
- Lamps: while the speaker starts, the SoundTouch 10 keeps its start-up wave going until it is
  on its network or someone wakes it, and no model blinks the Wi-Fi lamp amber any more before
  its first join has begun; a network still missing after a minute, and the setup network, show
  amber as before. This was a known limit of 1.0.0, seen on the Wireless Link and the
  SoundTouch 10.
- Group: the speaker that leads a group no longer fills its log with *multiroom tap stall* lines, up to eleven a second, when some sound stays waiting on its way to the other speakers while they play on fine. The log could rotate twice in 8 minutes and lose its history. Such a wait now counts as one stall, with one line when it begins and one when it ends. A real stall still shows at once, with its length.
- Group: a speaker that follows another no longer drops out, and goes silent for 10 to 20
  seconds, when the leading speaker's Wi-Fi holds the sound up for 2 to 6 seconds. It now
  waits up to 6 s instead of 2 s for the leading speaker's clock, and the sound catches up by
  itself.
- Group: when a following speaker reconnects, the leading speaker keeps sending the group's
  sound and keeps its own sound delayed for 10 s, instead of stopping both until its next check
  found the speaker back, which skipped and then repeated a moment of the leading speaker's own
  sound. A speaker taken out of the group, or leaving it, is not waited for.
- Group: after the leading speaker's Wi-Fi held the sound up, a following speaker's sound comes
  back as soon as the network does. The leading speaker no longer first sends the sound that is
  already too late to play, up to 2.4 s of it after a 3 s hold-up in a test, and the clock
  messages that keep the speakers in step go ahead of the sound that waits.
- Spotify: after a skip on a busy speaker the new track now starts once it has 300 ms in
  hand, instead of playing the first few blocks, stopping and starting again up to four
  times.
- Spotify: a speaker muted while another device played no longer stores volume 0 when a preset
  makes it Spotify's active device, so after a restart it no longer comes back unmuted at
  volume 0. A restart of Spotify's player while muted no longer lifts the mute either.

### Changed

- Health: `tapLateFrames` now counts every frame a group's leader passed on while more than
  250 ms already waited for the other speakers, instead of only each stall's largest backlog.
  A minute behind now shows as a minute of frames, not as one peak.
- Health: a speaker that follows a group now reports the 20 ms blocks it played without sound
  while the leader plays as `followerSilenceBlocks`, also while it is muted, and also when a
  whole 10 s went silent. Before, such holes were only in its log.
- Spotify: a skip starts the next track sooner. Once the current track has played 10 seconds and
  is fully downloaded, the speaker already loads the first seconds of the next one, and loads them
  again when the queue, shuffle or autoplay changes what comes next. On a SoundTouch 20 a skip to a track not loaded ahead took 1.3 to 4.5 s, one
  loaded ahead about 0.6 s.
- Spotify and groups: a SoundTouch 20 spends less of its processor at a change of track and while
  it leads a group. A change of track starts three small programs instead of about thirty, Spotify's
  player no longer adds dither noise to its samples, and the group stream is encoded without
  checking every frame again.

## [v1.0.0] - 2027-01-02

### What this release is

- SoundTap 1.0.0 is the first stable release, after 57 alphas. It replaces Bose's software on
  the speaker, so the speaker keeps working without Bose's app and cloud, with no account.
- SoundTap 1.0.0 was tested on the SoundTouch 10, the SoundTouch 20 Series I and II, the
  SoundTouch 300 and the Wireless Link adapter: the four reports are in `releases/v1.0.0/` of the
  repository. What runs on which model is on
  [what works on which model](https://github.com/stein155/soundtap/blob/main/docs/owners/features.md).
- A speaker on an alpha is offered 1.0.0 on its Updates page. A speaker on 1.0.0 or later is
  never offered an alpha again; alphas stay test versions, marked *Pre-release* on GitHub.
- From 1.0.0 the documented HTTP API (the reference at `soundtap.local/docs`) is stable: a route
  or field is deprecated for at least one full minor release and 90 days before it goes
  ([API stability](https://github.com/stein155/soundtap/blob/main/docs/owners/api-stability.md)).
- From 1.0.0 the settings on the speaker survive every later update, and a release gets security
  fixes as [SECURITY.md](https://github.com/stein155/soundtap/blob/main/SECURITY.md) says.

### Known limits

- The speaker's web page and API have no login: anyone on your network can control the speaker.
  Use it on a network you trust.
- The SoundTouch 20 Series III and the SoundTouch 30 install from this package but have not been
  tested; SoundTap stays on them only once you say that sound and network work. The preview
  models install only from the preview package and are not validated.
- Playing along to AirPlay speakers of other makers, Cast devices and Bluetooth speakers is not
  in the apps in 1.0. It works only through the HTTP API, and a restart of the speaker switches
  those devices off. Your SoundTap speakers group with each other, and another Snapcast client,
  for example snapclient on a computer, can play along from the Group page.
- Only SoundTap speakers group with each other, not speakers still on Bose's software. Keep
  every speaker in a group on the same SoundTap version.
- Bluetooth is not on the SoundTouch 20 Series I and II. The Wireless Link adapter has no
  USB-stick recovery: it goes back over ROM USB with `soundtap-recovery`.
- Wi-Fi: open, WEP, WPA and WPA2 networks. A network that allows only WPA3 does not work; a
  mixed WPA2/WPA3 network joins over WPA2.
- Spotify Connect needs Spotify Premium, and Spotify can refuse a search from the speaker; the
  speaker's page then offers Spotify's own search.
- SoundTouch 20: AirPlay takes a while to start when you switch to it, and the first Spotify
  start can stutter briefly. With a queue from a media server, the title and the time of the next
  track show about 7 seconds before you hear it.
- SoundTouch 20: when you search for Wi-Fi networks, we can still show a network that is gone
  for up to about 40 seconds, and playback from the network can pause briefly during the search.
- SoundTouch 300: when you switch the soundbar off with its remote, the volume the app shows can
  jump to another level.
- A program already running on the speaker can forge the answer to a question another program
  asks over the system's message bus (D-Bus, CVE-2026-143951), for example to accept a Bluetooth
  pairing that SoundTap would refuse. Nothing on your network, over Bluetooth or in a stream
  reaches it directly. The fix comes in 1.0.1.
- At power-on the Wireless Link adapter's Wi-Fi light turns amber for a moment before it joins
  the network, although nothing is wrong, and the SoundTouch 10 does not show its start-up wave
  of lights. Sound and control are not affected.
- The desktop apps are not signed yet: macOS and Windows ask once before the first start. There
  is no iOS app.

### Changed since 0.1.0-alpha.57

- Announcements and chimes, SoundTouch 300 and the SoundTouch adapter (preview) on a Bose product that sets the volume: a doorbell, alarm tone or chime is now as loud as the music it interrupts, or as loud as asked when that is lower. Before, the soundbar or the product lowered it by the volume a second time, so at a low volume you heard the music dip and almost nothing of the announcement.
- Bluetooth: switching the speaker on after you switched it off while a phone played now goes back to Bluetooth, paused, and calls the phone. Before, it played the last radio station, because the speaker could not see that a phone was paired.
- USB backup and rescue: every release now carries the rescue tool `soundtap-recovery`, ready to run, as `SoundTap-X.Y.Z-recovery-linux-x64.tar` for a Linux PC and `SoundTap-X.Y.Z-recovery-linux-arm64.tar` for a 64-bit ARM Linux computer, with `SoundTap-X.Y.Z-recovery.SHA256SUMS` to check the download, its source and its SBOM. On a Mac, the program that talks to the speaker over USB is built from that source. See [Backing up a speaker over USB](https://github.com/stein155/soundtap/blob/main/docs/owners/usb-backup.md#getting-the-tool).
- Owner pages, website, web installer and Google Play listing: they no longer call SoundTap alpha software. The page has no login, installing replaces everything on the speaker, and some models are not tested yet; those warnings stay.
- Apple Home: a speaker in standby keeps its tile with a station to start. Before, the tile could say the controls were not available after the speaker went to standby from AirPlay, was renamed or started up.
- Spotify: what you start again right after turning the speaker off now plays. Before, it could stay paused without a word, because the speaker finished turning off only after Spotify had already started again.
- Spotify: turning the speaker off, or picking another source, just as Spotify starts now sticks. Before, a Spotify preset or alarm that was still loading, or a song resumed on a phone, could now and then turn the speaker back on by itself, or take over from the radio or AirPlay, and play Spotify.
- Spotify: a podcast episode or a mix of several hours now plays to its end. Before, it could stop after one to four hours, and until something else was played the speaker could not install an update.
- AirPlay: sound from a video app or a browser now plays the first time it is sent. Before, the phone could say the connection was lost until you connected again, because the speaker went to standby when the sender set its sound up a second time, as such apps do at the start and on a seek. The speaker now goes to standby about 3 seconds after AirPlay ends, not at once.
- AirPlay: when you end AirPlay on an iPhone, by picking the iPhone itself to play on, the speaker now goes to standby about 3 seconds later. Before, it stayed on AirPlay for 10 minutes, because the iPhone pauses before it leaves and a paused session is kept for a resume.
- AirPlay: some senders now connect at the first try. Before, AirPlay could now and then refuse to connect at the first try with some senders, about one try in 256, because the speaker sometimes sent a pairing value that was too short. This was seen with OwnTone; whether an iPhone minds is not known.
- Starting from standby: the first thing you play after the speaker has been off for more than half a minute now starts as quickly as it does right after turning it off. Before, AirPlay could start about a second later, on the SoundTouch 20 about 5 seconds later.
- Bluetooth: a phone that forgot the speaker now pairs with it again while pairing is open. Before, pairing failed until you also forgot the phone on the speaker's Bluetooth page, because the speaker still kept the phone's old key and refused the new pairing without asking.
- Bluetooth: pressing play on a paired phone, tablet or computer now takes the speaker from whatever it plays: AirPlay, Spotify, the radio, DLNA or AUX. Before, a phone took the speaker only from standby or when nothing played, and you had to pick Bluetooth by hand. A notification sound from the phone, connecting or pairing a phone that does not play still take nothing that plays, and a phone that does not tell the speaker it plays takes it only when nothing plays.
- Bluetooth: a phone with the Spotify app open no longer takes the speaker from the Spotify you started on it. Before, starting a Spotify preset while an iPhone was connected over Bluetooth with Spotify open had the speaker switch to Bluetooth a few seconds later and stop Spotify, because the phone said it was playing while it sent only silence. A phone now takes the speaker when its sound starts, from standby too, so a phone that only says it plays, or sends silence, takes nothing. Moving Spotify's playback from the speaker to the phone still switches the speaker to the phone.
- Bluetooth: pressing play on a phone just after the speaker was turned off or switched away from Bluetooth now plays. Before, the pause the speaker sends a phone when Bluetooth is left could reach the phone after it had already taken the speaker back, which then stayed on Bluetooth without sound.
- Wi-Fi, SoundTouch 20 and the models with its network card (SoundTouch 30 Series I and II, Portable, the first SoundTouch adapter): a wrong Wi-Fi password is now reported as a wrong password. If the speaker was already on that network, it goes back to the password that worked, as the other models do. Before, the speaker said the network refused it and stayed off the network until you set it up again.
- Group, SoundTouch 300: speakers that follow the bar no longer lose their sound while an app has the settings open. Before, every read of the settings asked the soundbar for its bass module and rear speakers, and each such ask could hold up the sound for the followers for up to three quarters of a second. The speaker now asks at most once a minute, so a bass module or rear speakers paired or switched on later show up within about a minute.
- SoundTouch 300: a tap of a preset on the remote plays it and no longer stores it; holding the key stores it once, and in standby a preset switches the soundbar on and plays. SoundTap took the remote's one key frame, which the soundbar sends when a key is let go, for a press that never ended, so a tap could store whatever played, which could leave every preset on one station, and play, pause, next, previous and power could act twice. The remote's keys now work as with Bose's software: the soundbar says what a key does. To confirm a request, such as an update or a reset, switch the soundbar on and hold a preset key on the remote for about three seconds; that hold only confirms and stores nothing, and a tap confirms nothing.
- Support bundle and log: downloading the support bundle (Settings or *What’s wrong?*) or opening `/api/debug` while music plays no longer makes the sound stutter. Before, hiding the passwords, network names and serial numbers in it took the processor of a SoundTouch 10 for most of some 20 seconds, and Bluetooth stuttered all that time. It now does about a tenth of that work and makes way for the sound while it works, and a second request while one is being made gets that same bundle. What the bundle holds, and what it hides, is unchanged.
- Updates: a package that the speaker refuses after it has written it, because it does not match its signature, is now wiped from the memory it was written to. Before, the wipe itself was refused, so the unusable copy stayed there until the next update. The speaker never started it.
- Updates: an update is no longer refused with "storage full" on a speaker that has room for it. Before, the speaker asked for about 7.3 MB of free storage, enough for the largest update it could take, so a speaker with 6.8 MB free could not install an update that needs about 6.6 MB. It now asks for what the update in hand needs, and still refuses one that does not fit before it changes anything. The warning about little free storage now shows only when an update may not fit.
- Updates: an update file you upload but do not confirm on the speaker now says that nobody held a button on the speaker in time, in Safari and Firefox too, so you know to try again. Before, those browsers said only that the install failed, because the speaker refuses the file before it has read all of it.
- Bluetooth: a phone that lost the connection and comes back within a minute now stays connected. Before, the speaker could disconnect it once when it was not playing yet a minute after it left; connecting again worked.
- Bluetooth: a phone that connects again while it already plays now takes the speaker from what plays, as a phone you start does. Before, the speaker could stay on, for example, Spotify until you paused and played on the phone.
- AirPlay: a phone or computer that starts AirPlay just after another one left the speaker now connects the first time. Before, the speaker restarted its AirPlay receiver when the first one left, and a sender that came within about a second was refused once.
- AirPlay: after you seek in OwnTone or Music Assistant, the speaker now shows that it plays again within about a second of the sound coming back. Before, it could go on showing paused while it played, because these apps send no resume after a seek.
- Support bundle: it now carries the list of what is mounted where (`system/mounts`) again. Before, it was left out without a word, because the speaker read it through a link it refuses to follow.
- Support bundle: it now lists what uses the memory: the kernel's memory lines, each program that holds more than 1 MiB, by name and size only, and SoundTap's own heap.
- Standby: a speaker that stays in standby now hands the free memory it keeps for later back to the system, at most 20 minutes after it went to standby and then every ten minutes. Before, the nightly refresh of the radio presets or a support read left it holding a few megabytes it did not use, which showed as less available memory for as long as it stayed in standby.
- Presets: a Radio Browser preset we take over from Bose's software now gets the station's picture from Radio Browser when Bose kept none. Before, it was stored without a picture.
- Updates: an update file picked with the signature file of another update is now refused at once, when the speaker checks the file. Before, the Updates page offered to install it and the install refused it only at its end.
- Group: when the speaker that leads a group is muted or turned down to 0, the other speakers now play on at their own volume, and so do the devices playing along with it. Before, muting the leader, or turning it down to 0, silenced the whole group.
- Group: a group that plays a radio station no longer drops out on every speaker about every 48 seconds. To keep the song and its cover up to date, the leading speaker looked both up online every 45 seconds, and on a busy leader such as the Wireless Link that took time from the sound it sends to the group. It now looks them up only when the station's song changes, and it reconnects faster to a server it has used before.
- Group: the leading speaker now puts the sound it sends to the other speakers ahead of the work that feeds it, though still behind its own sound, so a busy moment on the leader is less likely to cost the group sound.

### Security

- The speaker's software now carries the upstream fixes for the security problems found since alpha.57: OpenSSL 3.5.10 and expat 2.11.0 (Buildroot 2025.02.21), two fixes in its Bluetooth stack for data a nearby device sends, and three fixes from later 6.12 kernels for Wi-Fi frames and network error messages. The ones that concern code SoundTap does not build or does not reach are recorded as such in `os/ignore-cves.mk`.

## [v0.1.0-alpha.57] - 2026-12-29

### Changed

- Support bundle, SoundTouch 20 and 30: it now names the display settings the speaker's hardware selected at start-up, so a report about the display can be checked without opening the speaker.

### Fixed

- Spotify: what is started from SoundTap's Spotify page (`POST /api/devices/{device}/spotify/play`) is now started as a Spotify preset is. The speaker shows it loading at once, loads it once more when Spotify stops it before it starts, and shows that it did not start when it still does not play. Before, the speaker answered ok and could stay in standby with nothing playing, and pause, seek and next then did nothing.
- SoundTouch 20: while the speaker writes its network card after the first install, the display no longer checks the network for every frame it draws. If the greetings on that screen stop moving on, the speaker's log now says so once.
- SoundTouch 20: when SoundTap restarts the speaker, such as after the first install or an update, the display changes to the empty start-up bar. Before, its last picture stayed there while the speaker went down.

## [v0.1.0-alpha.56] - 2026-12-29

### Changed

- Build logs now show SoundTouch model names and generations, making it easier to find the checks for your speaker.
- Updated the libraries used for app navigation, text formatting and secure connections.

### Fixed

- This build includes the SoundTouch 20 and 30 display fixes described under alpha.55. We still need to confirm whether they clear the reported bands and dots on a SoundTouch 20 Series I.

## [v0.1.0-alpha.55] - 2026-12-28

### Removed

- The settings backup and restore (`GET /api/devices/{device}/backup` and `POST /api/devices/{device}/restore`), which no app used any more. An ST10 or ST20 that loses its codec script now gets it back only by a reinstall from stock.

### Fixed

- SoundTouch 20 and 30 displays now use the panel settings selected by the speaker’s hardware. The screen also refreshes when the standby clock is off, retries interrupted updates and dims before replacing a bright picture. We still need to confirm whether this clears the bands and dots reported on a SoundTouch 20 Series I.

- AUX on the SoundTouch 20: music from the line input now plays. Before, the speaker switched to AUX and showed it, but played silence, because it listened for the input on a line of the audio chip that carries nothing; it now listens where the original Bose software did.
- Group API: a SoundTap speaker taken out of a group through its leader (`PUT /api/devices/{device}/multiroom/clients/{id}/membership` with `member` false) now leaves the group and goes to standby. Before, it stayed silent on the group's source, still naming the leader, until it was told to leave on its own page. A speaker that has meanwhile moved on to another group, or is joining one, when a leader's release reaches it late now stays with its new group, if it knows that group's leader by id, as a speaker grouped from the app does.
- Spotify Connect: the first track now shows its title, artist and cover when the Spotify app starts playback on the speaker. Before, the speaker could show only Spotify until the track changed.

- Group: an AirPlay speaker of another maker that plays only AirPlay 2 now plays the music when switched on as an output through the API. Before, it played only a hiss: the speaker asked it to follow its own clock, which such a speaker accepts but does not play by. The speaker now opens the session as other AirPlay senders do: it introduces itself as they do, asks for the timing they use, gives the volume and where the music starts before it starts, and sends the music 1.5 s ahead; only a device that refuses that timing gets the clock as before. When the speaker itself sounds the music sooner than 1.5 s after it is mixed, such a device plays up to half a second behind it.
- Group: an AirPlay speaker of another maker that plays only AirPlay 2, switched on as an output through the API, now also plays along when the speaker could not search the network as the music started, for example while its Wi-Fi was still coming up after a power cut. Before, the speaker could then send it classic AirPlay from what it had stored, and it stayed silent while its row said it played. The speaker now searches again a little later while the music plays, and when a search finds that a device takes the other kind of AirPlay, it plays to it again that way.
- Home and Group pages, in the web page and the apps: while an alarm plays on a speaker that leads a group kept in standby, the other speakers of that group now show as rooms of their own, in standby. Before, the pages showed them in the group, as if they played along with the alarm, although they stay off until you pick something else to play; switching one off there took it out of the group.
- Stereo pair: a preset chosen for the second speaker of a pair while it is off, as from the phone widget of that speaker or through the API, now switches the pair on with that preset on its leader, as the preset key on that speaker does; a preset that is empty on the leader is reported as empty. Before, that speaker woke by itself and played the preset alone, on its one side only.
- Support bundle, in the web page on an iPhone or iPad, in any browser and as an app on the home screen: once you have pressed the button on the speaker, a *Save* button now appears below *Download support bundle* (on the error page, below *Diagnostics*); tap it to save the file. Before, the speaker took the press, but no file came, because iOS saves a file only when you tap for it, and the wait for the press on the speaker took too long for that. Browsers on other devices and the desktop app download the file as before.

### Changed

- Owner pages, website and Google Play listing: what SoundTap promises about multiroom is now worded exactly, on one page, [what works on which model](docs/owners/features.md). Your SoundTap speakers play in sync, each at its own volume, and Snapcast players can play along. A group has no set number of speakers, and a follower that is on the network but cannot reach its leader for five minutes leaves the group. The website's text, the README images and the listing no longer say "multiroom with anything" or "every speaker in sync": SoundTap does not group with speakers that still run Bose's software.
- Group, in the web page and the apps: AirPlay speakers of other makers, Cast devices and Bluetooth speakers no longer show under *Other devices*, and *Add a Bluetooth speaker* is gone. In 1.0 they play along through the API only, which works as before; the Snapcast app and snapclient stay under *Other devices*. A device you switched on before stops at the update and is not switched on again by itself, as each start of the speaker now has these devices off until the API switches one on. A Bluetooth device added that way stays paired to the speaker until you forget it through the API (DELETE /api/devices/{device}/multiroom/clients/{id}).

## [v0.1.0-alpha.54] - 2026-12-26

### Fixed

- Settings and setup: when the speaker refuses a name or a time zone, the page now says why, in your language: the name has no visible character, is longer than the speaker takes, or holds a character it does not take, or the speaker does not know the time zone. Before, it said only that the speaker did not accept what was entered. The API sends this as `reason` beside `code` in its error answer to PUT /api/settings.
- Settings API: the standby clock and the alarm no longer take `Local` as their time zone. The speaker reads it as its own zone, which is UTC, so a clock or alarm set that way through the API ran off by your offset from UTC. The settings page always sends a town's zone and is not affected. A backup taken with `Local` still restores: the speaker keeps its own clock, and an alarm rings as before.
- Stereo pair whose leader still runs SoundTap 0.1.0-alpha.52 or older: power pressed on the second speaker while it is off and the leader already plays now leaves the leader playing, and the second speaker joins it. Before, the leader went off as well, and the whole pair was silent.
- Updates, with several speakers updating at once: the update screen now goes on following a speaker that is still downloading or installing after a moment without an answer, as when the speaker that serves the page or the app restarts into its own update. Before, it said *SoundTap couldn't be installed* while that speaker went on installing, and pressing *Update* again answered that another firmware operation is in progress. When the speaker answers that way while it is installing, the update screen now follows that install to the end; with nothing installing, as during a restore, it stays a refusal. A slow download, as with several speakers at once, also no longer ends in *Update failed* while the speaker still reports how far it is.
- Group: a speaker that plays to an AirPlay, Cast or Bluetooth device under *Other devices*, with no other speaker or Snapcast device listening, no longer also sends its sound to its Snapcast server. Nobody received it, but encoding it took about a seventh of the processor of a single-core speaker such as the Wireless Link, on top of sending to the device, and the support bundle counted a multiroom tap stall each time the server fell behind, about 30 in 45 seconds.
- Auto-off on AUX: a SoundTouch 10, 20 or Wireless Link left on AUX with nothing playing now goes to standby after 20 minutes, as on the Bose software. Before, the faint hiss of the input counted as sound, so a speaker on AUX never switched itself off. Quiet music still counts as sound, and the switch under Settings → Speaker still turns auto-off off.
- Auto-off on AUX: a speaker left on AUX with nothing playing now goes to standby after 20 minutes, as on the Bose software. Before, the faint hiss of the input counted as sound, so a speaker on AUX never switched itself off. Quiet music still counts as sound, and the switch under Settings → Speaker still turns auto-off off.
- Now playing, in the web page and the apps: a very long title, artist or album, as a classical piece on Spotify or a station's song text can have, is now cut short after two lines, so the artwork and the controls stay on the screen. Before, on a small phone such as an iPhone SE, the artwork disappeared, and with a longer text the play, skip and volume controls were pushed off the bottom of the screen, where they could not be reached.
- Pause and play on Spotify, a podcast or a phone on Bluetooth, in the web page and the apps: the button now changes as soon as you press it. Before, on the speaker you had picked, it went on showing the old state until the speaker answered, which with Spotify can take a few seconds.
- Web page and apps: a Spotify item without a cover, such as a local file in a Spotify playlist or a track whose cover has not come in yet, no longer makes the page ask TuneIn for a logo under the Spotify address. Before, that address (of the track, playlist or your Liked Songs) went to TuneIn's image server, which only answered that it had no such logo.
- Now playing, in the web page and the apps: when the speaker goes to standby or switches to an input such as Bluetooth or AUX while the page is open, the background (and, in the browser, the status bar) no longer keeps the colour of the cover that played before. It now goes dark, as when you open the page with nothing playing.
- Speaker name: a name made only of characters nobody sees, such as zero-width spaces, is now refused. Before, the speaker took it and showed up as a blank name in every app and speaker list. A backup taken while a speaker had such a name, or such an AUX input name, restores and keeps the names the speaker has, and such a name from Bose at a first install gives the default name.
- Support bundle: the name of an app or hub you paired with the speaker, often named after its owner, no longer shows. The bundle lists each paired client as *client-name-1*, *client-name-2* and so on, and a log line that names it shows the same label. A name shorter than six letters, such as "api", stays in the logs, so that words the logs use are not taken out.
- SoundTouch 20 Series I and II: the AUX key on the speaker now only picks AUX. Before, a tap while AUX played, or holding the key, switched to Bluetooth, which these speakers do not have, and the speaker stayed silent until the next tap.
- Radio: stations that TuneIn lists only by a playlist link (*.pls* or *.m3u*), such as KINK, KINK DNA, Cream and a number of local stations, now play, with their song shown. Before, they did not start.
- Support bundle and log: the listen key of a premium stream you added as your own station no longer shows when the stream takes it without a name after the question mark, as some internet radio services do (`stream?<key>`). Before, only a key with a name, such as `?key=` or `?token=`, was hidden. A plain number there, as some players add, stays.
- Speaker name, in the settings and in setup: a name longer than the speaker takes is now cut to fit when you save it, at a whole character. A name in Cyrillic, Greek, Chinese, Japanese or Korean, or with many accented letters, fits the field long before it fits the 63 bytes the speaker takes, and Save then failed with only *invalid request*. Such a name now keeps its first 31 Cyrillic or Greek letters, or 21 Chinese, Japanese or Korean characters.
- Web page and home-screen app: when the page's script fails to load, for example on a weak Wi-Fi or while the speaker restarts, the page now tries again by itself every few seconds. Before, it stayed on the SoundTap launch screen for good, and a home-screen app has no reload button, so it had to be closed and opened again.
- Web page on a tablet held sideways: the on-screen keyboard no longer switches the page to the phone layout. Before, on a tablet such as an iPad in landscape, the keyboard coming up for the search field closed the search and lost what you had typed, so searching was not possible there.
- Radio: a stream URL of your own that is a *.pls* or *.m3u* link, as many stations offer on their site, now shows the song that plays. Before, the station played but showed only its name, because the song was looked for in the link instead of in the stream it names.
- SoundTouch 20 display: an alarm that fades in no longer shows the volume for each step it turns up, which kept the display lit for the whole fade. Pressing volume up at the top of the range, or the maximum volume you set, now shows the volume as every other press does; before, the display showed nothing. On a stereo pair's second speaker, a preset key now shows the name of the preset the pair plays, the first speaker's, instead of its own preset's name.
- Radio: searching and browsing stations now also finds stations that stream only in AAC or HLS, such as BBC Radio 1 to 6 and Radio Paradise. Before, the web page and the apps showed only stations with an MP3 stream: a search for *BBC* found none of the BBC's own stations, and one for *Radio Paradise* only stations with a similar name.
- Recently played: a Spotify entry the speaker will not play, for example while no Spotify is linked to it, now says *(speaker) refused that* instead of *(speaker) is not responding*.
- Podcasts: a show whose feed says it has moved to a new address now goes on there once that address answers with a podcast. It stays followed on every speaker, with where you were in each episode and what you have heard, and presets, alarms and scenes with the show keep working. Before, the speaker kept reading the old address, so new episodes stopped coming once the old one was switched off.
- Podcasts: for a show whose feed does not say how long its episodes are, *Continue listening* and the show's page no longer show an episode you are halfway through as *1 min left* with a full bar; they show no time left until the episode is played again. Such an episode that the feed has since dropped, or that went on while the feed could not be read, no longer counts as heard as soon as you stop it, and you can skip ahead in it past where you were.
- Podcasts: an episode shorter than ten seconds, such as a short trailer, now counts as heard once it plays to its end, and an episode you have heard stays heard when you start it by mistake and stop it within ten seconds. Before, the short one stayed under *New*, and a preset or an alarm set to the newest episode you have not heard started that same episode again at every press; the one started by mistake came back under *New* too, and such a preset started it again from where you had stopped it.
- Phone app: the blurred cover behind the player and its colour wash now come back the next time a station or track is shown whose picture could not be loaded once, for example while the speaker restarted. Before, that picture stayed grey until the app was closed. An app left open for days also no longer holds on to every cover it has shown.
- Home page: *Recently played* and your favorites are now read again when you come back to a page or app you left open, for example when you unlock your phone the next morning. Before, they stayed as they were when you last looked, without what an alarm or another phone played or saved meanwhile, and *Recently played* went on saying *now* or *2 minutes ago* for something that stopped hours before.
- Home page: a page or app you left open now reads Spotify's state on the speaker again when you come back to it. Before, once the speaker had been picked in the Spotify app meanwhile, for example on another phone, the Spotify card went on saying to pick it there until the page was reloaded.
- Podcasts: an episode paused on one speaker now goes on where another speaker has since left it. Before, after you paused in one room and listened on in another, Play on the first speaker went back to where you had paused there and played that part again, and when it stopped, every speaker took that older place as where you were.
- Stereo pair: holding a preset key on the pair's second speaker now stores what the pair plays on that preset, as it does on the first speaker. Before, the pair switched to what that preset held instead, and the display showed no *Save as preset*.
- Stereo pair: the *Group* page no longer splits a stereo pair. On the pair's page, *Ungroup* let the second speaker of the pair go too, as did its switch: it went to standby, and played only its one side when switched on again; it now stays, with its own volume, and is marked *Stereo pair*. Another speaker's page no longer offers a pair to play along: joining let the second speaker go, and the first played only its side of the other speaker's music. When the pair also leads other speakers, the *Stereo pair* settings now name the right partner, and *Unpair* lets that partner go instead of one of the others, and the speaker list says *Plays only left* (or right) when such a pair lost its partner.
- Scenes with a Spotify playlist, on speakers linked to two Spotify accounts: the scene now plays the playlist from a speaker whose account can open it. Before, it could start on a speaker whose account could not, such as for a private playlist of the other account, and then the playlist did not play.
- Group: a Cast device under *Other devices* now shows a Cast picture, as an AirPlay or Bluetooth device shows its own. Before, it showed a speaker.
- Scenes with Spotify: a scene with a stereo pair whose first speaker is not linked to Spotify now plays on another speaker of the scene that is, and names the pair as not playing along, since a pair cannot join another speaker. Before, nothing played and every speaker was named as not playing along. When none of the scene's speakers is linked to Spotify, the app now says Spotify isn't available and which speaker to pick in the Spotify app, instead of only that they do not play along.
- Podcasts: under *Continue listening* and *New*, a long show name no longer cuts off what is left of an episode or how long it is; only the name is shortened. Before, in a long language or with a long name, the line could end in the show's name with the time left gone.
- Web page and desktop app, with a keyboard, a screen reader or high contrast: in high contrast a text field, a list to pick from and the search field now show which one has the focus; PageUp and PageDown move a slider by a tenth of its range; the bar that opens the player and the speaker bar at the foot of the page now give a screen reader both their lines, in the phone apps too, such as what plays and that the speaker is offline or updating, and the sleep timer button gives the time left; a show's name on its podcast page, and an album's or playlist's on its Spotify page, is a heading under the page's title, and a settings group without a title is no longer announced as an unnamed region. Before, the focus did not show in those fields, the delay slider took two hundred presses from end to end, and a screen reader heard only *Speaker: Kitchen* or *Sleep timer*.
- Stereo pair: an alarm set on the pair's second speaker now sounds on both speakers, as one set on the first does. Before, only that speaker came on and played the alarm on its one side, while the other stayed off. Switching the alarm off or deleting it on the second speaker while it sounds stops it on both. When the first speaker cannot be reached, the second one still sounds the alarm by itself.
- Stereo pair: with keep groups off (`multiroom.keepGroups` in `/api/settings`), switching the pair off now also lets go of the other speakers that played along with it, as it does for a single speaker. Before, they stayed in the pair's group and came on again with it. The pair's two speakers stay together, as before.
- Stereo pair: turning the volume up or down in the Spotify app now moves both speakers of the pair by the same step, as the pair's volume slider in SoundTap does. Before, only the first speaker changed, so each change from the phone put the pair further out of balance.
- Stereo pair: turning the volume up or down with AirPlay, on the iPhone, in Control Center or on the Home tile, now moves both speakers of the pair by the same step, as the Spotify app does. Before, only the first speaker changed, so each change put the pair further out of balance.
- Stereo pair: the group volume on the pair now moves only the pair's two speakers, unless `multiroom.syncVolume` is on in `/api/settings`. Before, it turned the other speakers that played along up or down too.
- Stereo pair with a maximum volume: turning the volume up in the Spotify app once the first speaker has reached the maximum no longer turns the second speaker up. Before, each press past the maximum made the second speaker louder while the first stayed, so the pair went out of balance.
- Add speaker: speakers that still run Bose's software are now listed by name, in the same order at every search. Before, with more than one of them on the Wi-Fi, their order changed each time you searched.
- Speakers whose names hold a number are now listed in number order, such as *Bedroom 2* before *Bedroom 10*, in the speaker list, on the *Group* page, when copying presets and in the phone widgets. Before, *Bedroom 10* came before *Bedroom 2*. *Add speaker* now lists the speakers still on Bose's software in the same order.
- Wi-Fi setup: a hidden network that sends its name as blank bytes, as some routers and the links between the units of a mesh system do, is no longer listed among the networks nearby. Before, it showed as a row without a name, and when it was the strongest the setup page picked it to start with, so Connect was refused unless you picked your own network first.
- Web page: a speaker opened under the name your router gives it, such as `http://keuken/` or `http://keuken.fritz.box/` for a speaker called Keuken, now opens. Before, it said *This speaker does not answer to this name*: the page took only the speaker's `soundtap-` name in the router's domain, which the router never knew it by.
- Group: a speaker that plays along now stays in its group while its Wi-Fi network is gone, such as while the router restarts. Before, after five minutes without its Wi-Fi it left the group as if the leading speaker had gone, and once the network was back it sat in standby while the leader played on alone.

## [v0.1.0-alpha.53] - 2026-12-26

### Removed

- Speaker page: the notice after an update, such as *Update to 0.1.0-alpha.51: all OK* with its OK button, is gone, whether the speaker's check of itself passed or not. Some problems, such as an amplifier fault, a clock that is not set, or Spotify, AirPlay or group playback that keeps stopping, still show under *What's wrong?* in *Help and support*; the rest is only in the support bundle. The speaker still checks itself after an update and keeps the result there and in `GET /api/selftest`, now marked seen from the start, so an older app shows no notice either.
- The small notice over the player while a speaker updates now goes as soon as the update is done. Before, it said *Updated to …* and stayed in the apps until the update screen was opened and closed, and the *Updates* page said it once more. The update screen, when open, still ends with *Done*; in the desktop app too, which offered *Reload now* there, a reload that loaded nothing new.

### Fixed

- MQTT and Home Assistant: the speaker's *Preset* select now shows no preset once the speaker goes to standby or plays something that is not on a preset. Before, it went on showing the last preset played, and Home Assistant logged an *Invalid option* error each time the station changed. `<base>/preset/state` now carries the name of the preset that plays, matched by its station also after the preset was renamed, or `None`; the station's own name stays in `<base>/station`.
- Android widget: a podcast saved as a preset or playing now shows its cover, as on an iPhone. Before, the widget showed letters in place of a large picture, as most podcast covers are, and the phone downloaded it again at every update.
- MQTT and Home Assistant: a speaker you rename now shows its new name in Home Assistant within a few seconds. Before, the device there kept the old name until the speaker restarted or lost its connection to the MQTT broker.
- MQTT and Home Assistant: turning the volume up past the speaker's maximum volume now shows the maximum on the volume slider at once. Before, the slider stayed at the level asked for a few seconds and then jumped back.
- Stereo pair: choosing a preset for the second speaker of a pair in standby, from Home Assistant over MQTT or with play on its tile in the Apple Home app or Control Center, now switches the pair on with that preset, as its preset button does. Before, that speaker woke by itself and played the preset alone on its one side.
- Home page: opening the app or a browser tab, or waking a locked phone, when no other phone or tab had the speakers open no longer shows for a moment what they played and how loud they were when the last one closed, such as a station stopped hours ago. The page now waits for the speaker's own answer, which comes at once.
- Web page: in a tab left open while someone else updated the speaker, or on a phone that lost the Wi-Fi for a moment, the sleep timer's menu, the actions for a *Recently played* entry and storing a podcast on a preset now close with a short note to reload the page, and open normally on the next tap once the page can reach the speaker again. Before, the sleep timer gave way to *Something went wrong* for the whole page, and the other two left a note with *Reload now* in the page until it was reloaded.
- Web page: in a tab left open while someone else updated the speaker, or on a phone that lost the Wi-Fi for a moment, opening Settings, the search, *Recently played*, the podcasts or *Add speaker* now says the page could not be loaded, in its own place and with *Reload now*, and the player stays. Before, the whole page gave way to *Something went wrong* with a technical message and an offer to download a support bundle. A trial question that cannot load waits for the next load.
- Group: a speaker you take out of its group and then unplug or lose power within a few seconds now stays out of the group when it starts again. Before, the change could be lost with the power: the speaker came back still following that group, and came on and went to standby with it, without sound.
- Web page and desktop app with high contrast on, such as a contrast theme in Windows: switches, sliders, the bar on the speaker the page controls and the chosen option of a few now show. Before, a switch showed neither itself nor whether it was on, a volume or bass slider showed no level and no knob, the Speakers list did not show which speaker the page controls, and nothing showed which side a stereo pair speaker plays, which choice was picked in a row such as 12 or 24 hours or which page of the menu was open, and an update on offer lost its outline.
- Group: a Bluetooth speaker or headphones found under *Other devices* that you switch on while another Bluetooth device plays along, or an AirPlay, Cast or Bluetooth device switched on while four play along already, is no longer kept in the list. Before, such a Bluetooth device stayed there after the search, and when you later switched it on, it said *Not responding* and did not pair. It now leaves the list with the search, as the other devices found do.
- Group: a Bluetooth speaker or headphones under *Other devices* that did not pair when you switched it on, for example because it had just left pairing mode, now pairs as soon as *Add a Bluetooth speaker* finds it again. Before, the speaker tried again only after a pause of up to two minutes, by when it had forgotten the device the search found, so the row kept saying *Not responding* until you forgot it and added it again.
- Group: a phone or TV under *Other devices* that you turned on to play along, and that went to sleep or closed the Snapcast app, now finds the speaker again when it comes back within an hour, also when no other speaker was in the group. Before, the speaker stopped announcing itself as soon as that device dropped off, so the Snapcast app no longer listed it and the device could not play along again until you grouped a second speaker.
- Alarms: an alarm now wakes only the room of its speaker. Before, when that speaker led a group the evening before and *Keep groups* was on, the other speakers of the group came on with the alarm, each at its own volume, and so did AirPlay, Cast and Bluetooth devices left switched on under *Other devices*. They now stay off while the alarm's music or tone plays, and join again as before once you switch to another source or switch the speaker off. The second speaker of a stereo pair still comes on with it. Adding a speaker to the group by hand during the alarm still works.
- Group: a Cast device under *Other devices* that you mute on the device itself, from its maker's app, your phone's cast notification or by voice, now stays muted, and its row on the Group page shows it as muted while it plays along. Before, the speaker turned it back up the next time it started playing to it, and the row went on showing it unmuted. The sleep timer's fade no longer unmutes it either; moving its slider or its mute button on the Group page does, as in the device's own app. Unmuting it on the device shows on the Group page too.
- Integrations: switching Spotify Connect or AirPlay now changes only that switch on the speakers. Before, the switch also sent the other one as the page had read it when it opened, so a phone with that page still open turned AirPlay or Spotify Connect back on, or off again, in the whole household after someone had changed it from another phone.
- Speaker settings: a speaker's page left open now shows what was changed meanwhile from another phone, on the speaker or over MQTT, such as its name, the maximum volume, switching off by itself or the standby clock, within 15 seconds. Before, it kept showing what it read when it opened, and a switch of the standby clock flipped there put the clock's other choices back as that page had them.
- Web page and desktop app, with a keyboard or a screen reader: closing the Group page opened from the ··· of a speaker in the Speakers list now puts the focus back on the speaker button at the foot of the page. Before, the focus was lost to the page itself, and the next Tab started again from the top.
- Group: a Cast device under *Other devices* that you pause from your phone or from its maker's app now switches off and says *Stopped by the device*, as when you stop it there. Before, the speaker went on counting it as playing along: its row still said it played, no sound came from it, and the speaker kept its own sound late for it until you switched it off by hand.
- Home and Group pages: a group whose speakers went to standby together now still shows as one group. Before, the speakers showed as separate rooms until the group played again, although they still played together then.
- SoundTouch 300: the log the speaker saves just before it restarts a bar that stopped answering now holds its last 32 KiB also when the running log had just filled up and started over. Before, the saved log could hold only a few lines, without the silence that caused the restart.
- Podcasts: the log and the support bundle no longer show a private feed's subscriber key when the feed's address carries it in the path rather than after a question mark, as some podcast hosts do. The rest of the address stays, so the log still tells which feed it was.
- Support bundle: an update the speaker refuses because its clock is not set yet, because it cannot update, or because another update, restore or reset is running now leaves a line in the log with the reason the page showed. A restore or factory reset refused for that last reason does too.
- Group: while the speaker plays and an AirPlay or Cast device under *Other devices* stays switched on but away, the speaker no longer searches the network for it every 10 seconds for as long as the music plays. The searches now come less and less often, up to once a minute, so a device that comes back at a new address is still found within a minute.
- Stereo pair: the power key or a preset key pressed on the second speaker of a pair while the pair is in standby now switches the pair on, through the first speaker. Before, the second speaker came on alone, played its own station on its one side, and stayed apart from the pair when the first speaker came on.
- Group: a speaker that was switched off or away from the network while the speaker it followed joined another group no longer comes on by itself when it is back, playing nothing or that other group out of step for up to half a minute. It now stays in standby.
- Alarms: an alarm that plays Spotify, or a preset holding Spotify, now sounds its alarm tone when Spotify cannot start, for example when no Spotify account is signed in on the speaker or the network is down. Before, the speaker turned itself off at once and the alarm made no sound at all. A Spotify preset that cannot start now stays on the screen as not working, and the app says why, as for a radio station that does not start, and play tries it again, instead of the speaker going off without a word.
- Presets: while a song from a media server plays, the app no longer offers to store it on a preset or as the favorite, or puts it in a new scene. Stored from the app, it went in as a radio station at the song's address, which then played the song over and over as if it were live radio, and could be copied to other speakers. Holding a preset key on the speaker still stores such a song as a media-server preset.
- Phone and desktop apps: when the speaker you used last got another address from your router, the app now starts on the home page while it finds the speaker again, as at every start. Before, it showed the speaker search in between, on the desktop for about 5 seconds.
- Support bundle: the log the speaker keeps of a boot (`previous-boot.log`) now holds its last 32 KiB also when the speaker restarted shortly after the running log filled up and started over. Before, it then held only the few lines written since, and what led up to an unexpected restart was gone.
- Support bundle: when an AirPlay, Cast or Bluetooth device on the Group page stops playing along, the log now says why, such as the device saying it cannot play the stream or the connection to it breaking. Before, it said only that the device was lost or dropped.
- Support bundle: it now lists the AirPlay, Cast and Bluetooth devices of the Group page, each with its switch, state, volume and delay, without the names you gave them. Before, it left them out, so a report about a device that would not play along showed nothing of how the speaker saw it.
- Support bundle: an update the speaker refuses before it starts (a package with a bad signature, an older version that needs confirming, an update after the way back to Bose) now leaves a line in the log with the reason the page showed. Before, only the page said why, and the bundle had no trace of the attempt.
- The install guide, the FAQ and the installer page now say that going back to Bose ends with *Reboot into the new firmware* and one more button held on the speaker. Before, they said the speaker restarts into Bose's software by itself after the install, while it keeps running SoundTap until you restart it; the installer page also pointed at *Settings → Updates* instead of *Settings → Connection and maintenance → Updates → Other ways → Back to Bose*.
- First install from Bose: a speaker name longer than the 63 bytes a SoundTap name holds, such as a long name in Cyrillic, Greek or Japanese, is now kept, cut short at a whole character. Before, the name was refused whole and the speaker came up under its default name.
- First install from Bose: a preset whose name is longer than 64 characters or whose logo address is longer than 2048 bytes is now kept, with the name cut short at a whole character and the logo left out. Before, the whole preset was left out.
- First install from Bose: a speaker name with a control character in it, such as a line break or a tab, is now kept without it. Before, the name was refused whole and the speaker came up under its default name.
- Group: an AirPlay or Cast device under *Other devices* whose address another SoundTap speaker, or this one, got from the router, for example after the router restarted, no longer has the music played on that speaker. Before, the speaker that took the address started playing the music meant for the other device, in its own room. The device now shows *Not responding* until it is found at its new address, where one tap switches it on again.
- Group: an AirPlay or Cast device under *Other devices* whose address the router gave to another device, for example after the router restarted, no longer has the music played on that other device, such as a TV that turned itself on. The speaker now looks whether the device is still at its address before it plays there after a rest or a restart, which can take a few seconds more. Until it is found, the device shows *Not responding*; found at a new address, it is switched on there with one tap.
- Home page: the TuneIn row under *Music services* shows TuneIn's logo in its own teal on its dark blue tile again, as in alpha.49. Since alpha.50 it stood in plain black and white there too; only the search shows it plain.
- Two SoundTap speakers that swapped addresses, for example after the router restarted, no longer mix up for a few seconds: what you set for one speaker through another, such as its volume from the app, could reach the other one until the speakers found each other again.
- Group: a speaker that followed another one into standby, and was then started on its own with a key on it or its remote, or from the app, such as a preset, a radio station or, on a SoundTouch 300, an input picked in the app, now leaves that group. Before, it still counted as part of it, and an AirPlay, Cast or Bluetooth device switched on under *Other devices* on that speaker stayed silent while the speaker played. An alarm, the TV or another input the soundbar switches to itself, a key of the adapter's host, AirPlay, Spotify or Bluetooth started from a phone, or the speaker waking by itself keeps the group, as does either speaker of a stereo pair.

### Changed

- Settings: *Maximum volume* and *What's wrong?* no longer name Spotify, AirPlay or Bluetooth. The maximum's note says it holds for every source, alarm, button and remote, as it did before, and *What's wrong?* says that playing from a music service, or from a phone or computer, keeps stopping.
- Group: a device under *Other devices* (AirPlay, Cast, Bluetooth or Snapcast) that is switched off or out of reach no longer makes the speaker it plays along with sound late. Before, that speaker held its own sound back by about a second, as for a group, for as long as the device was gone (up to about 15 minutes for a Snapcast device). Once the device answers again, it plays along as before.

## [v0.1.0-alpha.52] - 2026-12-26

### Added

- Group: AirPlay speakers of other makers that play only AirPlay 2 now play along under *Other devices*. Before, such a speaker could be switched on but stayed silent. The speaker picks AirPlay 2 for each device that asks for it, and classic AirPlay for the rest, as before; a device that wants a code is still left out.
- Group: a Bluetooth speaker or headphones can play along with your speakers, on models whose Bluetooth can send audio. *Add a Bluetooth speaker* under *Other devices* on the Group page looks for 15 seconds for a device in pairing mode; pairing needs no press on the speaker. The device then gets the same row, switch, volume and delay as the other devices. One Bluetooth device plays at a time, and it pauses while a phone plays to the speaker over Bluetooth, with its row saying so. *Forget* unpairs it, also without a press. `GET /api/multiroom` gives these rows the kind `bluetooth` and the new state `phone`; `POST /api/multiroom/bluetooth/find` starts the search.

### Fixed

- SoundTouch 300: a sleep timer now keeps running when the bar restarts itself and plays on what it played. Before, the timer was lost in the restart and the music played on all night. A timer that ran out during the restart leaves the speaker off.
- SoundTouch 20 and 30: the display stays dim while the sleep timer fades the music out, also on a speaker that follows the one with the timer. Before, each step of the fade lit the display up with the volume, for the whole last half minute and half a minute after.
- A settings backup downloaded while a podcast episode played now restores (`POST /api/restore`). Once the speaker remembered 200 episodes, a backup taken during an episode it had not kept yet carried one too many, and the whole restore was refused with *too many podcasts followed*. The backup now leaves out the oldest episode, and backups made that way before restore without it.
- Updates: when settings or presets could not be read, the notice after an update now asks for the support bundle by the name of its button on *Help and support*, as its other lines do. Before, in Dutch and nine other languages that line called it something else, such as "supportbundel" and "bugmelding" next to the button's "Supportpakket".
- Group and Sound: the delay slider of an AirPlay, Cast or Bluetooth device on the Group page, and the tone and lip-sync sliders of a SoundTouch 300, no longer lie over the words around them. Before, such a slider had no height of its own, so its knob and bar covered part of the word *Delay* or the ends of the range under it.
- Group: the Snapcast app on a phone or TV again shows its play button for a speaker that leads a group and got a new address from the router meanwhile. Before, the app found the speaker at its new address but could not connect there until the group ended.
- Group: the Snapcast app on a phone or TV now shows its play button at the new address of a speaker that leads a group and got a new address from the router meanwhile. Before, the app found the speaker at its new address but could not connect there until the group ended.
- Help and support, and the notice after an update: when the speaker has no time from the internet yet, they now say that alarms do not ring until it has, as the Alarms page does. Before, it said that alarms wait for the time, but an alarm that comes up meanwhile is skipped, not rung later.
- Setup: when a SoundTouch 20 or 30 Series I or II could not find the network you picked, its setup page now says that this speaker finds only 2.4 GHz networks and asks you to check that the router has 2.4 GHz switched on. Before, it only asked you to check the name and that the router was nearby. `GET /api/wifi/saved` gives `only24GHz` for such a speaker.
- First setup: the setup page now sends you to `soundtap.local` once the speaker is on your Wi-Fi, and if that does not open, tells you to look for the speaker's name in your router's list of devices. Before, it named the speaker's own address, `soundtap-` followed by its serial number, and told you to look for that in the router, which lists the speaker under its name.
- Phone app: *Add speaker* through setup mode no longer closes its install screen when the phone joins the speaker's own Wi-Fi network, as that screen asks. Before, the app went back to looking for speakers then, the install screen was gone, and on the speaker's network, without internet, a new try could not download SoundTap.
- Desktop app on a Mac: *Download support bundle* now saves the file to the Downloads folder. Before, after the press on the speaker nothing was saved, and nothing said so.
- Phone app: after SoundTap is installed through setup mode, the app opens on choosing the speaker's Wi-Fi, as the install screen says. Before, it opened the speaker's usual page on its setup network, where nothing asked for the Wi-Fi, and kept that network's address as the speaker to look for at the next start.
- Desktop app: on a speaker's own setup network (a speaker without Wi-Fi, such as after a factory reset), the app now opens on choosing the speaker's Wi-Fi, as the phone app and the speaker's own page do. Before, it opened the speaker's usual page, where nothing asked for the Wi-Fi, forgot the speaker you used last, and looked for the setup network's address at the next start.
- Add speaker on the web page: after installing SoundTap on a speaker, *Go to* now opens that speaker, also when it came back at another address, as a SoundTouch 20 often does. Before, the page could open on no speaker at all, because SoundTap knows the speaker by its serial number rather than the address Bose's software gave it.
- Podcasts: a show whose feed gives several episodes the same identifier now plays the episode you pick, and each keeps its own place. Before, picking any of them played the first one, and they shared where you were and whether you had heard it. An episode the feed lists twice is shown once. The place they shared before is not kept.
- Podcasts: an episode that plays to its end now counts as heard, also when its feed says it is longer than it is, if its server gives the file's length. Before, a preset set to the newest episode could keep starting that episode again at the place where it had ended.
- Restoring a backup made before SoundTap 0.1.0-alpha.51 (`POST /api/restore`) now keeps the speaker's maximum volume. Before, it took the limit away. A backup names the maximum volume from now on, also when there is none.
- Podcasts: an episode whose feed gives its date in a North American time zone by name (*EST*, *PDT* and the like) now shows the day it came out where you are, and takes its right place among the newest episodes of your shows. Before, the speaker read that time as UTC, up to eight hours early: an episode out on New Year's Eve evening in New York or Los Angeles showed as from 31 December where it was already 1 January. An episode dated without a time zone now gets a date too, read as UTC, instead of none, and a feed with such episodes now lists its newest first.
- Podcasts: a show whose name is longer than 64 characters can now be put on a preset, an alarm or a scene, under its name cut short. Before, saving it failed.
- Group: a Cast speaker group playing along under *Other devices* no longer switches itself off with *At a new address* after the speaker that leads the group restarts, while its address shown stayed the same. Such a group takes a new port each time; the speaker now plays to it there. A group whose leading passes to another of its speakers still asks to be switched on once at its new address.
- Group: a device under *Other devices* that is left switched on while it is away, such as a TV that sleeps or Bluetooth headphones that are off, is no longer called every 10 to 30 seconds for as long as the speaker plays, with a line in the speaker's log each time. The speaker now waits longer after each call that goes unanswered, up to 2 minutes, and notes only the first in its log. For Bluetooth each call also took the radio the speaker's Wi-Fi shares. A device found back on the network is called at once.
- Group: a device under *Other devices* that is left switched on while it is away, such as a TV that sleeps, no longer has the speaker search the network for it every 10 seconds while the speaker is silent or in standby, all night long and also after the device was back. It is looked for again once the speaker plays and the device does not answer.
- Group: switching on a fifth AirPlay or Cast device under *Other devices* now says that at most 4 play along at once, instead of the switch going back off without a word. A device you forget no longer shows up again for a few seconds, and opening the Group page no longer lists devices found the last time it was open, and never switched on, that may have left since: they show up again as soon as the speaker finds them.
- Settings rows no longer cut their names off on a phone in longer languages, such as *Maximale Lautstärke* in German or *Πληροφορίες για το SoundTap* in Greek: a name that does not fit runs onto a second line.
- German, French, Hungarian, Romanian, Greek and Slovenian address you the same way on every screen: a few texts, such as those on scenes and on choosing an update file, spoke informally where the rest of the app speaks formally. Portuguese keeps to Brazilian words throughout (*arquivo*, *celular*, *alto-falante*).
- When a speaker was busy and could not read its own state, the app could show it as a room without a name or under another speaker's name, and an update or change made there went to whichever speaker answered `soundtap.local` at that moment; the update screen could then name the other speaker. The app now keeps the list it had until that speaker answers again.
- Group: a SoundTap speaker could show up under *Other devices* as an AirPlay speaker, for example one on an older SoundTap, one on two addresses, or one found just before the speaker list knew it. SoundTap speakers now only appear in the speaker list, and one that was switched on as an AirPlay speaker is forgotten and no longer played on.
- A number and the words around it agree: *1 minute* instead of *1 minutes* for a podcast's usual length and an alarm's soft start, and *1 min left* reads right in languages whose verb changes with the number, each with its own forms (Romanian *20 de minute*, Portuguese *falta 1 min*, Polish *zostały 3 min*). Hungarian no longer glues a fixed ending to an alarm's volume or time, which was wrong for some numbers, and Korean speaks formally in the update file hint, as everywhere else.
- Screen readers: *What's wrong?* says for each item whether it is a problem or a warning, as its icon and colour do; the dim behind a sheet is read out as a button; and after *OK* on a notice at the top of a speaker's page (such as the update check), focus goes on to the next control instead of back to the start of the page.
- Sleep timer: AirPlay, Cast and Bluetooth speakers and other Snapcast devices playing along now fade out with the group too, and get their volume back after the speaker turns off, also an AirPlay, Cast or Bluetooth speaker switched off or stopped by its device during the fade.
- The phone app's home screen widget now pauses a podcast and plays it again. Before, its pause button left the podcast playing.
- Maximum volume: the volume of another speaker than the one you have open, on its own row in the group or in the list of speakers, now shows the level its maximum holds it to. Before, turning up a speaker already at its maximum kept showing the higher level until the page was opened again.
- Maximum volume: when the group's leader passes the group slider on to the other speakers (`multiroom.syncVolume` in `/api/settings`), a speaker its maximum holds back now shows the level it really plays, a moment after you let go. Before, its row kept showing the level the slider asked for.
- Phone app: once a speaker's update is done, the app no longer starts itself again every few seconds while the update screen stays open. It now waits on that screen until you tap *Done*.
- Updates: when a newer SoundTap came out between opening the Updates page and tapping *Update*, the speaker installed the newest one, as it should, but the page then said *SoundTap couldn't be installed*. It now says *Updated to* with the version the speaker runs.
- Updates: when you update several speakers one after another, the notice above the player now follows a speaker still updating rather than one that has finished, and the web page no longer loads itself anew for a finished speaker while another one is still updating, which made it lose track of that update.
- Group: a device on your network could break a group while your speaker led it, by connecting to the speaker with a very long name or under many made-up names in a row. From then on the speaker could no longer read who was in its group until it restarted: the Group page stayed empty and the other speakers dropped out after a few minutes. The speaker now refuses such a connection, remembers at most 64 devices, and forgets the devices outside the group that have gone.
- Group: the name another device on your network sends, a Snapcast device under *Other devices* or another speaker in the list of speakers, is shown as AirPlay and Cast names already were: control characters and text that turns the row around are left out, and a name longer than 64 characters is cut off. Before, a device could put a whole page of text or a reversed name in its row.
- Phone app: after *Done* on a finished update, its notice no longer stays above the player until the app is closed.
- Phone app: once you close a finished update's screen, its notice no longer stays above the player until the app is closed.
- Updates: when the phone lost the speaker's answer during an update, for example because it was locked while the speaker restarted, the page said *SoundTap couldn't be installed* while the update went on. It now follows the speaker until it is back and then says *Updated to*.
- Updates: when the phone lost the speaker's answer and asked again only once the speaker had restarted, the page said *You’re up to date* instead of *Updated to*. It now says *Updated to* with the new version.
- A support bundle no longer shows the Bluetooth name of a phone, which is often its owner's name, such as "iPhone van Jan". Before, the speaker's log took it over from Bluetooth's own tool when the speaker's keys played, paused or skipped music on the phone, when the speaker called a phone back or let it go after leaving Bluetooth, and when it forgot the oldest pairing; the logs older SoundTap versions kept from earlier boots are masked too.
- Updates: when the phone lost the speaker's answer and the install then failed, the page went on waiting for up to eleven minutes before it said *Update failed*. It now says *SoundTap couldn’t be installed.* within seconds. When the phone asked again once the speaker had restarted, but before the speaker could reach the release list, the page said the install failed while the speaker ran the new release; it now says *Updated to*. The same goes for a speaker updated through another speaker that lost its link to it halfway: the page now waits for it.
- A support bundle now masks the id of a Cast device playing along under *Other devices*, as it masks MAC addresses and serial numbers. Before, the speaker's log named the device by that id each time it was switched on or did not answer.
- A support bundle no longer shows the token of a private podcast feed, which some podcasts give their paying listeners. Before, the speaker's log named the feed and its episodes with the whole address when a feed could not be read or an episode would not start, each time an episode played and when a SoundTouch 300 played on after the bar restarted itself; in the logs older SoundTap versions kept from earlier boots, the podcast lines are masked too.
- Alarms: when a speaker cannot delete an alarm, for example because it went off the network, the alarm's page now stays open and says *Couldn’t save*, and *Delete alarm* waits until the speaker has answered. Before, the page jumped back to the list and then opened the alarm again without a word.
- Settings: when a speaker does not take a change made on a setting's own page, such as switching on *Maximum volume*, moving the bass under *Sound* or a choice under *Display*, the app now says *Couldn’t save* while you are on that page. Before, the switch or slider went back without a word, and the reason waited on the speaker's list of settings, hidden behind the page.
- Group: when the speaker cannot read its list of AirPlay, Cast and Bluetooth devices under *Other devices* at start-up, it no longer saves over that list the next time you switch a device on. Before, the other devices in the list were then lost for good.
- *What's wrong?* now shows a fault when the speaker could not read its settings, presets, favorites, podcasts, scenes, recently played or paired apps when it started. Before, a settings file damaged in a power cut put the speaker back on its default name, without its alarms, and nothing said why; only the support bundle said so.

## [v0.1.0-alpha.51] - 2026-12-25

### Added

- Group: AirPlay speakers of other makers can play along with your speakers. Open *Other devices* on the Group page: the AirPlay speakers on your network show up there, and switching one on has it play what the speaker plays, in time with the other speakers. Each has its own volume and mute, and a delay you can set when it plays a little early or late. If something else starts playing on it, it switches off and says so. Speakers that want a password or pairing are not offered yet. `GET /api/multiroom` gives these rows the kind `airplay` with a `state` and `delayMs`, `PUT /api/multiroom/clients/{id}/delay` sets the delay, and `POST /api/multiroom/find` has the speaker look for them for half a minute.
- Group: speakers and displays with Cast built in can play along with your speakers too. They show up under *Other devices* on the Group page next to the AirPlay speakers, with the same switch, volume, mute and delay. A Cast device keeps a few seconds of music before it plays, so it usually plays that much later than your speakers, and its row says so: fine in another room, an echo in the same one. A device that is busy with something else is left alone. `GET /api/multiroom` gives these rows the kind `cast` and the new state `late`.
- Settings: a speaker can have a maximum volume. Switch on *Maximum volume* on the speaker's settings page and set the level; nothing turns that speaker louder any more: not the app, Spotify, AirPlay, Bluetooth, presets, alarms, notifications, the group slider, the speaker's buttons or its remote. A speaker playing louder comes down to it at once. It is off until you switch it on. `GET` and `PUT /api/settings` have `maxVolume`.
- Sleep timer: the music fades out over the last half minute instead of stopping at full volume, and in a group every speaker fades with it. After the speaker has turned off, or when the timer is cancelled, each one gets its volume back, so it plays at the usual level next time. Setting the volume or muting during the fade stops the fade; the speaker still turns off at the end.
- Settings: *Help and support* now starts with what is wrong with the speaker, in plain words, with what to do about it and a button where there is one: open the Wi-Fi page when the signal is weak or the speaker has no time from the internet, open Updates when a newer SoundTap is ready, restart the speaker when Spotify Connect, AirPlay or the group keeps stopping, the amplifier switched itself off or memory runs out, and download the support bundle when the storage fails, the speaker restarted by itself or SoundTap found a fault in itself. Looking changes nothing on the speaker; restarting and the support bundle still ask for a press on the speaker. `GET /api/checks` gives the list.
- Updates: after an update a speaker checks itself, without a sound and without changing anything, and the speaker page tells you once: *Update to X: all OK*, or what does not work and what to do about it. It looks at SoundTap itself, the amplifier and the sound, the network, Spotify Connect, AirPlay, Bluetooth, group playback, the clock, your settings and presets, and whether the speaker is still in its group. The result is also in the support bundle. `GET /api/selftest` gives the result and `POST /api/selftest/seen` marks it seen.

### Fixed

- A settings backup is no longer saved without your favorites, presets or settings when the speaker could not read them: the download now fails instead. Restoring such a file used to empty the favorites, clear every preset and reset the settings.
- A restore says which podcasts it did not follow because the speaker already follows the most it can (50), instead of leaving them out without a word.
- A factory reset with the buttons on the speaker now also forgets the API clients you paired (such as Home Assistant). Before, a client paired by the previous owner could still change the speaker without a press on its key; a factory reset from the app already forgot them.
- A backup of the largest size, with the speaker's own codec script, is no longer refused as too large on restore.
- A preset you store by holding its key no longer goes away when the speaker restarts. Holding the key while a song from your music library or a station played under a long name, a name with odd characters or no name at all stored it as it was, and the speaker refused to load it at the next start. It now gets a name it can keep: a long name is cut short, and without a name it takes the station's. A backup with such a preset in it can be restored again too: before, the whole restore was refused for it. Presets stored this way before come back at the next start.

## [v0.1.0-alpha.50] - 2026-12-25

### Added

- Group: a phone or TV with the Snapcast app, or a computer with snapclient, can play along with your speakers. While a speaker leads a group, the Snapcast app finds it by its name. The device then shows up on the Group page under *Other devices*, where you add it to the group, set its volume, mute it, or forget it once it is gone. It does not play until you add it. `GET /api/multiroom` now gives each row's `kind`, and `DELETE /api/multiroom/clients/{id}` forgets a device.

### Changed

- Podcasts: when you stop following a show, the speakers also forget how far you got in its episodes and which ones you heard, so they no longer show up under episodes to go on with. A show that a preset, an alarm or a scene still starts keeps them, so the preset still knows where you were. What earlier versions kept of shows you no longer follow goes too: on a speaker with other SoundTap speakers on the network within the hour, on a speaker alone the next time you stop following a show.
- The TuneIn logo is shown plain again, in black and white without a background of its own: in the search's bar and on the *Find new* row of the home page. It follows the text, so it turns light in the dark theme. Before, it stood in teal on a dark blue badge or tile.
- The notes of a release, on its download page and on the Updates page, now tell what changed as this changelog does, name every supported speaker and say first how to update from the app or the speaker's page. Before, they listed the developers' own notes of every change, many of them twice, and left the SoundTouch 300 out.
- Settings: the *Integrations* row shows its title alone, as *About* does. The Integrations page says what is switched on. Before, the row listed some of what was on, such as Spotify and AirPlay, but left Apple Home out.

### Fixed

- Podcasts: an open podcasts page shows a show followed or unfollowed on another speaker within seconds. Before, the change showed only once you opened the page again or something started or stopped playing.
- Podcasts: a show you stopped following no longer comes back when a speaker that was away for a long time returns. After 50 later unfollows the speakers forgot that you had stopped following it, so a speaker that still followed it shared it with the others again.
- Wireless Link: the speaker's own program uses less of the processor while it plays, about a quarter less as the leader of a group and over a third less as a follower. It asked the sound chip for room many times more often than needed.

### Security

- The speaker's own program can no longer make itself the system's administrator again. It runs as an ordinary user but could have switched back, so a fault in it would have reached the parts that only an update may write. The system now refuses that switch, for it and for everything it starts.

## [v0.1.0-alpha.49] - 2026-12-25

### Added

- Alarms: the app warns you when a speaker has no time from the internet yet, after a power cut or on a network without internet time. The Alarms page, each alarm that is on, the page of an alarm and the Alarms row in the settings then say that the speaker has no time yet and that alarms will not ring until it has. Before, such an alarm stayed silent without a word. `/api/settings` and `/api/alarms` now give `clockSet`.
### Changed

- Podcasts: holding a preset in the app while a podcast plays now puts the show on that preset at once, as it does with a radio station or a playlist, and *Undo* puts back what was there. Before, a page came first that asked what a press should start. Pressing the preset later goes on where you were in the show. If the show is already on another preset, the new one starts what that one starts.
- Podcasts: a long episode title on a podcast's page now runs onto a second line before it is cut off. Before, it was cut off after one line, often before the words that say what the episode is about.

### Fixed

- A speaker whose saved Wi-Fi settings got damaged on its own storage, for example by a failing memory chip, joins the network that worked last. Before, it opened its setup network and waited there for good, although your network was still saved beside the damaged file.
- An alarm that goes off once follows the new time zone when you pick another town for the speaker's clock: it rings the next time its time comes in the new time zone. If that time has already passed there today, it rings tomorrow. Before, the alarm kept the day worked out in the old time zone, and could be switched off without ringing or ring a day late.
- A speaker whose own storage no longer works, or can only be read, can be set up again: it saves the Wi-Fi network and the settings you give it until it restarts, and its health report warns that it cannot keep them. Before, it could save nothing, so the setup page took your network and the speaker never joined it. An update that such a speaker has no room to hold is refused before it starts.
- SoundTouch 300: an alarm that rings when the bar restarts itself goes on as an alarm. It keeps turning itself up, it beeps when its station or podcast does not come back, and switching the speaker off still gives you your own volume back. Before, what the alarm played came back as ordinary music, or not at all when the bar restarted while the alarm was still turning itself up; then the alarm stayed silent. An alarm whose time comes during the restart goes off a minute or two late instead of not at all.
- SoundTouch 300: an alarm that beeps because no preset is left to play beeps again for a minute when the bar restarts itself within the hour, unless you switched the speaker off. Before, it stayed silent after the restart.
- Desktop app: when a search found no speaker and you go to *Enter the address yourself* and back, the page shows that it is searching again. Before, it showed *Search again* while it already was.
- An error under a field, such as a wrong Wi-Fi password, is now easy to read in the light and the dark theme. Before, its red was too faint for small text.
- Spotify: after you link another account, the podcasts the earlier account follows no longer stay in the list when the new account's cannot be read.
- The list of your speakers shows a speaker's new version within seconds of its update. Before, the other speakers went on showing its old version for up to ten minutes after it restarted.
- Of two Spotify episodes with the same name, only the one that plays is marked.
- Podcasts: restarting the speaker from the app while an episode plays keeps your place in it. Before, the episode could go back to where it was up to ten minutes earlier.
- Podcasts: when the company that hosts an episode refuses it, the speaker says so at once and stops asking. Before, it went on asking for ten minutes. On a slow internet connection the speaker now takes more time to find an episode's file before it gives up.
- Podcasts: a speaker whose clock has not been set from the internet yet, after a power cut or on a network without internet time, takes over what you followed and how far you listened on the other speakers. Before, such a speaker kept its own older list until its clock was set, and what you listened to on it could lose from an older place on another speaker.
- SoundTouch 20: the three dots under *Connecting…* and *Waiting…* on the Bluetooth screen light up one after the other. Before, only the first dot lit up now and then, and the words jumped up and down as the dots came and went.
- Wireless Link: a lamp that blinks, such as the Bluetooth lamp while no phone plays, keeps blinking however long that lasts. Before, after 25 days in a row it stayed lit without blinking, for another 25 days.
- The sleep timer in the app shows the right time left on a speaker that does not have the time from the internet yet, after a power cut or on a network without internet. Before, the app showed *1 min* there for the whole timer, because the speaker's clock was behind the phone's. `/api/sleep` now also gives `secondsLeft`.
- The log you send with a report no longer fills up with one line about the clock when the speaker has no time from the internet and an alarm that goes off once is still on after its day.
- A speaker you rename keeps its new name in the list of your speakers on the other speakers. Before, the list could switch between the old and the new name for a while, and show the speaker as gone for a moment when the old name expired.

## [v0.1.0-alpha.48] - 2026-12-25

### Added

- Spotify podcasts, in the Spotify part of the app. A search now also finds podcasts and episodes, the podcasts you follow on Spotify show up under the artists you follow, and a podcast opens with its episodes, newest first. Tap an episode to play it on the speaker; it plays on its own, as Spotify does. These are not in the Podcasts menu item, which keeps your own podcasts, and they cannot go on a preset, in an alarm or in a scene.

### Changed

- A podcast's page now looks and works like an artist's page under Spotify: the cover, the name and one *Play* button, with the episodes as a list under it. *Play* goes on where you were in the show, or starts the newest episode you have not heard; a tap on an episode plays that one. *Follow* is next to it.
- The *Put on a preset* button on a podcast's page is gone. A podcast goes on a preset as everything else does: play it, then hold a preset on the speaker or in the app. The preset keeps the show, not the one episode.

### Fixed

- Podcasts hosted by Acast now play. Before, the speaker showed *no stream address* for every episode of such a show: Acast refused the speaker's question where the episode's file is, because the question did not say it came from SoundTap.
- Resuming a podcast episode far in, or skipping 30 seconds ahead or 15 back at that point, now starts within a few seconds. The same goes for moving far into a long MP3 from a media server. Before, the speaker read the whole file up to that place first: the further in, the longer the silence, and past about half an hour into an episode it never played on.
- The app works again with a SoundTouch 300 that still runs SoundTap 0.1.0-alpha.46 or older. Before, when the app reached your speakers through that speaker, it showed nothing of it, none of its controls worked and you could not update it from the app.
- App: the install keeps looking for a speaker in setup mode for as long as its page is open. Before, it stopped looking after half an hour, also when the phone had slept in between, while the page went on asking for setup mode.
- App: after an install through setup mode on a model SoundTap has not run on yet, the question whether it works opens by itself once the speaker is on your Wi-Fi. Before, it opened by itself only on a speaker that kept its address; on the others you had to tap the notice.
- Desktop app: started before the computer was on the network, it now finds the speaker you used last by itself once the network is there. Before, it stayed on *Search again* until you clicked it.
- Android: a tap on a widget that you chose no speaker for goes to the speaker whose presets it shows. Before, when the speaker you last used in the app was off while the widget was drawn, it showed another speaker's presets, and a tap after the first one was back started that preset number on the first one.
- The installer page's route without internet now offers a preview model the preview package, `SoundTap-X.Y.Z-preview.stu`. Before, it offered the ordinary package and said it works on every model, while that package refuses to install on a preview model.
- SoundTouch 300: a podcast that played when the bar restarted itself goes on as a podcast, from where it was. Before, the episode started again from its beginning as a plain file: its place was no longer kept, and the next and previous keys no longer went 30 seconds ahead and 15 back.
- A preset's number is now written as your language writes it, on an alarm's, a scene's and a podcast's preset list. In Hungarian and Turkish it stood behind the word, as *Programhely 3* where *3. programhely* is meant.
- SoundTap API: `POST /api/devices/{device}/api/update`, sent through another speaker, now waits for the download and the install as `.../update` does. Before, it answered "device unreachable" after 14 seconds while the speaker went on updating.
- An older app that knows only one alarm now changes the alarm it shows, and that stays the same alarm when you change another one in the new app. Switching it off no longer silences another alarm that is ringing.
- A scene stamped far in the future, by a speaker with a wrong clock or by another device on your network, no longer stops your speakers from keeping the scenes you make after it.
- A scene you made or changed reaches your other speakers again when one of them hangs. Before, one speaker that took the request and never answered stopped all scene updates until the speaker that sent them restarted.
- Podcast names and episode titles keep their curly quotes, dashes and euro signs. Before, shows that publish their feed in a Windows encoding lost them.
- The *Podcasts* menu item and page, and the word *Podcast* under an episode, a recent item, a preset, an alarm or a scene, are now in your language. Before, they were in English in every language.

### Security

- A speaker that plays for other speakers no longer follows a link in the folder its multiroom server writes its state to. A fault in that server could otherwise have made the speaker copy one of its own settings files there, or write a file somewhere else.
- At start the speaker no longer follows a link in the folder where its Spotify player keeps its login. A fault in that player could otherwise have made the speaker close one of its own folders at every start, so that it lost its settings or could no longer update.
- A podcast feed built from tags nested very deep, or from one huge tag, no longer makes a speaker run out of memory. Any web page open on your network could have the speaker read such a feed.
- A podcast feed that names its encoding many times no longer makes a speaker run out of memory. A feed of a kilobyte was enough.

## [v0.1.0-alpha.47] - 2026-12-24

### Added

- Scenes: start your music on the speakers you choose, each at its own volume, with one tap on Home. Tap *New*, give it a name, pick a radio station, something from Spotify or a podcast, and tick the speakers. You can also put a scene on a preset; the speaker's own preset key then starts it, with no phone around. All your speakers keep your scenes. If a speaker does not respond, the rest plays and you see which one is missing. Hold a scene to change or delete it. A speaker that listened along with one of the scene's speakers, and is not in the scene itself, plays on when it was a radio station. It goes silent when it was Spotify, AirPlay, Bluetooth, AUX, the TV, a podcast or a media server, or when it cannot start the station again.
- Podcasts, as an item of their own in the menu. Search a show, follow it, and play an episode; the speaker remembers where you were, and so do your other speakers. The buttons beside play go 15 seconds back and 30 ahead. Put a show on a preset, or hold a preset while an episode plays, and choose what the key plays: the newest episode you have not heard, the one you were in, or always the newest. That works from the speaker's own buttons too, without a phone. An alarm can play the newest episode of a show you follow. Spotify's own podcasts are not in here.
- A speaker can have several alarms, also on one day: under Settings, your speaker, *Alarms*. Each has its own days (or goes off once), its own volume, and plays a preset or something else from TuneIn or Spotify. Under *Advanced* an alarm can start softly and get a name. Your speaker's own volume comes back when you turn the alarm off. The alarm you had stays, for every day. If the music does not start, the speaker beeps, as before.
- Copy a speaker's presets to your other speakers: under the presets, tap Copy to other speakers and tick the speakers. You see beforehand which presets change on each one, and when an alarm there will play something else. A preset that is empty here stays as it is on the other speaker, and Undo puts back what a speaker had. Favorites, alarms and presets that play from a media server are not copied. Spotify presets play on the other speaker once it is linked to Spotify too.
- The speaker's API has a new reference page at **http://soundtap.local/docs**, also under Settings › Integrations › SoundTap API. Pick a speaker by name at the top, read what each request does, and try it from the page. It comes from the speaker itself and needs no internet.
- SoundTap now installs on the SoundTouch 20 Series III and on every SoundTouch 30, with the same package and the same installers as the other models. Nobody has run it on one of these speakers yet: the installers say so and ask once more before they start. After the installation the speaker's page and the app ask whether sound and network work. Say yes and SoundTap stays. Say no, or give no answer within 24 hours, and the speaker goes back to Bose's software by itself; it also does so when it gets no network in the first hour after switching on. Before, these models were previews with a package of their own.
- A SoundTouch 20 Series III or SoundTouch 30 that already runs SoundTap asks the same after this update. Without an answer within 24 hours it goes back to the version it ran before.
- The website has a demo: the SoundTap app with a demo speaker, on the front page and full screen at https://stein155.github.io/soundtap/demo/. Nothing to download, and it makes no sound.
- On the website and in the README you can now pick your speaker. You see whether it is tested, not tested yet or a preview, and the installer opens with that speaker already chosen.
- The website now links the app for each system: Android, Windows, macOS and Linux.

### Changed

- A speaker that does not answer now shows its name and drawing on its settings page, with two things to try and a *Try again* button that asks it at once.
- Half of a stereo pair whose partner is gone now says so at that speaker in the speakers sheet. A tap opens its *Stereo pair* page, where you can unpair it, also when it is your only speaker left.
- The report of a crash now opens over the settings page, with *Open on GitHub* and *Dismiss* always in sight.
- Forgetting a paired Bluetooth device asks in the same dialog as other actions that erase something.
- *Media servers* shows grey rows while it searches, and says it in the middle of the page when it finds none.
- When a speaker finds no Wi-Fi networks, it now suggests what to do and offers *Search again* and *Other network* together.
- *Add speaker* on the web page no longer explains Bose's setup mode when it finds no speaker, since only the SoundTap app can use it.
- `soundtap.local` no longer prefers the speaker that happens to answer. The page opens on the speaker you used last in that browser, also after another speaker has taken over the address. Before, it forgot your choice when that was the speaker behind the address, or when your speaker had been off for a moment. While your speaker is off you see another one, and you are back on yours once it returns. On a first visit the page opens on a speaker that plays.
- Speakers are listed by name everywhere. Before, the one behind `soundtap.local` came first.
- Settings › Integrations says On or Off for MQTT, as it does for the others. The broker's address is on the MQTT page.
- A phone widget nobody chose a speaker for now shows the speaker you used last in the app.
- For scripts: every request about one speaker now carries its id, as in `/api/devices/{id}/now` and `/api/devices/{id}/volume`; `GET /api/devices` lists the ids. The longer form `/api/devices/{id}/api/now` still works, and so do requests without an id until 1.0.0. `POST /api/core-update` is now called `POST /api/update`; the old name works until 1.0.0 too.
- The SoundTap app now reaches every speaker by its id. If the app says a SoundTouch 300 or Wireless Link does not respond, update that speaker at its own address in a browser.

### Fixed

- *Add speaker* in the SoundTap app now says to hold the buttons for ten seconds to open setup mode, and that the light then stays on in orange. Before, it said five seconds, which is too short on a speaker that runs SoundTap.
- Desktop app: links, such as the one to the Home Assistant integration, now open in your browser. Before, a click on one did nothing.
- SoundTouch 20 and 30 Series III (not tested yet): if SoundTap does not start after the installation, the speaker now goes back to Bose's software by itself. Before, it kept restarting until you used a USB stick. The SoundTouch 30 Series I/II now goes back with its own sound settings instead of the SoundTouch 20's.
- SoundTouch 30 Series I/II (not tested yet) and SoundTouch Portable (preview): a phone can now open the setup page on the speaker's own network. Before, SoundTap set that network up as on a SoundTouch 10, which a phone next to a speaker with this Wi-Fi chip hardly gets through.
- SoundTouch 20 and 30 Series III (not tested yet): restoring a backup now brings the speaker's sound settings back too. Before, SoundTap looked for them under another name and left them out.
- A speaker nobody has named, and its setup network, are now called what the app and the manual say: "SoundTap ST10 A1B2C3", with spaces and the model on the label. Before, the name had dashes, and a SoundTouch 30 or a Series III named another model.
- The SoundTap app now draws a SoundTouch 30 as a speaker with a display and tells you to look at that display during the installation. Before, it took it for a SoundTouch 10.
- SoundTouch 30 (not tested yet) and SoundTouch Portable (preview): the install script now waits as long for these as for a SoundTouch 20. Before, it could say after ten minutes that SoundTap was not confirmed while the speaker was still busy.
- SoundTouch 30 (not tested yet): the amplifier now gets four seconds to start before the sound comes on and stays on for four seconds after it stops, as with Bose's software. Before, it got the three seconds of the SoundTouch 20.
- SoundTouch 20 and 30 Series III (not tested yet): SoundTap now switches the amplifier on to play and off afterwards, as Bose's software does. Before, the amplifier stayed on, muted, also in standby.
- SoundTouch SA-5 (preview): the sound chip now gets its settings. Before, SoundTap took them for incomplete and refused them, which left the SA-5 silent.
- SoundTouch SA-5 (preview): a warm amplifier now turns the sound down a little, as with Bose's software. Before, it went almost silent until the amplifier had cooled.
- SoundTouch SA-5 (preview): AUX now plays its first input. Before, no input was chosen, so AUX stayed silent.
- SoundTouch SA-5 (preview): sound now starts within about a second after standby. Before, it took three.
- SoundTouch SA-5 and SoundTouch adapter (preview): hold the button for ten seconds to start or stop the setup network. Before, a speaker whose Wi-Fi had changed could only be reached with a cable or a USB stick.
- SoundTouch Portable (preview): a report from the battery, such as too hot or too cold, no longer switches the speaker off. A serious battery fault now stops charging and nothing else, as with Bose's software.
- SoundTouch Portable (preview): a battery that switched itself off is now woken when you plug in the charger. Before, the speaker waited for the battery to answer and never charged it.
- SoundTouch Portable (preview): one wrong reading of an empty battery no longer switches the speaker off.
- SoundTouch adapter (preview): SoundTap now finds the product it is connected to, and its volume, mute and remote work both ways. Before, it gave up on every answer a moment too soon and, once it knew the date, looked for the product in one room only.

## [v0.1.0-alpha.46] - 2026-12-24

### Fixed

- Recently played now also lists a station you switched away from on the speaker itself: with a preset button, the power button, the AUX or Bluetooth button or the remote, and when the app picks AUX or Bluetooth on a speaker other than the SoundTouch 300. Before, only a change made in the app or web page put it there.
- SoundTouch 300: after its sound bar restarts, the speaker plays the station it played before again, also when you changed or moved that station's preset while it played. Before, it played whatever that preset button held by then.
- Disconnecting Spotify in the app while it plays now stops it on the speaker. Before, the speaker kept showing Spotify playing, its time still counting, until it switched itself off. A source that ends after another took over no longer puts what now plays on Recently played.
- The Bluetooth, AirPlay or Spotify player could crash as its stream ended, when the stop came while it was still handing audio on. It now finishes handing it on and stops cleanly.
- While a speaker that still runs Bose's software installs SoundTap, only Bose's software on that speaker can hand the installer its package. Before, another device on the network that called the installer first could send its own.
- When the SoundTap app puts SoundTap on a speaker that still runs Bose's software, it now takes the newest stable release once there is one (until then the newest alpha), as the install script does, and never a release that was withdrawn. Before, it took the release published last, even a withdrawn one.
- When the SoundTap app lets a speaker that still runs Bose's software download SoundTap by itself, the speaker now gets that same newest release. Before, it got a much older one, 0.1.0-alpha.15.
- `soundtap-recovery install --boot-chain-only` now checks the `.stu`'s CRCs and its `.sig`, as a whole install does, before it touches the speaker. Before, a damaged file, or one whose `.sig` does not verify, could put a broken boot loader on the speaker.
- The install script for Linux and macOS installs on a speaker with a | in its name. Before, it said such a speaker could not get SoundTap and skipped it.
- A device on your network can no longer make the speaker run out of memory, or keep it busy for minutes, with a made-up AirPlay track description.
- SoundTouch 300: the soundbar should no longer restart itself now and then while it plays, for example while it leads a multiroom group. SoundTap could lose track of the soundbar's messages and stop answering them, after which the soundbar gave up on SoundTap and SoundTap restarted the bar. When SoundTap does restart the bar, the speaker's log now keeps what happened before it.
- SoundTouch 20 and SoundTouch 20/30 Series III: a very long track title sent by a music app on your network no longer freezes the display and slows the whole speaker down.
- A speaker whose saved network has a name with a curly apostrophe (as an iPhone's hotspot has), an accented letter, a quote or a backslash now finds that network on the air. Before, when its main network failed it never tried such a saved network and opened its setup network instead, and a network that was there but did not answer was reported as not found. The settings page also showed such a name with codes like \xe2\x80\x99 in it and offered Forget for the network the speaker was on, which cut the speaker off its Wi-Fi.
- A Wi-Fi network you save while the speaker is still connecting to another one is now kept. Before, the speaker could put the network it had just joined in its place, or remember the new network as one that works before it had ever connected to it.
- A speaker in a group now finds its leader again when the router has given the leader a new address and another SoundTap speaker the old one. Before, it kept listening to the speaker at the old address, which could then refuse to join a group because it thought it led one.
- A speaker that was off while the speaker it followed joined another group now leaves that group when it comes back on and goes to standby. Before, it switched on and stayed silent, still following a speaker that followed another.
- A speaker that follows another can be moved to another group right after it added a speaker to its group. Before, for up to a minute it refused with "this speaker leads a group; ungroup it first".
- `soundtap-recovery`: on a busy computer, a USB recovery run no longer stops when the speaker's next stage appears and the system takes a few seconds to let the tool open it. The loader now waits up to 10 seconds for that instead of 2, and its log says how long it waited.
- A support bundle no longer shows the network name of a phone running the SoundTap app, which is often its owner's name, such as "iPhone-van-Jan". Before, the speaker's discovery log listed it.
- In the SoundTap app for iPhone and iPad (not in the App Store), the question whether the app may use your local network now gives its reason in the language the iPhone or iPad is set to, when that is one of the app's languages. Before, the reason was always in English.
- The SoundTap app on Android now remembers a speaker it has just found, the first time or after you move to another speaker. Before, it could have forgotten that speaker by its next start and searched the network again.

## [v0.1.0-alpha.45] - 2026-12-23

### Added

- The Android app has two widgets for the home screen. The large one shows your six presets and what plays; a tap on a preset plays it without opening the app. The small one shows only what plays. Both have one button to stop or pause, follow the phone's light or dark mode, and work for the speaker you choose when you place them. To change the speaker later, hold the widget and open its settings.
- The SoundTap app on an iPhone or iPad has the same two widgets, from iOS 17. Hold one and choose Edit Widget to pick its speaker. iOS does not let a widget ask the speaker by itself, so half an hour after the last look it shows the speaker instead of what plays; the button beside the name looks again.
- In the SoundTap app on an iPhone, a swipe from the left edge of the screen goes back a step, also in a sheet or a speaker's settings. On the home screen it opens the menu.
- You can now search all of Spotify from the speaker's page and the app: songs, artists, albums and playlists. Tap "Search Spotify" at the top of the Spotify page. A song plays with one tap, and a long press puts a song, album or playlist on a preset. Before, the search opened the Spotify app. Spotify can stop answering these searches; the page then says so and offers the search in the Spotify app, and the rest of Spotify keeps working.

### Changed

- Choosing a Wi-Fi network from a phone on the speaker's setup network no longer asks you to hold a button on the speaker, as on Bose's software. That holds in setup mode after a reset, before the first setup and after you put the speaker in setup mode with its buttons, also when you try again after a mistyped password. When the speaker opened its setup network by itself because Wi-Fi it was on is gone, or is also on your network by cable, it still asks for the hold, as does everything else from the setup network. The page asks you to hold the button for your Wi-Fi choice only while the speaker waits for that choice, not for someone else's request, and `GET /api/version` now names the request that waits (`confirmAction`).
- Playing a station from TuneIn or a song from Spotify now leaves the page where it is, so you can try another one. Before, the app jumped back to the home screen. The bar at the bottom shows what starts, and a tap on it opens the player.
- The lists of TuneIn and Spotify now mark the station or song that plays, as the presets do.
- A song, playlist or album started from Spotify now shows in the bar the moment you tap it, as a station does. Before, nothing changed until the speaker answered.
- In a wide window, such as the Mac app or a browser on a computer, the player now stops short of the top, with round corners and the page in sight above it. A click there closes it. Before, it ran to the top edge and looked like a page of its own.
- "Add speaker" now opens with a short explanation and searches your Wi-Fi only once you tap Scan. Before, it started to search the moment you opened it. The list also shows every speaker that already has SoundTap, the presets button is gone from this page, and the back arrow leads from a speaker back to the list.
- Before SoundTap goes onto a speaker, the page now says more plainly that it completely replaces Bose's software and that you can go back later. Once done, it tells you where to control the speaker: in the SoundTap app or at soundtap.local.
- Every step deeper into the settings, a list of stations or playlists, a media server's folders or "Add speaker" now slides in from the right, and going back slides in from the left. Before, only a setting's own page did.

### Fixed

- A SoundTouch 20 whose Wi-Fi radio stops hearing anything now restarts its network card by itself. Before, it could stay off the network, and its setup network could not be found either, until you pulled the plug.
- A SoundTouch 20 now shows "Join Wi-Fi" on its display, and the steady amber Wi-Fi lamp, only once its setup network can actually be found. Before, it could show them while its radio was dead and no phone found the network; it now shows "No connection" until it can.
- An alarm or a name you changed but did not save no longer shows as if the speaker had it. The speaker's settings now show the saved one until you tap Save. Before, the alarm's row could say "07:00" for an alarm that would never go off.
- In the SoundTap app on a phone, the keyboard no longer covers what you type or the button under it, such as the Wi-Fi password and Connect. The page now ends above the keyboard, and the player makes way for it.
- In the SoundTap app on a phone, "Search TuneIn" now opens with the cursor in the field and the keyboard up. Before, you had to tap the field as well.
- In the SoundTap app on a phone, the list of Wi-Fi networks now starts at the top of its page. Before, it stood halfway down the screen.
- The Spotify card no longer goes on asking you to link Spotify after the speaker was away for a moment. The app now asks the speaker again until it answers.
- On the "Add speaker" page, the button at the bottom now keeps its margin at the sides. Before, it ran to the edges of the screen.
- The button at the bottom of a long page, such as Install or Save, now keeps clear of the player below it in the browser. Before, the player covered its lower edge. On the "Add speaker" page, the box you tick before installing now stays in sight with the button.
- In the SoundTap app on Android, the covers in a list of songs or stations now show the first time you open it. Before, their place could stay empty until you came back to the list.
- The SoundTap icon on Android now sits in the middle of its circle. Before, it hung low and to the left.
- Two fingers on a trackpad now close a sheet with a swipe down and the menu with a swipe to the left, in the browser and in the desktop app. Before, only a finger or a drag with the mouse did.
- In the SoundTap app on an iPhone, Presets, the sleep timer and Group now open from the player, and a speaker's settings open from the speakers list. Before, nothing happened: iOS shows one layer at a time and dropped the second.
- Tapping a speaker in Settings no longer shows an empty page for a moment. The list stays until the speaker's settings are in, or for a quarter of a second at most.
- A speaker asked to follow another by its .local name, such as keuken.local, now joins it, and a speaker invited by its .local name now gets the invite. Before, the follow failed because the other speaker did not confirm, and the invite never arrived, as a speaker could not look up .local names. Grouping in the app was not affected: it uses addresses.
- In the SoundTap app on an iPhone, the headings between groups of settings now sit in the middle of their bar.
- In the SoundTap app on a phone, the time and battery at the top now show in white over the player, and the player's background has the same colours as in the browser.
- In the SoundTap app on a phone, the Spotify logo in the menu is now grey until its page is open, as in the browser.
- In the SoundTap app on a phone, a message such as "Hold a button on the speaker" now shows above an open sheet instead of behind it.
- The very first time you open the SoundTap app on a phone, allowing it onto your network now leads straight to your speaker. Before, the speaker search flashed by in between; it now shows only when no speaker answers within two seconds.
- Closing the installation in the SoundTap app on a phone while it still downloads now really stops it. Before, SoundTap could still go onto the speaker once the download was done.
- When GitHub answers the SoundTap app with an error instead of the software, the installation now says so. Before, it sent that error page to the speaker as if it were SoundTap.
- In the SoundTap app on a phone, a lost connection now reads as one and is tried again, as in the browser. Before, it could show a technical message.
- Allowing the SoundTap app on an iPhone onto your network after refusing it, or after leaving the question open for a while, now starts the search again when you come back to the app.
- Installing through setup mode with the SoundTap app now downloads SoundTap first and only then asks you to join the speaker's own Wi-Fi network. Before, the download started on that network, which has no internet. Trying again there no longer downloads it a second time.
- "My speaker is not listed" on the "Add speaker" page of the SoundTap app now keeps its page when the search ends. Before, tapping it during the search threw you back a moment later.
- The phone's screen now stays on while the SoundTap app installs SoundTap on a speaker. Before, it could lock and break off the upload.
- A moment without Wi-Fi during an installation no longer makes the app say that the speaker restarts. It now waits for a few missed answers in a row.
- In the SoundTap app on an iPhone, station logos that are only on a plain http address now show. Before, iOS blocked them and you saw the station's letters.
- The link to report a crash now opens only when it goes to GitHub.
- You can now type the dots of a speaker's address on an iPhone in every language. Before, the keyboard had a comma instead in languages that write numbers with one, such as Dutch.

## [v0.1.0-alpha.44] - 2026-12-23

### Fixed

- Recently played no longer says "0 seconds ago" or "44 days ago". It now says "now" under a minute and "yesterday" for the date before today, and counts in weeks, months and years once a station is a week old or older.
- After a station that could not be played, the message "This couldn’t be played" no longer stays up while the next station you choose starts. It now goes as soon as the next one starts or the first one plays after all.
- When a speaker refuses to store the station that plays on a preset, the app now says the speaker refused it. Before, it said the speaker was not responding.
- When the speakers could not report over their live connection and one of them answered slowly, the other speakers in the app stopped updating: what they played and their volume stayed as they were until that speaker sped up again. They now keep updating, as often as the slowest speaker answers.
- Clearing presets and settings, starting Bluetooth pairing, forgetting a Bluetooth device and removing a paired app now say why they failed when the speaker gives a reason, for example that nobody held a button on the speaker in time. Before, they only said that it failed.
- Switching AirPlay or Spotify Connect on or off now says "Couldn’t save" when no speaker took the change. Before, the switch went back without a word.
- `soundtap-recovery`: a USB recovery session no longer sometimes stops after the first step and leaves the speaker off USB until its power is pulled. The speaker's recovery U-Boot no longer listens on its unused serial line, where one stray byte stopped it at a prompt. It also restarts by itself when the tool has not answered it within a minute, a backup's upload fails or a restore could not fetch what it writes, and the tool then starts the speaker over, for up to three boots in one run, but never once a restore has started writing. An ST20 starts from its own memory instead unless its pad is held, so there the run still stops as before.
- A speaker whose live updates do not reach the app now keeps updating in the app while the other speakers report changes. Before, each change another speaker reported threw away what this speaker had just answered, so what it played and its volume could stay as they were.
- The Spotify card on the home page no longer says "Pick … once in the Spotify app" for a moment before the speaker has said whether Spotify is linked, and no longer shows that line without a speaker name while the app starts. The line now stays blank until the answer is in.
- The clock preview on the display settings page now keeps time. Before, it showed the time the page was opened.
- While the support bundle downloads, its button now tells a screen reader that it is busy. Before, nothing said that the download was still going while the speaker waited for a button press.
- A radio stream URL of your own that the station's server refuses, or answers with "not found" or a similar refusal, now stays stopped once the app shows it could not be played. Before, the speaker kept trying it again in the background for ten minutes or longer, so it could start playing long after you gave up on it.
- Changing the volume while a station that could not be played waits to try again no longer cancels that try or starts the tries over, and a station that failed again on a later try keeps showing why instead of changing to "station sent no audio" about half a minute later.

## [v0.1.0-alpha.43] - 2026-12-23

### Fixed

- The SoundTap app on a phone, tablet or computer no longer flashes the speaker search when it starts. Once a speaker has been set up, the app opens straight on its home screen while it connects, and shows the search only when that speaker does not answer.
- When the SoundTap app on a phone installed SoundTap and the speaker did not come back within 20 minutes, the install screen went on waiting for it. It now says that SoundTap did not answer and offers to try again.
- A speaker that follows another in a group no longer drops a tenth of a second of sound every 13 to 25 minutes. Its sound card's clock runs a little faster or slower than the clock the group's audio arrives on, so its buffer slowly ran empty. The speaker now adds or leaves out a single sample now and then to keep the buffer where it started; the change in speed is far too small to hear.
- Under the player, the speaker's line no longer says "Playing Paused · …" for a paused track or "Playing Silent" for a speaker that plays nothing. It now says "Paused · …" or "Silent".
- A phone on Bluetooth that is paused now shows as paused, as a paused Spotify track does. Before, its speaker still read as playing in the speaker list and the bars.

## [v0.1.0-alpha.42] - 2026-12-22

### Fixed

- On the SoundTouch Wireless Link, the Bluetooth light showed white where it should show blue, and blue where it should show white. The two colours are now the right way round.
- A speaker that follows another in a group no longer clicks when the leader corrects its timing. The follower now fades its sound out and back in over a few milliseconds around each correction, instead of jumping. The leader also logs each correction.
- A speaker that follows another in a group no longer needs those corrections every few minutes as its clock drifts. The leader now follows the drift a millisecond at a time, which the follower takes without any dip, and the two stay closer in step.

## [v0.1.0-alpha.41] - 2026-12-22

### Fixed

- When a second paired phone connects over Bluetooth, the newest phone now always takes over and the earlier one is disconnected, also right after the speaker starts and when a phone reconnects quickly. Before, a late signal could disconnect the new phone and keep the old one.
- Inviting a speaker into a group right after it stopped leading that same speaker no longer fails with "answered 409 Conflict" for up to 45 seconds. The speaker that was invited now ignores the leftover listen request from the speaker that invites it, and still refuses while another speaker follows it.

## [v0.1.0-alpha.40] - 2026-12-21

### Added

- The SoundTouch 20 and 30, the SoundTouch Portable, and the SoundTouch 20 and 30 Series III now watch their amplifier outputs for DC, as the Bose firmware did. For now the speaker only logs the readings and shows a health warning when they exceed the limit, or when it cannot read them. Switching the amplifier off will follow once the limit is calibrated on real speakers.

### Changed

- The support bundle (`/api/debug` and its download) now masks the speaker's own factory serial and MACs and every peer's id, also a peer that has since left the speaker list, and also when the id is not shaped like a Bose serial or is a MAC made only of digits. Each serial or address keeps one numbered placeholder throughout the bundle.
- Multiroom audio from the leading speaker now goes out with the network priority Bose's own software gives it (DSCP AF41), so Wi-Fi sends it ahead of a download or video call on the same network.

### Fixed

- The SoundTouch 10, and the SoundTouch 20 and 30 Series III, now mute when their amplifier reports a fault, as the SoundTouch 20 already did. On every model that watches its amplifier, a fault that does not clear within about 20 seconds now switches the amplifier off until the speaker restarts, and the health warnings say so. The SoundTouch Portable, whose amplifier cannot be switched off, stays muted instead.
- A custom radio URL that fails in the decoder now reports the available connection, TLS, HTTP or no-audio reason.
- The speaker now enters standby about five seconds after a Bluetooth phone disconnects, unless another phone connects or another source is selected.
- A phone that takes over Bluetooth right after you paused the previous one on the speaker now plays at once instead of staying paused.
- After the speaker gets a new network address, for example on another Wi-Fi network or a new lease from the router, it keeps announcing itself to DLNA/UPnP controllers instead of going quiet until a restart, so controllers that only listen for those announcements no longer drop it half an hour later.
- After you rename the speaker, DLNA/UPnP controllers such as BubbleUPnP and VLC now show the new name without a restart of the speaker.
- When the speaker gets a new network address, it now tells DLNA/UPnP controllers at once, so they reach it at the new address straight away instead of up to 30 seconds later.

## [v0.1.0-alpha.39] - 2026-12-20

### Added

- The Windows desktop app is now in the Microsoft Store as "SoundTap for SoundTouch", the easiest way to get it on Windows; the direct download stays on every release.

### Changed

- When a second paired phone connects over Bluetooth while another is connected, the new phone now takes over and the speaker disconnects the first one, without going to standby. Before, both stayed connected and the second phone waited silently until the first stopped playing. Pairing a new phone still needs the pairing window.

### Fixed

- Pausing Bluetooth in the app no longer lets a few seconds of music play again after the pause.

- The desktop app and the phone app now agree on which announced address to use for a speaker: an address outside private, link-local or setup ranges no longer hides a usable one.
- After you add or remove a favorite and the speaker does not answer straight away, the favorites list now reads again by itself after fifteen seconds instead of showing the old list until your next action.

## [v0.1.0-alpha.38] - 2026-12-19

### Changed

- Rescue bundles must keep their session images inside the bundle directory.
- The desktop app connects to speakers on private or link-local networks and at soundtap.local or a speaker's own .local name; router names such as kitchen.lan are not reached.

### Fixed

- Google Play no longer excludes landscape-only TVs or devices without Wi-Fi from the Android app because of hardware requirements.
- On the SoundTouch 300, the station that was playing when SoundTap restarted the whole soundbar (because the soundbar refused SoundTap's input) now plays again by itself at the same volume once the bar is back. It does so only within three minutes and only if nothing else plays and the volume is unchanged; before, the bar came back in standby and the station had to be started again.

## [v0.1.0-alpha.37] - 2026-12-19

### Added

- Every release also has the Windows desktop app as an MSIX package, the form the Microsoft Store takes, for "SoundTap for SoundTouch" in the Store.

### Fixed

- Add speaker no longer sits at “Checking SoundTap…” for many minutes. To check the SoundTap package, the speaker you added from downloaded and hashed all 70 MB of it; on a speaker that was playing this took nearly ten minutes, close to the limit at which it gave up. It now holds the signed release against the digest GitHub keeps of the package, which takes seconds, before Bose's software gets the request. A release without that digest is still checked the old way.
- A support bundle no longer shows the last six characters of the speaker's MAC address through its default name (SoundTap-<model>-xxxxxx); that part is now masked like the rest of the address.

## [v0.1.0-alpha.36] - 2026-12-18

### Added

- SoundTap now comes as a desktop app for macOS, Windows and Linux, attached to every release. It opens the speaker it used last, else the first SoundTap speaker it finds on the network, else an address you type in, as the phone app does, and searches again when that speaker goes away. The apps are not signed yet; the README says how to open them the first time.
- In a wide window the menu stays beside the page: from 1100 px as a sidebar, from 720 px as a rail of icons that shows each name on hover or a long press. A phone keeps the drawer. The desktop app draws its own title bar, which moves the window and carries its buttons.
- With a mouse, a row of cards that runs past its ends gets a round arrow at either end to scroll it.
- While a phone plays over Bluetooth, the web app and the phone app pause, resume and skip to the next or previous track on the phone, from the player and the bar at the bottom. The buttons show when the phone offers them; a phone that does not still only shows what plays.

### Changed

- The install guide no longer calls the USB stick a last resort for installing from Bose's software: Bose's bootloader only takes Bose's own update from a stick, so the stick route works once SoundTap runs, and a stick made from Bose's stock files only restores Bose.
- When the phone playing over Bluetooth disconnects from the speaker, or its Bluetooth is turned off, the speaker goes to standby after a few seconds, as from the power key. A phone that reconnects within those seconds keeps playing, and a phone that walks out of range is still called back as before. Nothing changes when another source plays, the speaker follows a group or an update runs.

### Fixed

- Add speaker in the web app no longer stays at “Preparing… 0%”. Before Bose's software gets the request, the speaker checks the whole SoundTap package, which takes about a minute; that ran inside the page's request, so a phone that went to sleep or dropped the request stopped the install without a word. The speaker now does this by itself, the page shows it checking SoundTap and then waiting for Bose's software, and says why when it cannot start. Every step of Add speaker also stays with the speaker that answered first, even when soundtap.local moves to another speaker meanwhile.
- Add speaker can start again after a start that Bose's software never ran, and when Bose's software is already installing it follows that download instead of saying the speaker did not take the request.
- The Android app works with a Google TV remote: a rail of icons beside the page, a focus that looks as on Google TV, sheets and the sleep timer that take the remote's focus, and left from a list reaching the menu. On a TV the first start speaks of the TV instead of a phone.
- **A phone's volume slider follows the speaker over Bluetooth.** A phone that connected its remote control link before the audio had its request to follow the speaker's volume refused, so changes in the web app, on the keys or the remote made the speaker quieter or louder while the phone's slider stayed put. The Bluetooth stack in the image now accepts that request, with the upstream fix backported.
- A SoundTouch 300 that stayed silent after SoundTap was installed plays again. After Bose's updater installed SoundTap, the soundbar could refuse to switch to SoundTap's input until it was restarted. The speaker now notices that, warns about it in its health check, and restarts the soundbar once while it plays one of its own sources. A TV or HDMI source picked on the soundbar does not count as a refusal, and a pick with the soundbar's own key clears it.

## [v0.1.0-alpha.35] - 2026-12-17

### Changed

- The install guide says that a SoundTouch 20 going back to Bose can be off the network for about 12 minutes while Bose's software updates its network chip, and that it should stay powered meanwhile.

### Fixed

- Add speaker in the web app now finds a SoundTouch 300 that runs Bose's software and installs SoundTap on it, like the install scripts already did. A test keeps the web app's list of models in step with the installers' list.
- During an update the SoundTouch 10 no longer shows a steady amber light, which looked like an error: the Wi-Fi light blinks white slowly until the speaker restarts into the new firmware. The Wireless Link blinks the same way. After an update from the app or the buttons, the blinking now lasts until the restart instead of stopping a few seconds before it.
- A speaker that goes back to Bose's software no longer installs SoundTap again by itself. Bose's updater kept the address of the SoundTap package it installed from and fetched it again once its network was up; SoundTap now removes that address when it starts, and leaves any other address of Bose's in place.

## [v0.1.0-alpha.34] - 2026-12-17

### Added

- The web app now has a “Support SoundTap” link under Settings → About SoundTap, which leads to SoundTap's GitHub Sponsors page.

### Changed

- The app, installer and Google Play listing describe SoundTap as firmware for Bose SoundTouch speakers. The compatibility page is one list of the models SoundTap installs on, covering every SoundTouch model; the preview models carry "Preview, not validated", and the installer and the app use the same label in every language.
- The SoundTouch 20 Series II is supported like Series I, with AirPlay 2 and Apple Home, and Apple Home shows and sets the volume on every model. A new features page says what SoundTap does on each model.
- The release guides and bootloader tools now use the same SoundTap name across models.
- The README, the owner and press pages, the landing page and the Google Play listing are tidied up: they describe what SoundTap does, and per-model test results live in the hardware checklist.
- The web app and the app are built with updated libraries.
- Add Speaker in the web app stands on its own: it no longer points to the SoundTap app, and for a speaker that is not on the Wi-Fi yet it shows how to put it in setup mode with its own keys.

### Fixed

- Add Speaker lists a speaker that just went back to Bose's software under “Still with Bose software” right away. Before, it stayed listed as a SoundTap speaker until the searching speaker restarted, because Bose's software answers on the same port: the household check now asks SoundTap itself.
- When Add Speaker is done, it names the speaker by the name SoundTap kept for it, not by Bose's default name.
- Add Speaker no longer lists the speaker doing the search, and keeps its buttons above the player bar on a phone.
- Add Speaker's confirmation no longer mentions the Bose app, and the setup-mode hint says to hold Preset 2 and Volume − for 5 seconds, as the app does.
- AirPlay keeps running if the receiver cannot send a message to the AirPlay clock (NQPTP) at the end of a session.
- Starting AirPlay from standby no longer raises a low volume to the usual wake minimum.
- Saving a custom radio preset or reading Recent no longer sends private stream addresses to TuneIn for artwork.
- Searching again while a speaker restarts no longer interrupts tracking of its installation.
- Add Speaker checks for an active install before starting, retries missed reads and lets you check status after losing contact.
- If installation progress stops for five minutes, Add Speaker offers to check status without starting another install.
- The USB recovery tool's rescue of a backup taken after SoundTap's way back to Bose now leaves a speaker that boots Bose's software. That backup's environment lacked the places Bose's bootloader reads the manufacturing data from, so the Wireless Link started in manufacturing mode and never came up. The tool adds the missing entries when it writes the backup back.
- `soundtap-recovery`: a backup no longer needs a power cycle per session. Every read session now ends by resetting the board, which comes back into ROM USB by itself, as the write sessions already did, so one plug-in at the start is enough for backup, rescue and install; the tool waits for the board and asks for a power cycle only if it stays away. The release's rescue bundle has to be rebuilt for this.
- `soundtap-recovery`: the ROM-USB loader no longer takes SoundTap's own USB gadget for the speaker's ROM. That gadget uses the ROM's USB ids, so a run started while SoundTap was still up talked to it until its 15-second deadline and then turned the real ROM away. The loader now waits for a device with the ROM's two interfaces.
- `soundtap-recovery`: a backup session no longer fails a piece the loader received whole just because the board's "sent" line was lost on its console; the board's checksum still decides. A failed session no longer blames U-Boot when U-Boot did come up, and the loader log now ends with the loader's exit status.
- `soundtap-recovery`: the board now waits 5 s after each backup upload, and a restore wakes its console and prints its done or failed line twice before the reset, so lines are no longer lost while the USB console comes back after a transfer. The watch per session is 240 s.
- `soundtap-recovery`: a write that stopped at one session can start there again with `--from-session N`, and a session that failed is only tried again once the speaker has reset itself back into its ROM, keeping the log of each try. The ROM-USB loader no longer needs root: it waits for the udev rule to give it a new device's node.
- `soundtap-recovery`: a session that fails now names its loader log by its path. A failed `detect` keeps that log instead of deleting it with its temporary folder, and running a backup again keeps the log of the earlier try beside its pieces.
- A first install from Bose's software could finish, then come back up on Bose: once SoundTap's boot chain was written, Bose's updater went on to its own bootloader step and wrote Bose's bootloader and settings back over it. The installer now pauses Bose's updater before it touches the boot chain, and lets it go again only if the install stops before the switch.
- A SoundTap install from Bose's software right after a recovery over the USB cable could come back up on Bose: most likely because the recovery tool's boots were counted as failed boots of the new system, so the speaker fell back at once. The recovery tool's bootloader no longer counts its boots, and the installer starts the count over when it writes SoundTap's bootloader, so the speaker no longer needs a power cut between a recovery run and the install: unplugging the USB cable boots it, and if it does not start within a minute, cut its power.
- An install from Bose's software now keeps its log on the speaker's persistent storage (`/mnt/nv/soundtap-installer.log`) as well as in memory, so an install that stops and that Bose's updater restarts still leaves a record of which step failed.
- The update action now distinguishes a failed release check, a failed download and a package whose signature could not be verified.

## [v0.1.0-alpha.33] - 2026-12-15

### Changed

- Every SoundTap alpha now also sends the Android app to Google Play's open test, so people can try new versions of the app without installing it by hand.
- The guides, the installer and the hardware checklist now say what recovery has run, on every route. The USB stick: the SoundTouch 20 took the SoundTap file and Bose's file (2026-12-14); the SoundTouch 10 took the SoundTap file (2026-11-28) and Bose's file (2026-12-04, a development build; a rerun on the current software is planned); the SoundTouch 300 has had no stick run yet; the Wireless Link has no stick route and recovers over ROM USB. The ROM-USB tool `soundtap-recovery` is proven on the Wireless Link (backup of all 13 partitions, check, boot-chain repair, install and rescue, 2026-12-03 and 2026-12-04) and counts for the other models by the owner's decision of 2026-12-02; the SoundTouch 20 needs its BUSY pad held.

### Fixed

- In the Apple Home app, the volume bar of a speaker's tile now has a knob, and moving it sets the speaker's volume.
- A source switch or track change that came in at the very moment the audio mixer started could be missed by it; the mixer now sees every flush from the moment it takes its first block.
- Radio track titles that the station sends in capitals ("Blue Moon" by "ZARA LARSSON" on Qmusic) now show in TuneIn's spelling ("Zara Larsson") in the app, the web app and Apple Home when TuneIn names the same song.
- Removing one item from Recently played no longer takes another item with it, and playing an album or group again no longer replaces a different one from the same source.
- A radio stream URL you typed in that cannot start now shows the same short reason as a TuneIn station (DNS lookup failed, cannot connect, TLS failed, no stream address, station sent no audio) instead of always "decoder stopped".
- The song name of a radio stream URL you typed in now shows when the stream is on your home network, with accents and symbols intact.

### Security

- The speaker's software now carries the upstream fixes for the security problems found since alpha.32 in its audio decoder (FFmpeg 9.1), its GLib library, its Avahi network-discovery daemon and its Linux kernel (6.12.121 plus one further fix). The ones that concern code SoundTap does not build are recorded as such in `os/ignore-cves.mk`.
- The speaker no longer answers a ping sent to a multicast or anycast IPv6 address, which let another device on the network tell whether the speaker was listening in promiscuous mode (CVE-2010-4563). Pings to the speaker's own address still work.

## [v0.1.0-alpha.32] - 2026-12-13

### Added

- In Speakers at soundtap.local, you can now find another supported Bose SoundTouch on your network and install SoundTap on it.

- You can now install SoundTap with the free Android app on Google Play or use the web installer as before.
- USB recovery now shows progress and the result on the SoundTouch 20 display. The SoundTouch 10 signals recovery and the result with its Wi-Fi light.
- The Android app now also runs on Google TV and Android TV, where you control your speakers with the remote's D-pad. Tablets turn to landscape and back.

### Changed

- A radio station that cannot start now stays shown as failed, with a short reason (DNS lookup failed, cannot connect, TLS failed, no stream address), while the speaker keeps retrying it in the background. It used to show buffering again on every retry.
- The README now has side-by-side buttons for the web installer and Google Play.
- The web installer now explains which options work on a phone or tablet and opens Google Play in a new tab. On iPhone and iPad, the Android app appears last.

### Fixed

- Station names with accents in the now-playing line, such as RONDÉ on Radio 538, no longer show as RONDÃ‰ in the web app and on the Apple Home tile.
- An ST20 on some Wi-Fi access points (a UniFi U6+, for one) got an address but could not reach the router, the internet or the phone: radio kept buffering and `soundtap.local` did not answer. It now receives the frames such access points send with Wi-Fi quality of service.
- The Apple Home tile of the speaker now announces volume control, so Home can show a volume slider, and moving it sets the speaker's volume for every source.
- An ST20 with a working Wi-Fi link is no longer restarted every ~12 minutes when the router does not answer ping. That dropped Wi-Fi, stopped playing radio and made the `soundtap.local` name flip between speakers.
- The Terminal installer on macOS no longer stops with a syntax error before looking for speakers.
- AirPlay starts at the sender’s volume and stays at zero while waiting for it. Connecting no longer briefly raises a muted speaker to volume 20.
- Multiroom diagnostics no longer count silence during startup as a playback stall.
- The phone app now searches the current Wi-Fi network even when the last speaker is missing or back on Bose software. You can forget an unreachable speaker or install SoundTap on a Bose speaker it finds.

## [v0.1.0-alpha.31] - 2026-12-13

### Changed

- Added regression tests for firmware installation checks, saved MQTT settings, source switching and root helper startup.

### Fixed

- Restarting the speaker from the app now keeps the last volume and bass settings, even if you changed them seconds earlier.

## [v0.1.0-alpha.30] - 2026-12-12

### Fixed

- When you close the update screen, the speaker and its TV row stop showing “Updating…” and the controls work again as soon as the speaker returns on the new version.
- Apple Home steps through every saved preset even when two buttons play the same station. Opening the speaker again retries a cover that failed to load.

## [v0.1.0-alpha.29] - 2026-12-12

### Added

- The Android app speaks all 25 of SoundTap's languages from its first screen on: the welcome, the speaker search and installing SoundTap on a speaker with Bose's software, which were in English and Dutch only.

### Changed

- The Android app no longer asks for permission to draw over other apps or to read and write shared storage: it never used them.

- A speaker that leads a group now notices when the group's stream stalls on its way out. Each stall is logged with how long it lasted, how late the audio was and how much of it the other speakers never got, and the speaker's health report (and the support bundle) counts the stalls and the lost and late audio. Before, the other speakers could miss seconds of music without a trace in the leader's log.

### Fixed

- A Spotify preset pressed after the speaker was off, or while another source played, could stutter for its first seconds, most of all on a SoundTouch 20 the first time Spotify played. Since alpha.28 a source switch started the next source after half a second of buffer, as a track change does, even when it came in slower than it plays. A new source that keeps up still starts after half a second; one that comes in late now waits for the speaker's full start-up buffer.
- Add to Home Screen on an iPhone suggests "SoundTap" as the name again, instead of the room shown at that moment. The browser tab still names the room, as in "Keuken · SoundTap".
- Holding a preset key while the speaker is in standby, or while it plays something a preset cannot keep (AUX, Bluetooth, AirPlay), no longer shows "Save as preset" on the SoundTouch 20 and then "Nothing to store". The speaker turns on and plays that preset, as a short press does. A preset is still saved by holding its key while a station, a media-server track or a Spotify list from the SoundTap page plays.
- In a group, a follower's sync could jump by about 25 ms and jump back some 15 seconds later, each jump a short audible skip on that speaker. A change of under 35 ms is now only made once it has held for 25 seconds, so a brief swing no longer moves it; slow drift and larger jumps are followed as quickly as before.
- About half a second of Spotify could still be heard after a radio preset was picked while Spotify played, most on a SoundTouch 20: what Spotify wrote after it was paused played on while the speaker waited for it to stop. Nothing of the previous source plays from the switch on now.
- On the Wireless Link Adapter, about half a second of the previous source still played after the speaker was turned off or another source was picked, because it was already on its way to the speaker. That half second is now taken back and faded out, so the old source stops within about a tenth of a second.

## [v0.1.0-alpha.28] - 2026-12-12

### Changed

- The web UI is rebuilt as the same React Native UI as the new Android and iOS apps, with a calmer design: a card when a speaker stops answering, outlined secondary buttons, a progress ring while updating, and lighter speaker drawings in dark mode.
- Bluetooth shows pairing first and keeps the paired devices folded away; forgetting one asks first. MQTT is set up step by step. Media servers say what to check when none are found.
- Home Assistant is reached through the SoundTap integration for Home Assistant, which Settings › Integrations links to; MQTT is for other hubs.
- The front-panel keys of a SoundTouch 10 or 20 cost less CPU while none is pressed, and the SoundTouch 20's display less while music plays. Presses, holds and the ten-second key combinations work as before.

### Fixed

- A group whose leader's stream stopped for longer than about 1.4 seconds stayed delayed against the leader afterwards, so the leader moved its own sound and later short pauses dropped audio on the other speakers. The followers now pick up fresh audio and play in step again as soon as the stream runs.
- Music that played on for two to three seconds after the speaker was turned off, or after a preset was picked while Spotify played, until the new station had buffered. The previous source's queued audio is now dropped the moment it is left, so the speaker goes quiet at once while the next source starts. Grouped speakers go quiet with it. On the SoundTouch 10, 20 and 30 the codec also fades out the last half second already on its way to the speaker, in about 3 ms; the Wireless Link Adapter and the SoundTouch 300 still play that last half second.
- On a phone, a tap on a volume bar moves the volume towards the tap again, one step of at most 10 at a time, instead of doing nothing. Holding a preset no longer brings up the iPhone's menu for the picture, and pulling a sheet down on an iPhone no longer scrolls its list along.
- An error outside a page (in the bars or prompts around it, or while the page starts) shows the error screen with Reload instead of a blank page.
- In the browser and the home-screen app, what used to move moves again: the bars of a playing speaker, the spinners, the placeholders while a page loads, a page sliding in, a message rising. Less motion, when the phone or computer asks for it, still keeps them still.
- While the speaker is offline, the play button in the bar at the bottom is greyed out again.
- A screen reader calls the dimmed area behind a sheet or the menu "Dismiss" again, instead of a second button named after the sheet.
- The eye that shows a password lights up again under the mouse.
- Switching Spotify or AirPlay off or on in the settings took up to a minute to apply after Spotify had been paused, and a Spotify preset pressed in that minute did not start. It now applies within a few seconds.
- A Spotify preset that did not start when Spotify had just closed the speaker's session, which it does now and then, or shortly after a network drop. The speaker now logs in to Spotify again within a second of losing the session, and a preset pressed meanwhile waits for the new session and then plays.

## [v0.1.0-alpha.27] - 2026-12-11

### Removed

- The separate soundtapd upload (`POST` and `DELETE /api/soundtapd`), a developer tool. soundtapd now comes only with a SoundTap release; files a previous upload left behind are removed at start. The `install-app.sh` and `swap-soundtapd.sh` tools and `make app` are gone with it.

## [v0.1.0-alpha.26] - 2026-12-11

### Added

- On a SoundTouch 10 or 20, holding Volume − and Preset 4 for ten seconds while the speaker runs checks for a newer SoundTap release and installs it, as the Updates page does, like Bose's software did. Held at power-on, the same keys are still the USB stick recovery.

## [v0.1.0-alpha.25] - 2026-12-11

### Fixed

- Grouped speakers that drift apart or jump out of step after a while, mostly with a busy leader such as an ST20 playing Spotify while its volume changes. A pause of the leader's group stream of more than a second, up to about 1.4 seconds, no longer delays that stream for good, so the leader's buffer does not run full and drop audio the other speakers then miss, and the leader no longer moves its own sound with every short pause.
- A SoundTouch 300 in a group sounded about 55 ms after the other speakers. Its soundbar processor's own delay is now counted.
- Grouped speakers that drifted apart in the first minutes after one of them started, and then jumped back. A speaker now sets its clock in one step when it starts, instead of slowly pulling it into line, which made its audio run a little fast or slow while it did.

## [v0.1.0-alpha.24] - 2026-12-11

### Fixed

- A loud plop from the ST20, and from the ST10 and the Wireless Link Adapter (and the models built on them), whenever the audio briefly ran short, for example while an ST20 led a group with Spotify, and when playback stopped or started. The speaker stopped the clocks of its sound chip at those moments; it now keeps them running, so a short gap is silent. If the clocks stop anyway, the speaker logs an error that shows in its support bundle.

## [v0.1.0-alpha.23] - 2026-12-11

### Changed

- The update file is now `SoundTap-X.Y.Z.stu`. A speaker on 0.1.0-alpha.21 or older updates to 0.1.0-alpha.22 first and then to this release, or you upload this `.stu` with its `.sig` on its Updates page.

## [os-v0.1.0-alpha.22] - 2026-12-10

### Added

- Notifications: `"volume": -1` on `/api/speaker/notify` (or `?volume=-1` with an uploaded clip) plays the clip at the speaker's own volume, at 10 or more, so a doorbell is as loud as the music it interrupts.
- The live state stream `/api/events` names the speaker this one follows in `leader`, so a client such as the Home Assistant integration sees a speaker join or leave a group without asking.
- The speaker's log names where every volume and mute change came from, with the old and new level: the web app (with the client's address), UPnP, AirPlay and the Home app, Spotify, Bluetooth, the keys or remote, the soundbar or the adapter's host, MQTT, the alarm, or SoundTap itself. A volume jump nobody remembers can now be traced.

### Changed

- The speaker and the installer call it SoundTap, no longer SoundTap Core.

### Fixed

- A plop with about two thirds of a second of silence during playback, now and then after a station or track starts, new in 0.1.0-alpha.21. The audio mixer runs at normal priority again: at real-time priority it could lock up the speaker's single core for a second while the app cleaned up memory.

## [os-v0.1.0-alpha.21] - 2026-12-10

### Changed

- SoundTap now ships as one update. Speakers updated only through Home Assistant will see the first combined release on their Updates page, not in Home Assistant; after installing it, Home Assistant follows SoundTap updates. `POST /api/update` is gone: `POST /api/core-update` installs the release.

### Fixed

- SoundTouch 20 and SoundTouch 20/30 Series III: the display's fonts take 6.4 MiB of the speaker's memory instead of 11.9, with the text looking the same. That leaves more room on a speaker with little RAM to spare. Unproven on hardware.

## [app-v0.1.0-alpha.20] - 2026-12-09

- The SoundTap app that SoundTap Core 0.1.0-alpha.20 carries; what it changes is listed under that release.

## [os-v0.1.0-alpha.20] - 2026-12-09

### Changed

- The installer page at [`/installer/`](https://stein155.github.io/soundtap/installer/) is the
  step-by-step wizard again, in 25 languages: it asks for your speaker, shows only its steps and
  the way back to Bose, and leads you to the install command or the upload page. It no longer
  starts an install itself; the site's install buttons open it.

### Fixed

- Notifications louder than the listening volume no longer lose their start. The clip waits until the speaker's volume has been turned up for it, at most 2 seconds; before, the start played at the old volume, and on a muted SoundTouch 20 the first second of a doorbell was silent. Unproven on hardware.
- AirPlay: a cover picture over 2 MiB, more than SoundTap shows, is no longer passed on inside the speaker; the last track's cover is cleared instead, as before. A sender's request bigger than 8 MiB is read past without the speaker setting memory aside for it, so one request cannot take the speaker's RAM, and playback goes on. Unproven on hardware.
- Factory reset: a speaker that was factory reset in SoundTap, went back to Bose's software and gets SoundTap installed again takes over the name, presets and Wi-Fi network Bose's software holds, as on a first install. Before, the reset kept a note that this had been done once, so the speaker came back unnamed, without presets and on its setup network. A factory reset alone still brings nothing of Bose's back while SoundTap stays installed, and without a factory reset SoundTap's own settings still win when it is installed again. It needs the reset and the new install to both be done with this release or later.

## [app-v0.1.0-alpha.19] - 2026-12-08

- The SoundTap app that SoundTap Core 0.1.0-alpha.19 carries; what it changes is listed under that release.

## [os-v0.1.0-alpha.19] - 2026-12-08

### Added

- Preview models: the speaker's settings page warns that SoundTap was never tested on the model and that the way back to Bose's software is unproven. The warning appears on preview models only; tested models are unchanged.

### Changed

- SoundTouch 20: the standby clock is as bright as on Bose's own firmware again, and walks over the panel as Bose's does. It is full white, in thinner digits like Bose's; the dimmer clock of alpha.18 looked much darker than Bose's. Every 5 seconds it moves one pixel diagonally, turning back at the edges, over the same part of the panel as Bose's clock, so its pixels wear about as slowly as under Bose's clock on a 24-hour clock, and about one and a half times as fast on a 12-hour clock. A 12-hour clock shows PM under the time in the afternoon and no AM in the morning, as Bose's does, and the time no longer drops 6 pixels in the morning.
- Mute: a muted speaker now stays muted when its volume is set to the same or a lower level, from the app, the API, the remote's volume down button, AirPlay or a controller; only turning the volume up lifts the mute, as on Bose's own firmware. The level set while muted is the one the speaker comes back at. The volume up button still unmutes at the level the speaker had, and the alarm still unmutes the speaker. Spotify and the Home app's tile show 0 while the speaker is muted, so any level they set above 0 unmutes it; so does a volume change made on the host product of a Wireless Link adapter. Spotify's report of the 0 SoundTap sends it on mute, or of an earlier level, no longer resets the stored level or unmutes the speaker.

### Fixed

- App updates: a speaker with too little free memory refuses an app update before it starts, with "the speaker is low on memory; restart it and try again", instead of running out of memory halfway, which restarts the speaker. The new app is held in RAM next to the running one while it is checked and stored, about 19 MB each, and the speaker keeps 12 MB more free for the check, the compression and its music services; a SoundTouch 20 usually has 35 to 40 MB free, enough. This covers the Update button and an uploaded app; a SoundTap Core install is unchanged.
- AirPlay: the album cover now shows when an iPhone, iPad or Mac plays to the speaker, also from an app such as Spotify. The title and artist arrived but the cover did not: the speaker told senders it took no cover art, and it used only a cover sent inside the now-playing details, not one sent as a picture of its own, which is how these senders send it since the speaker can be added to Apple Home (SoundTap Core 0.1.0-alpha.17). Both ways are taken now, under the same limits: one JPEG or PNG of at most 2 MiB, removed when the session ends, when the sender says the track has none, or when it sends a cover the speaker cannot show, so a track never shows the cover of the one before it. Unproven on hardware.
- Radio: a network stall of 5 seconds is bridged more often, also on a 320 kbps station. The radio now waits until it holds about 8 seconds of audio before it plays, at the start and after a stall that ran dry, counted at the bit rate the station states, or at 320 kbps when it states none; a station's opening burst held only about 3 seconds at 320 kbps. A station with a small opening burst can take up to about 5 seconds longer to start, and the silence after a stall that ran dry can last up to 8 seconds instead of 3. A connection that stays silent once what was read ahead has run out also gets a second one beside it, which takes over as soon as the network is back, instead of waiting up to twice the stall for the first one to pick up again; a stall that what was read ahead covers still plays on without a skip. The amplifier stays open while a station is still buffering, so switching to a slow station does not mute and unmute it.
- SoundTouch 20: Wi-Fi no longer drops a good connection for a few seconds when a single beacon from the access point is received with its security bit wrong; the speaker now leaves only when three in a row show the network changed its security. Missed beacons alone no longer end a connection that is still receiving data: the speaker first asks the access point with a probe request, and still notices an access point that is really gone within 8 to 12 seconds.
- SoundTouch SA-5 (preview): the amplifier controller is now started with Bose's own sequence at boot, and SoundTap drives the amplifier's standby line. Before this nothing took the amplifier out of standby. Unproven on hardware: nobody has run it on an SA-5.
- SoundTouch 30 (preview, all series): SoundTap now starts the sync-out clock that Bose's software runs on the SoundTouch 30 alone, with Bose's values. What the clock feeds and its polarity are not known, and none of it has run on a SoundTouch 30. On a SoundTouch 20, which shares its device tree with the first SoundTouch 30, one pad (`uart0_ctsn`) changes from the state SoundTap left it in (it set nothing there, and nothing used it) to the output of timer 7, stopped, as it is under Bose's software; the timer is never started there. The Portable and the scm SoundTouch adapter, whose trees are built on the SoundTouch 20's, get the same stopped timer, as under Bose's software.
- SoundTouch 300: the soundbar no longer gives the speaker module up (lamps blinking orange, the remote and the TV volume no longer reaching SoundTap) when SoundTap is busy: the soundbar's health checks are answered at once, apart from everything else, and also while SoundTap restarts. A SoundTap that hangs is restarted within about half a minute, before the soundbar's one-minute limit.
- Preview models (SoundTouch Portable, SA-5, SoundTouch adapters): the wake thresholds and the start volume are Bose's own for each (Portable wakes at 30 or louder; SA-5 starts at 30; adapters start at 30 and wake at any level). Unproven on hardware.
- SoundTouch 300: a soundbar that gave the module up anyway comes back without being unplugged: after two minutes of silence SoundTap restarts the whole bar once, which also restarts the module and may switch the TV on. It does so at most once an hour, and not again while the last restart did not bring the soundbar back: then the soundbar waits for its owner to unplug it and plug it back in.
- Bluetooth: the phone's volume keys move the speaker at once, and the level ends where the phone shows it. A phone can no longer make the speaker suddenly loud: a connection's first volume report raises the level by one step of the phone at most, and each later one by at most ten steps. The speaker's own buttons and the app win over a phone report that arrives late, and the phone's keys keep working after them.
- Support bundles: the speaker's own device id is redacted also when it is all digits, which a hardware MAC under an all-digit vendor prefix can be.
- Multiroom: a follower no longer skips or repeats a few ms of audio every few seconds. The measured delay of each speaker wanders by a few ms, and every 10 ms it moved set a new latency on the follower, which then resynced: 51 times in ten minutes with the noise measured on an ST10 following an ST20 (6 ms sd per window), now 4 to 5 times on average in a model of that noise (at most about 20). With milder noise (within ±6 ms) a real change of 20 ms or more is followed within about 5 seconds; smaller changes on both speakers at once, or a slow drift, can leave them slightly more than 20 ms apart for up to about 40 seconds. At 6 ms sd the noise alone can leave them more than 20 ms apart for up to about 35 seconds.
- Wi-Fi: a speaker that lost its network and starts its Wi-Fi over joins its saved network again instead of opening the setup network for a minute while that network is in range. On the SoundTouch 20 the previous Wi-Fi client could still be shutting down when the new one started, and the new one then failed; one that does not stop within 3 seconds is now ended, and a start that fails once is tried again before the setup network opens.
- Preview models (SoundTouch 20/30 Series III, SA-5, SoundTouch adapters): the firmware page takes Bose's own 27.0.6 update package for the speaker, so the way back to Bose's software is no longer refused as too large or unknown. Only that package is taken: one for another model, an older one included, is refused, because its root file system lacks the speaker's own audio scripts. It is still untested on these models. A package for an adapter's host product is not taken: go back with the adapter's own package and let Bose's software update the host. This covers the firmware page only: the USB-stick way back lives in U-Boot, is unchanged, and may still refuse Bose's larger file on these boards.

## [app-v0.1.0-alpha.18] - 2026-12-06

- The SoundTap app that SoundTap Core 0.1.0-alpha.18 carries; what it changes is listed under that release.

## [os-v0.1.0-alpha.18] - 2026-12-06

### Changed

- SoundTouch 20: the standby clock is dimmer (grey 4 of 15 instead of 7), so the panel's most-used pixels wear no faster than under Bose's own clock. It still moves only a few pixels around its place.

### Fixed

- Multiroom: a speaker that has just joined a group as a follower is refused as a leader at once, instead of for up to a second still accepting another speaker's request to follow it.

## [app-v0.1.0-alpha.17] - 2026-12-06

- The SoundTap app that SoundTap Core 0.1.0-alpha.17 carries; what it changes is listed under that release.

## [os-v0.1.0-alpha.17] - 2026-12-06

### Added

- `soundtap-recovery restore` and `install --boot-chain-only`: write partitions of a backup, or the release's boot chain, over ROM USB, with the board read again first, a typed confirmation and the bundle's generic RAM U-Boot. `restore` refuses a backup of another model or another unit.
- `soundtap-recovery install FILE.stu`: installs a speaker from one `.stu` over ROM USB, with no working software on it. A SoundTap package goes into the Pong slot with its boot chain; Bose's own SoundTouch update goes into the Ping slot with Bose's boot chain and a stock environment, which is meant to take a speaker back to Bose's firmware without a backup; no speaker has yet been seen to boot Bose's software from it, and `install` says so before the word is asked. The tool reads the model from the board, checks every CRC of the package and a `.sig` next to it, refuses a package for another model, and never writes the manufacturing data or the speaker's settings.
- `soundtap-recovery rescue BACKUP`: writes a whole backup back to the speaker it came from, boot chain included, except its manufacturing data.
- `soundtap-recovery detect` and `backup` now read the preview boards (SoundTouch 20 and 30 Series III, SoundTouch 30, SA-5, Portable and the adapters) and report their SYSBOOT value. Nothing is written to one unless `rescue` or `restore` is given `--preview-board`, and then only its own backup: `--other-board` is refused on a preview board, and so is a board whose straps are the other module's. `install` never writes one. `detect --json` gains a `preview` field, false on the tested boards. A board the tool names `spotty` may be another scm board (SoundTouch 30, Portable, scm adapter) whose variant resistor was not read while it still runs Bose's software: the tool says so before a write, and the person must confirm it is a SoundTouch 20.
- The Apple Home tile and Control Center show what the speaker plays from its own sources and control it. Radio shows the station as "Preset N · station" when it is a preset, with its cover, or the preset's logo until the station has one; a Spotify preset shows its slot too. Spotify and DLNA show the track with its length and can seek. Play/pause and volume work for every source, and on radio or a preset next and previous step through the presets that hold a station, cover included. In standby the tile offers the last preset played: play starts it, next and previous the one after or before it. During AirPlay the iPhone shows its own now playing, as before. shairport-sync carries small patches for this (ADR 0139); a speaker that was in a home before has to be added again once.

### Changed

- The Wireless Link's ROM-USB restore can build one RAM U-Boot that takes any restore blob and checks it against the length and crc32 in the blob's own header (`SOUNDTAP_UBOOT_NAND_BLOB=1`, `rom-usb-restore.py --generic-uboot`), instead of one U-Boot per blob.
- A hardware check that passed on an earlier build now carries to the release candidate when the code it exercises has not changed; each speaker gets a smoke test on the candidate.
- No WPA3: the speakers no longer offer WPA3 (SAE), by the owner's decision (Bose's software has
  none either). A network that mixes WPA2 and WPA3 joins over WPA2, and a WPA3-only network now
  says in the setup page and the settings that it only accepts WPA3, which the speaker does not
  support, and to set the router to WPA2 or WPA2/WPA3. Management frame protection stays
  optional. The SoundTouch 20's network card firmware and driver change with it.
- Recorded SoundTouch 10 hardware checks on alpha.9 and a development build of main.

- Recorded an owner run on a SoundTouch 20 Series II with alpha.8.
- Recorded a SoundTouch 20 run with a paired client on alpha.9.
- Recorded SoundTouch 20 playback, logo, support archive, supervisor, media-server, multiroom and partial AirPlay checks on an alpha.9
  development build.
- Recorded a hardware run on a SoundTouch 300 with a development build.
- Recorded a Wireless Link run with a paired client on alpha.9.
- Recorded Wireless Link checks on a development build of main, including two failures: the
  support bundle reveals the speaker's MAC address and BlueALSA does not start.
- Recorded Wireless Link Bluetooth, media and Wi-Fi checks on a later development build of
  main, including failures: radio read-ahead does not bridge an 8 s network stall, and the
  support bundle still reveals the speaker's MAC address.

### Fixed

- Spotify: two speakers with the same name on one Spotify account, say a "Keuken" at home and
  one at another house, no longer share a Spotify Connect identity, which hid one of them in
  the Spotify app. Each speaker now keeps its own identity, also across a rename. Spotify
  sees every speaker once as a new device after this update; the stored login stays.

## [app-v0.1.0-alpha.16] - 2026-12-04

- The SoundTap app that SoundTap Core 0.1.0-alpha.16 carries; what it changes is listed under
  that release.

## [os-v0.1.0-alpha.16] - 2026-12-04

The sixteenth alpha of SoundTap Core 0.1.0, the candidate for 1.0.

### Fixed

- AirPlay 2 playback now shows the cover: the picture an iPhone sends inside its now-playing information was dropped, so `/api/now` had the track, artist and album but an empty `art`. soundtapd now keeps the one current cover in a file on the speaker and `art` is the address `/api/airplay/art?v=...` that serves it, so a poll of `/api/now` stays small. The cover goes when the track changes without one or the session ends.
- Back on SoundTap after a return to Bose's software, the radio presets you set on Bose replace the SoundTap presets in the same slots; slots you did not change on Bose keep their SoundTap preset. Only presets are taken over again, not the name or the clock.
- The install script (`install.sh`) follows Bose's own install status instead of waiting blind: it shows "downloading 34%" or "installing" as the speaker reports it, says the speaker is restarting into SoundTap once Bose's software is gone, and when the speaker stays idle it says the install did not start, asks once more and then stops with what to do. The speaker downloads SoundTap from GitHub itself, and stock firmware can only open https addresses when its clock is right: after a power cut the clock starts at 6 July 2015 and is set by the speaker itself once it has internet, usually within a minute (the 10-minute wait covers slower cases). The script reads the speaker's clock (`:8090/clockTime`) first and waits until it is within a few minutes of the computer's, shows that it is waiting, and after about ten minutes stops with advice (check the speaker's internet, unplug it and plug it in, try again) without having changed anything. When Bose's software refuses the start, the script says the HTTP status and what it answered. `install.ps1` does the same, and neither needs python3 or a web server on the computer any more. The first-install feeds name SoundTap Core 0.1.0-alpha.15 instead of alpha.6.
- A wake keeps a speaker the user left muted or at volume 0 muted at 0 on the SoundTouch 300,
  which has no wake floor, and the soundbar processor's own level after a wake of SoundTap's own
  is no longer taken over for 5 s: SoundTap sends its level and mute back instead (the
  SoundTouch 300 read volume 10 unmuted within 3 s of a wake, 2026-12-04).
- A phone streaming over Bluetooth can no longer set the speaker to its own volume for the first
  moments of a stream. For the first two seconds of a connection the phone's volume does not move the
  speaker above its level from before the connection, the speaker's level is written to the phone
  again (up to three times) until the phone has answered, and a level the phone held before its
  answer is ignored until it moves, after which its first move changes the speaker's level by as much;
  before, the phone's old level (100% in a test) set the speaker
  to 100, unmuted, until the next poll. The phone's answers to several key presses on the speaker in
  a row are not taken for its moves.
- The support bundle's redaction covers every MAC address, serial number and token, not only the speaker's own.

### Changed

- The first-install feeds (`soundtouch` and `soundtouch-preview`) are now assets of the Core release they name, published with it. The install scripts take them from the newest published stable Core release, and from the newest alpha only while no stable release exists.

### Removed

- Removed the browser installer. [`/installer/`](https://stein155.github.io/soundtap/installer/) now
  shows the `install.sh` and `install.ps1` commands and links to the installation guide.

## [app-v0.1.0-alpha.15] - 2026-12-03

- The SoundTap app that SoundTap Core 0.1.0-alpha.15 carries; what it changes is listed under
  that release.

## [os-v0.1.0-alpha.15] - 2026-12-03

The fifteenth alpha of SoundTap Core 0.1.0, the candidate for 1.0.

### Fixed

- A speaker no longer follows itself when asked to follow its own room name. The bare room name
  (`woonkamer`), its `.local` form, its host name and its device id are all refused with 400; before,
  the room name was accepted and the speaker sat on a silent MULTIROOM source at its own volume.
- A follower no longer leaves its group while the leader is still there and only the leader's
  multiroom server keeps restarting; before, five minutes of that sent the follower to standby.
- A SoundTouch 300 keeps its volume and mute when it goes to standby. The soundbar reported a
  level of its own then, and the speaker took it over, unmuted. On waking, the speaker now gives
  the soundbar its own volume.
- Radio no longer goes silent on a network stall of a few seconds that its read-ahead could bridge. The speaker showed buffering while audio was still playing and then held the returning stream back, which emptied the buffer behind it (on the SoundTouch 20 after 2.4 s instead of about 5 s).
- A radio station that restarts while the network is still away keeps its read-ahead: it is tried again instead of being played on without one, which left the next stall unbridged.
- The Wireless Link, SoundTouch 10 and SoundTouch 300 now use Bose’s DDR timings for their chip package. The SoundTouch 20 keeps its stock ratios.
- During ROM-USB recovery, the RAM bootloader now power-cycles the USB0 PHY before reconnecting to the host.
- The USB recovery loader now looks for the board's second-stage USB device once a second instead of waiting for a hotplug event, which never reaches its container; recovery no longer depends on the device still being on the bus when that stage starts.
- `rom-usb-read.sh` stops once the board reports the end of its dump, instead of keeping the loader open for the full 15 minutes on every read: the loader ends a netconsole watch at its marker.

### Changed

- Every speaker now runs the same bootloader, as Bose's own firmware does: one SPL and one
  U-Boot for the SoundTouch 10, 20 and 300 and the Wireless Link, which tell the models apart by
  the chip package. The SoundTouch 20 no longer waits 3 s for a USB host at power-on, so its
  boot picture comes about 2 s sooner. The update package still carries the SPL under the
  SoundTouch 20's name for earlier releases' installers. On the serial console U-Boot now calls
  itself SoundTap rather than WLA (prompt `SoundTap> `).

## [app-v0.1.0-alpha.14] - 2026-12-03

- The SoundTap app that SoundTap Core 0.1.0-alpha.14 carries; what it changes is listed under
  that release.

## [os-v0.1.0-alpha.14] - 2026-12-03

The fourteenth alpha of SoundTap Core 0.1.0, the candidate for 1.0.

### Added

- `soundtap-recovery` (new `recovery/` component): `detect`, `backup` and `verify` for a SoundTouch in mask-ROM USB mode, on Linux and macOS. It reads which model the board is from the board itself, backs up the whole NAND with OOB and writes a manifest, and checks a backup against it. It writes nothing to the speaker. See [Backing up over USB](docs/owners/usb-backup.md).

### Fixed

- The way back to Bose's software, by USB stick or from the Updates page, no longer fails with -27 on a speaker whose environment holds entries from earlier firmware: the 8 KiB copy Bose's bootloader reads now takes only the entries it needs. When even those do not fit, the Updates page refuses before it writes anything, and the debug page's USB stick section shows how much room that copy takes and names the entries that stay out, never their values.
- Entries earlier and development builds left in the bootloader environment are removed at its next write; nothing extra is written for it.
- The way back to Bose's software writes Bose's own slot recipes byte for byte, so the environment it leaves is the speaker's stock one apart from the slot it boots.
- A wedged or missing Bluetooth service no longer leaves a Bluetooth key press or reconnect hanging, and a command the root helper stops at its deadline no longer leaves its child programs running.

### Changed

- The firmware install error for an unfamiliar bootloader layout no longer says WLA, since every model is checked; the init-to-soundtapd audio flag is now `AUDIO_READY`, and soundtapd still understands the old `WLA_AUDIO_READY` from an alpha.13 or older image.
- A reboot is now always a warm reset, as Bose's own firmware does; after a confirmed start it
  was a cold one.
- The developer recovery tools moved into their own top-level folder, `recovery/`.

## [app-v0.1.0-alpha.13] - 2026-12-02

- The SoundTap app that SoundTap Core 0.1.0-alpha.13 carries; what it changes is listed under
  that release.

## [os-v0.1.0-alpha.13] - 2026-12-02

The thirteenth alpha of SoundTap Core 0.1.0, the candidate for 1.0.

### Fixed

- The last blocks of a UPnP track no longer play after the speaker has reported the track's end: the end marker could overtake audio still waiting in the bus, which cut the track's tail or started the next track too early.
- Recently played displays Liked Songs in the current language, including after a language switch.
- Favorites without saved artwork use the same TuneIn image host as the recent list.
- The Auto-off label, its hint and the speaker versions wrap on narrow screens.
- The speaker sheet shows Standby when the speaker is off.
- The Settings overview leaves the Integrations status blank while settings load.
- The volume slider shows odd levels correctly and moves in increments of one.
- The web app tells you to enable JavaScript when it is off.
- A speaker whose Wi-Fi chip is not there when the network is brought up (a SoundTouch 20's network card restarting, say) looks for it again every minute instead of staying without Wi-Fi until it is power cycled.
- AirPlay 2: the track title, artist and album from an iPhone now show on the speaker and in the app; they stayed empty before.
- **No crackle when a phone hands over from Bluetooth to Spotify.** Picking the speaker in the
  Spotify app while the phone played over Bluetooth gave a run of pops: the Bluetooth player
  kept writing for a second or more next to Spotify. Another source now waits until Bluetooth's
  player has stopped before it plays.
- Radio, a UPnP track, AUX and a multiroom follow stop before AirPlay, Spotify or Bluetooth
  takes over as well, instead of a moment after, so the switch has no click of the old source.
- A source change from a preset, a key or the end of a session stops the old source and waits
  until it has gone quiet before the new one plays, as a switch from an app already did, and
  quick switches one after another no longer overlap. Bluetooth now reads the selected source
  from soundtapd itself rather than from a marker of its own (ADR 0138), so this app needs a
  SoundTap Core of the same release or newer (Core level 2).
- A speaker that is joined but has lost its address (the router's DHCP server stopped answering after a power cut) starts over after 90 seconds, joining another saved network or opening its setup network, instead of staying without an address.
- A SoundTouch 20 that updates its network card's firmware no longer reports a Wi-Fi "boot contract failure" in the health report while the card restarts, and the report that Wi-Fi never appeared goes away once it is back instead of staying until the next boot.
- A speaker that follows one leader and, within seconds, another one (or leaves the group) is no longer put into the first leader's Snapcast group afterwards.
- Uploading an app (`POST /api/soundtapd`) is no longer refused with "text file busy" when another process of the speaker starts at the same moment.
- Going back to Bose with Bose's file on a USB stick no longer stops on a SoundTouch 10 with ten fast blinks and `soundtap.recovery=-27`: the environment written for Bose's bootloader leaves out the entries SoundTap's bootloader sets again at every boot, so it fits the 8 KiB Bose's bootloader reads. The way back from the web interface does the same. The debug page now names -27.
- The web app’s error screen explains how to confirm a diagnostics download on the speaker and shows a readable message if it fails.
- A phone's Bluetooth audio stops at once when another source takes the speaker, instead of up to 10 seconds later, which chopped it into the new source's audio: the speaker's app could not wake the Bluetooth script through its pipe.
- A UPnP folder that plays track after track no longer counts an underrun in the speaker's health at every track change.

## [app-v0.1.0-alpha.12] - 2026-12-02

- The SoundTap app that SoundTap Core 0.1.0-alpha.12 carries; what it changes is listed under
  that release.

## [os-v0.1.0-alpha.12] - 2026-12-02

The twelfth alpha of SoundTap Core 0.1.0, the candidate for 1.0.

### Fixed

- The now-playing page no longer shows a Spotify song, or a song from a source without a station name, twice: Spotify shows its playlist above the song, or the album when the playlist is not known.
- **A phone's volume slider and the speaker's volume follow each other over Bluetooth.** The Bluetooth stack in the image refused a phone's request to follow the speaker's volume, so the phone fell back to its own volume and the two acted as separate, stacked levels. The slider now moves the speaker, and the web app, keypad and other changes to the speaker's volume move the slider.
- **A phone that pairs or starts streaming now wakes the speaker into Bluetooth.** After pairing a phone the speaker stayed in standby, and pressing play on the phone stayed silent until Bluetooth was picked by hand. A stream (or a pairing in the window) now selects Bluetooth from standby or when nothing plays, with the usual wake volume floor, and never takes over a source that is playing.
- **Setup mode goes straight to the setup instructions.** Holding Preset 2 and Volume Down no longer flashes "No connection" between "Setup mode on" and the instructions on the panel of a SoundTouch 20, and leaving setup mode with the same keys says "Connecting…" at once instead of "No connection" and the setup page; a real network loss still shows it.
- The ST20 no longer shows a volume screen on its display when the wake floor raises the volume as the speaker turns on.
- AirPlay 2: pausing on the iPhone no longer drops the connection; a paused session keeps the speaker for ten minutes and resumes where it stopped.

## [app-v0.1.0-alpha.11] - 2026-12-01

- The SoundTap app that SoundTap Core 0.1.0-alpha.11 carries; what it changes is listed under
  that release.

## [os-v0.1.0-alpha.11] - 2026-12-01

The eleventh alpha of SoundTap Core 0.1.0, the candidate for 1.0.

### Added

- The web app manifest carries the speaker's own name, so speakers added to a home screen or dock side by side are told apart ("Keuken", not "SoundTap" on each).

### Fixed

- **A SoundTouch 20 notices when its router goes dark.** A router that lost power or was switched
  off without saying goodbye left the speaker joined to it for good: no fallback to another saved
  network and no setup network until the speaker was power cycled. It now reports the lost link
  after 8 s.
- Spotify Connect starts after the speaker has given avahi its host name, and again whenever avahi
  changes it. Before, librespot registered first and the rename left the service
  pointing at the old name, so a speaker without a stored Spotify login could be missing in the
  Spotify app.
- A speaker that is on its network when the router goes away opens its setup network after about
  a minute without a link and a failed rejoin, instead of searching for the router for ever.
- A stream that plays true digital silence, such as a quiet passage or a silent track, is no longer reported as "no audio" after 45 seconds; only a source that delivers no audio at all is.
- A speaker can no longer be told to follow itself through another name for its own address.
- Prevented intermittent text-file-busy errors in tests that launch executable fixtures.
- The upload idle timeout test no longer depends on short scheduling intervals.
- Avoided an intermittent failure in the anchor process test under the race detector.
- AirPlay 2: after a pause and a play from the sender, the speaker shows playing again instead of staying paused.
- The way back to Bose over a rebuilt bootloader environment no longer leaves the speaker in
  a boot loop, also after a power cut during it.
- An API request the client gave up on, such as a check that stopped waiting while the speaker
  booted, no longer logs a warning; a request the speaker fails while its client still waits
  does.
- Radio reads up to 3 s further ahead before it starts, and again after a Wi-Fi stall ran the
  read-ahead dry, so a stall of about 5 s plays through. A station whose burst holds 10 s of
  audio starts as fast as before.
- The result of a firmware install is shown in the language of the page, not in English.
- The SoundTouch 300 no longer wakes and plays a preset by itself when the soundbar reports
  its state after a start.
- Support bundles also redact the MAC address inside EUI-64 IPv6 addresses, such as the
  link-local ones avahi logs.
- **Disconnect Spotify works again** on every speaker; it failed with "permission denied".
- Restarting a speaker's Snapcast server, or losing the leader a follower plays from, no longer crashes the Snapcast client with a segmentation fault; it reconnects and playback resumes.
- A Wi-Fi network forgotten just after the speaker joined another one is no longer still used
  when that network goes away.
- The first track of a media-server folder now shows its position as it plays, and a track counts as ended only once its audio has played, not seconds before.

## [app-v0.1.0-alpha.10] - 2026-11-30

- The SoundTap app that SoundTap Core 0.1.0-alpha.10 carries; what it changes is listed under
  that release.

## [os-v0.1.0-alpha.10] - 2026-11-30

The tenth alpha of SoundTap Core 0.1.0, the candidate for 1.0.

### Fixed

- Bluetooth audio works again: the image now includes the D-Bus policy that lets BlueALSA
  start as its own user.
- The ST20 retries a failed firewall update for its static Ethernet address.
- Installing a picked firmware file sends it to the speaker a second time; its progress now says
  it is installing, not uploading again.
- The prompt to hold a button on the speaker follows the speaker: it says the press is confirmed
  as soon as the speaker has seen it, and to try again when the time ran out.
- Wi-Fi setup and settings explain when a network requires PMF that the speaker cannot support.
- `GET /api/health` on a production image reports a hash of the loaded firewall ruleset
  and the LAN subnets it answers, so the filter can be checked without a shell.
- A network filter update that fails once is retried when the Wi-Fi lease renews.
- Clarified hardware test instructions for logs, network probes and playback.
- Spotify Connect status and the support bundle show whether the speaker's discovery is
  registered and the last discovery error code.
- A factory reset also removes the group leader's device id an older build saved.

## [app-v0.1.0-alpha.9] - 2026-11-29

- The SoundTap app that SoundTap Core 0.1.0-alpha.9 carries; what it changes is listed under
  that release.

## [os-v0.1.0-alpha.9] - 2026-11-29

The ninth alpha of SoundTap Core 0.1.0, the candidate for 1.0.

### Added

- **Paired API clients.** A client such as a test rig or a home hub pairs once with
  `POST /api/pair` and one press on the speaker. From then on its
  `X-SoundTap-Client-Token` confirms the requests that wait for a press, so release tests
  can run without someone at the speaker. The web UI keeps the press. Settings lists the
  paired apps with a Remove, and a factory reset or restore unpairs them all.

### Changed

- **You can leave the update screen** while a speaker updates and go on using the app and your
  other speakers. A notice above the player shows how far the update is; tap it to see the
  update screen again.
- **SoundTouch 20: the display shows something about a second sooner** after you plug it in.
- **SoundTouch 20: the display's animations are smooth**, at about 20 frames a second instead of
  about 5.
- **SoundTouch 20: no Wi-Fi symbol on the display.** The Wi-Fi lamp right above it already
  shows the connection.

### Fixed

- **A speaker that joins newly saved Wi-Fi keeps its other networks.** When new settings
  joined on their own, the known networks were never loaded afterwards, so a speaker whose
  new network went away stayed offline until soundtapd restarted.
- **A Wi-Fi scan no longer drops the SoundTouch 20 off the network.** A scan while
  joined made the speaker report beacon loss 8 s later and rejoin, about 6 s without a link.
- **SoundTouch 20 can join European Wi-Fi on channels 12 and 13.** A speaker marked
  `EU` requests the German regulatory domain, and speaker health warns when Linux
  leaves Wi-Fi on the world domain.
- Notification requests report an upstream error when the remote clip cannot be read.
- Browsing an empty DLNA folder returns an empty array.
- **A speaker that answers late once stays in the speaker list.** One missed answer used to hide
  it from the other speakers' lists, from multi-room and from the app for ten minutes.
- **A Wi-Fi network you forget stays forgotten.** The speaker used to keep it loaded until its
  next restart, and went back to it when the network it was on went away.
- **A speaker can no longer be told to follow itself by name.** Asked to follow its own
  `.local` name or its name at the router, it used to join its own group and sit silent.
- **A speaker that a follower has just joined no longer follows another speaker.** In the
  seconds before the follower's stream connected, the leader could be grouped under a third
  speaker, which chained the group or looped it.
- **The speaker's address in the app is current within a second of a network change.** After
  a switch to another Wi-Fi network it used to show the old network's address for up to 15 s.
- **A newly saved Wi-Fi network is what the speaker joins, also a hidden one.** With another
  saved network in range, the speaker used to go straight back to that one and drop the new
  choice without saying so. The new network is now tried on its own first; when it fails, the
  speaker goes back to the last network that worked and the app shows why.
- DLNA folder playback shows track progress and supports seeking when the media server supplies the duration.
- Support bundles redact locally administered MAC addresses along with router and Bluetooth addresses.
- The boot log reports mainline watchdog arming once.
- The boot log no longer asks owners to install an mDNS NSS module.
- Radio that stalls with nothing left in the read-ahead shows buffering instead of playing until audio flows again.
- TuneIn presets taken over from the stock software without a logo get the station's logo.
- The SoundTouch 300 shows its last known lip-sync delay after a restart instead of none until the bar reports it.
- **`/api/health` shows how often the boot loader started the speaker's last boot**, and warns
  when it took more than one try.
- **An update waits until the speaker has confirmed the update before it.** Right after an
  update, while the speaker still checks the new firmware, the previous firmware is the only one
  known to start; an update in that minute (on a SoundTouch 20, until its network card is set
  up) now says the speaker is still checking its last update instead of writing over it.
- **SoundTouch 20: an update whose network card never comes up goes back by itself.** After half
  an hour without it the speaker restarts, and after four such starts it returns to the firmware
  it ran before. A speaker that has confirmed its firmware is never restarted for this.
- **A speaker with a worn-out block in a spare copy of its first boot loader can be updated
  again.** That copy is skipped, as the speaker's processor skips it when it starts.
- **SoundTouch 300: confirming with the remote works when you press a little early.** A remote
  key held from just before the speaker asks now counts; before, it stored a preset instead.
  The page tells you to hold a key on the remote that is not volume.
- **SoundTouch 10, Wireless Link adapter and SoundTouch 300: the Wi-Fi radio runs with the
  speaker's own settings again**, the antenna and transmit power values Bose's software used for
  your region, instead of the radio chip's generic defaults.
- **Speakers in a group play closer together**: a speaker following another no longer plays a
  few hundredths of a second ahead of it.
- **On an iPhone, the app on your home screen reaches the bottom of the screen**: the speaker
  bar no longer stops short above it, and it no longer jumps when you open what is playing.
- **The USB stick takes a SoundTouch 10 back to Bose's software with Bose's own file** for that
  speaker, and a SoundTouch 300 with Bose's older 27.0.1 file.
- **SoundTouch 20: no more "Connecting…" flash after power-on.** While the speaker joins its
  Wi-Fi for the first time after power-on, which can take up to a minute on the SoundTouch 20,
  the display and the Wi-Fi lamp no longer say it is connecting. If it has not joined after a
  minute they say so as before. A speaker on a cable no longer shows "Ethernet" when it gets
  its first address after power-on.
- **No more pops in Spotify at a track change or skip** (heard on the SoundTouch 20): Spotify
  now gives way to the audio output the way radio already did.
- **A speaker saved for a protected network never joins an open network of the same name.**
- **SoundTouch 20: the Wi-Fi list shows new networks and WEP networks** while the speaker is
  connected, instead of the same list as when it joined.
- **You can forget the network a speaker fell back from**, and a speaker sent away by a
  network after joining moves on to another saved network instead of opening its setup network.
- **Wi-Fi stays fast after a reconnect**: power saving of the radio is switched off on every
  join.
- **A speaker joining a group keeps its volume**, and speakers that left a group long ago no
  longer show up in it.
- **The app answers faster on a busy speaker**, a volume outside 0-100 gets a clear error
  instead of being changed silently, and an oversized upload gets a clear "too large" error.
- A DLNA queue that plays to its end no longer counts a buffer underrun in speaker health.
- The production hardening notes say why the Bluetooth event watchers run as root.
- Tests that talk to a message bus or serve parallel clients no longer fail on a busy build host.
- Corrected ST300 ROM USB recovery guidance and the normal reboot cable warning.

### Security

- **Grouping speakers opens the music stream only to speakers on your own network**, and only
  once the speaker you added has said yes.
- **A factory reset also clears the speaker's logs, the name it gave your network and the radio
  streams it remembered**, so a speaker you pass on keeps nothing of your network in them.
- **A router that hands out an unusually wide address range no longer opens the speaker to the
  internet.**
- **An app version older than the latest security fix goes back on the speaker only with a
  button press on the speaker.** The Updates page no longer installs it on its own.
- **Another website can no longer start a request that waits for the button on the speaker**,
  and turning crash reports on now waits for that press too.
- **Notification clips are limited in size**, so a large one cannot use up the speaker's memory.
- **Bluetooth audio no longer runs with full system rights.**

### Known issues

- **A Wi-Fi scan briefly interrupts a joined SoundTouch 20.** Opening the Wi-Fi settings scans
  for networks, and each scan stops the speaker's network traffic for up to about 4 s (it was
  about 7 s). It stays joined.
- **A warm reboot on the Wireless Link adapter sometimes takes about 100 s longer.** The first
  start fails without a log and the speaker's watchdog starts it again. It then comes up
  normally on the same version, and `/api/health` shows a boot count warning. A fix is
  planned for after 1.0.

## [app-v0.1.0-alpha.8] - 2026-11-28

- The SoundTap app that SoundTap Core 0.1.0-alpha.8 carries; what it changes is listed under
  that release.

## [os-v0.1.0-alpha.8] - 2026-11-28

The eighth alpha of SoundTap Core 0.1.0.

### Added

- **SoundTouch 20: a new front display you can read across the room.** Large titles and one
  small line, small labels in a crisp pixel font, icons where words used to be, and one thing
  per screen. Radio takes turns between the station and the song playing now. After 30 seconds
  without a key only the title stays, dimmed; the standby clock moves a few pixels now and
  then, so nothing burns in.
- **SoundTouch 20: an empty bar right at power-on** that fills while the speaker starts and
  turns into the SoundTap note, with the name under it. While the speaker updates its network
  chip at the end of the first install, the display says hello in every language.

### Changed

- **Now playing fits on one phone screen**: the song's progress is a thin line along the
  bottom of the artwork, shuffle and repeat sit next to the play controls, and volume is the
  only slider left.
- **What's new in an update** on the Updates page reads as plain text, without the download
  steps meant for the release page.
- **SoundTouch 20: the Wi-Fi lamp stays dark** while the network chip is updated and while
  the speaker starts, instead of blinking.

### Fixed

- **A network you saved with a password can no longer be taken over by an open network of the
  same name**: the speaker only joins a network with the security you saved it with.
- **The setup network no longer opens while another saved network is in range**: when your
  network refuses the speaker, it tries your other saved networks first.
- **Saving a network again with other security takes**: the speaker uses what you saved last,
  not an older profile of the same name.
- **Speaker pages on a Mac open at once again** after the setup network was used: the speaker
  kept announcing its IPv6 address, and a Mac waited 5 seconds for it on every look-up.
- **The USB stick recovery never writes over the system the speaker starts from**, also when
  the speaker's boot settings were lost.
- **SoundTouch 20: holding a key combination shows its countdown steadily** instead of
  flashing between the countdown and the playing screen.
- **A Radio Browser preset whose name several stations share is taken over** on the first
  install, as JOE: the station from your speaker's country, and of several entries of that one
  station, the one listeners vote for most. Stations from different countries, or that cannot
  be told apart, still leave the preset empty.
- **SoundTouch 20: numbers everything it sends in order**, on your home network and on the
  setup network, so a router or phone no longer takes a new message for a repeat.
- **SoundTouch 20: stays on older WPA (TKIP) Wi-Fi after weeks of running.** After about 25 days
  a single Wi-Fi error could drop it off the network for a minute, and after such a drop it
  could refuse to join that network again for weeks.
- **SoundTouch 20: keeps moving to a stronger access point of your network after weeks of
  running**, instead of staying on a weak one.
- **SoundTouch 20: keeps sending on Wi-Fi when your network renews its encryption key** in the
  middle of a transfer, and a failed copy inside its network chip no longer stops it sending
  until a restart.
- **SoundTouch 20: a forged Wi-Fi frame nearby can no longer corrupt its network chip's memory**
  while it joins a WEP network.
- **Spotify no longer writes the recently played list at every song change and resume.**
  Spotify waits for the speaker at those moments, and the write could hold back the next
  song's first sound.
- **Your own radio stream's login stays out of the speaker's log**: a stream address with a
  user name and password, or a token in it, is logged without them, and the support bundle
  also catches such a token and a password that contains quotes.
- **A factory reset no longer brings back the recently played list or the favorite** when
  something was being played or looked up at the moment of the reset.
- **How the previous boot ended** (shown on the Debug page) is no longer lost when the speaker
  could not move all of its records at the first try.
- **Multiroom groups** survive a restart even when the speaker saved them at the moment the
  group service was rewriting them.
- **SoundTouch 300: the bar's audio mode, CEC mode and HDMI input button** are saved again
  after a save failed, instead of only after you change them.
- **Going back to the original software from the Updates page survives a power cut** at the
  moment the boot settings are rewritten: the speaker no longer comes back on boot settings
  from before the update.

## [app-v0.1.0-alpha.7] - 2026-11-27

- The SoundTap app that SoundTap Core 0.1.0-alpha.7 carries; what it changes is listed under
  that release.

## [os-v0.1.0-alpha.7] - 2026-11-27

The seventh alpha of SoundTap Core 0.1.0.

### Added

- **SoundTouch 20: joins open networks** (without a password), and an open network the
  original software had saved is taken over on the first install.
- **SoundTouch 20: joins older routers with WPA (TKIP)**, and WPA2 routers set to TKIP, as the
  original software did.
- **SoundTouch 20: joins WPA3 networks**, and networks that mix WPA2 and WPA3, with the same
  password as always. Where your router offers it, it also uses protected management frames, so
  nobody nearby can knock it off your Wi-Fi. The other speakers join networks that mix WPA2 and
  WPA3 as before, over WPA2; a WPA3-only network needs support their Wi-Fi chip's driver does not
  have yet.
- **Joins WEP networks**, on every speaker, as the original software did: pick _WEP_ as the
  security type, or pick the network from the list and type its WEP key. A WEP network the
  original software had saved is taken over on the first install.
- **The first install also keeps your Radio Browser presets** from the original software,
  not only your TuneIn ones. They appear shortly after the first start, once the speaker is
  online: SoundTap asks radio-browser.info for each station's stream, sending only the
  station's id. A station radio-browser.info no longer knows by that id is looked for by its
  name, first on TuneIn, then on radio-browser.info, and taken only when exactly one station
  has that name. A preset you set yourself in the meantime is never replaced, and the log says
  for each preset where it came from, or why it was not taken over.

### Fixed

- **The Settings page no longer fails to open** on a speaker that has no Bluetooth device
  paired.
- **The first install takes over every Wi-Fi network** the original software had saved, not
  only one. Before, it could pick a network that was no longer there, because the original
  software dated a network it joined at start-up in 2015; the speaker then never got online
  until you set the network again.
- **Mute in the app keeps your volume**: it mutes the speaker as the remote's mute key does,
  and unmuting brings back the volume you had, also after reloading the page or from another
  phone. Before, unmuting after a reload went to 25.
- **Music apps that control the speaker over UPnP/DLNA** see the real volume while it is
  muted, not 0.
- **A song title with an odd character from a Bluetooth phone** no longer stops the title
  from showing.
- **Leftover pieces of a save interrupted by a power cut are cleaned up** at start, so they
  cannot slowly fill the speaker's storage.
- **TuneIn browsing passes addresses on exactly as asked.**
- **SoundTouch 20: the setup network handles phones better.** The speaker's network chip now
  accepts what a phone sends it, keeps messages for a phone that has gone to sleep until it
  wakes, and sends messages for every phone at the slowest speed, so phones further away hear
  them too. Its announcements are no longer cut off by the next message, it answers phones that
  ask before they send, and it talks to each phone at a speed that phone accepts. A phone on it
  now gets an address.
- **SoundTouch 20: phones that save battery stay connected to the setup network**: its
  broadcasts now come exactly on time, when a sleeping phone wakes to listen for them.
- **SoundTouch 20: the setup network stays up while a phone is on it**, instead of closing
  after a few minutes to try your home network again, and closes again once the phone has left.
- **SoundTouch 20: the display counts down while you hold Preset 2 and Volume Down** (or
  Preset 1 and Volume Down for a reset), with the seconds left and a bar, and says "Setup mode
  on" when the setup network starts.
- **The log shows how the setup network is doing**: when it started broadcasting, which phones
  are on it, and each address request a phone makes, without a line every few seconds.
- **SoundTouch 20: the countdown also shows while the display shows the start-up or setup
  screen.**
- **SoundTouch 20: on networks that mix WPA and WPA2, apps find the speaker again.** The
  speaker now also receives such a network's broadcasts, which the AirPlay, Spotify and
  SoundTap apps use to find it.
- **A WPA3 network is no longer given up after a passing Wi-Fi hiccup.** When the Wi-Fi
  software failed to start once for an unrelated reason, the speaker stopped offering WPA3 and
  protected management frames until it was restarted.
- **Radio Browser presets from the original software are no longer given up at once** on a
  speaker that cannot reach Radio Browser right after the first install: the week SoundTap
  keeps trying now starts once the speaker knows the time.
- **A factory reset no longer brings back the original software's Radio Browser presets**
  when it came while SoundTap was still looking them up.
- **SoundTouch 20: a WEP network taken over from the original software joins** also when
  its router uses another of its four WEP keys than the first.
- **After an update the speaker notes more reliably that the new version started well.** One
  failed attempt used to leave it unnoted until the next restart, and enough restarts then
  rolled the update back; SoundTap now tries up to three times.
- **On a network that hands out no gateway**, or has no internet, the display and the Wi-Fi
  lamp now say connected instead of "Connecting" for ever.
- **SoundTouch 20 no longer drops off Wi-Fi when the router renews its key.**
- **SoundTouch 20: someone nearby can no longer make it accept old broadcasts from your
  network again** when the router sends its network key a second time.
- **SoundTouch 20: a short hold-up inside the speaker no longer garbles network data** passed
  between its network chip and its main processor.
- **SoundTouch 20: a phone that rejoins the setup network gets its answers at once**, also
  when it had gone to sleep on it before.
- **SoundTouch 20 with protected management frames: a fake "disconnect" no longer knocks it off
  your Wi-Fi** while it is busy sending.

## [app-v0.1.0-alpha.6] - 2026-11-27

- The SoundTap app that SoundTap Core 0.1.0-alpha.6 carries; what it changes is listed under
  that release.

## [os-v0.1.0-alpha.6] - 2026-11-27

The sixth alpha of SoundTap Core 0.1.0.

### Fixed

- **SoundTouch 20: the setup network appears** when you hold Preset 2 and Volume Down. Its
  network chip now sends the setup network's beacons itself.
- **SoundTouch 20: joins more routers**, among them networks that still offer older WPA
  next to WPA2 and networks that mix WPA2 and WPA3. When a join fails, the settings say
  whether the password was wrong or the network's security is not supported, instead of
  staying on "Connecting".
- **SoundTouch 20: the first install takes over your Wi-Fi** from the original software, also
  when the network chip needs a moment to answer.
- **SoundTouch 20: the display counts up while SoundTap installs** from the original software,
  instead of staying at 1%.
- **SoundTouch 20: a two-second press confirms**, as on the other speakers, instead of four
  seconds.
- **The first install keeps your name and radio presets even when the first start is cut
  short**: the takeover from the original software is only marked as done once everything is
  stored, and the log says what was found and why a preset was left out.
- **SoundTouch 20: Wi-Fi stays connected while idle**: routers that check an idle speaker no
  longer drop it, so AirPlay and the display stop flipping to "Connecting".
- **SoundTouch 20: finds your network among many**: in a street full of networks your own is never
  pushed out of the list, and the network list no longer breaks with very many networks around.
- **SoundTouch 20: steadier joins**: a router that resends a step of the handshake, or that
  restarts, is handled; a join that takes long is stopped cleanly instead of repeating.
- **SoundTouch 20: setup network**: a phone on the setup network keeps its place when others try to
  join.
- **With a network cable in, the settings show the wired connection**, not the setup network.
- **The install page finds your speaker**: it names each model's own setup address (the
  SoundTouch 20's included), waits long enough for the SoundTouch 20, and finds a speaker that
  moved to another address. In Safari and Firefox, which do not let a web page reach the
  speaker, it sends you straight to the download route.

## [app-v0.1.0-alpha.5] - 2026-11-26

- The SoundTap app that SoundTap Core 0.1.0-alpha.5 carries; what it changes is listed under
  that release.

## [os-v0.1.0-alpha.5] - 2026-11-26

The fifth alpha of SoundTap Core 0.1.0.

### Added

- **A Sound page for each speaker**: a Sound row at the top of the Speaker group opens the
  speaker's sound settings: bass and the stereo output, or on the SoundTouch 300 its tone,
  audio mode, TV settings, extra speakers and ADAPTiQ.
- **A launch screen**: the app opens on the SoundTap mark while it loads, in light and dark.

### Changed

- **SoundTouch 20: a calmer display while music plays**: no clock or status line, a bigger
  title on two lines, and the screen moves a pixel every minute against burn-in. The standby
  clock is drawn thinner, closer to the original.
- **Every speaker serves the same app**: settings no longer single out the speaker you
  opened the page on as "this speaker".

### Fixed

- **SoundTouch 20: steadier Wi-Fi while streaming**: its network chip no longer stops to write
  diagnostics, it connects to the strongest access point of your network rather than the one it
  heard most often, and leaving a network no longer restarts its Wi-Fi radio.
- **SoundTouch 20: a dark display in standby with the clock off**, instead of "Connecting…".
- **Wi-Fi comes back by itself** after its helper stopped or a setup network failed to open,
  instead of waiting for a restart or the setup buttons.
- **SoundTouch 300: SoundTap no longer restarts the bar by itself** when its sound processor
  stops answering. That restart could switch the TV on. If the bar stops responding, unplug
  it for a few seconds.
- **The menu marks the page you are on**, Settings and Media servers included.
- **Quieter logs**: a device on the network that is no media server, and Bluetooth's own
  messages, are logged once.

## [app-v0.1.0-alpha.4] - 2026-11-25

- The SoundTap app that SoundTap Core 0.1.0-alpha.4 carries; what it changes is listed under
  that release.

## [os-v0.1.0-alpha.4] - 2026-11-25

The fourth alpha of SoundTap Core 0.1.0.

### Added

- **An update says how far it is**: the update page shows the percentage while the speaker
  downloads and writes the update, whenever the speaker can tell (`updateProgress` on
  `GET /api/version`), and no number when it cannot.
- **Media servers show what is on them**: under each server, the names of its top-level
  folders, such as Music and Audiobooks.
- **Recently played**: the ⋯ of an entry, or a long press, opens a sheet to play it, put it on
  a preset or remove it from the list. The tiles on the start page show their service.
- **A firmware install names the bootloader copies it rewrote**, in its answer and on the
  Updates page, so it is clear whether the SPL and U-Boot were replaced.
- **`/api/health` reports the SPL and U-Boot on NAND** by SHA-256 (`boot.bootloader`), so the
  boot chain can be checked on a speaker without SSH.
- **An install from Bose's software keeps the SoundTouch 20's clock settings**: on or off,
  12 or 24 hours and the time zone, so the standby clock shows at once without opening the
  settings first.
- **Previews for more SoundTouch models**: the SoundTouch 20 and 30 Series III, the
  SoundTouch 30 Series I/II, the Portable, the SA-5 and the SoundTouch adapter. They are worked
  out from Bose's software alone and have never run on hardware, their recovery included. They
  install only from the release's preview package (`SoundTap-Core-X.Y.Z-preview.stu`), which the
  installers fetch after an extra confirmation. The Lifestyle 600/650 module is refused.

### Changed

- **Forget one Bluetooth device at a time**: each paired phone or tablet on the Bluetooth page
  has its own Forget, after a button press on the speaker (`POST /api/bluetooth/forget`).
  Forget all devices is gone from the page. The speaker checks that the device is still paired
  before it asks for the press, so a list that went stale no longer sends you to the speaker
  for nothing.
- **One card on the Updates page**: a newer SoundTap Core is the card when one is out, since it
  carries the app; otherwise the app's card.
- **Wi-Fi settings in three steps**: what the speaker is connected to and the networks it
  remembers, a page that finds the networks nearby (search again from the top bar), and a
  sheet for the chosen network's password. A hidden network is typed in under Other network.
- **First setup in two steps**: name the speaker, then pick your Wi-Fi from a list of the
  networks nearby; the language can be changed at the top. **An update follows through on a
  page of its own**, step by step, until the speaker is back on the new version. Settings marks
  a speaker with an update waiting, and a stereo pair shows which side each speaker plays.
- **The speaker page's settings as designed**: Connection and maintenance in one group, the
  alarm picks a preset (a Spotify playlist too, named with its service), the support bundle
  has its own section, and the red row reads Clear presets and settings.
- **Your own builds without a key**: upload any `.stu` on the Updates page under _Upload a
  file_, signed or not, and press a button on the speaker to install it; this works on every
  speaker. A signature now only lets an update install without you. _Your own signing key_
  is gone from _For developers_: a key set earlier is no longer used, and the next install
  removes it.
- **Updating starts after one confirmation**: a release the speaker fetches itself installs
  without a button press on the speaker, alpha or release, an older version too: _Update now_,
  _Update_ on a newer app or SoundTap Core and choosing a release.
  _Update_ first asks once, as the Bose app does (it takes a few
  minutes and the speaker restarts), then start. After a SoundTap Core update the speaker
  restarts into it by itself, never after a failed install; the update page follows it away
  and back, and on the SoundTouch 300 says the last step can take a while.
- **Every upload needs a press**: a file you upload on the Updates page (your own build, Bose's
  update file, or a release with its `.sig`) waits for one button press on the speaker. A `.sig`
  is still checked, and one that does not match is refused. Before, anyone on the network could
  send a release's `.sig` with another file and wipe the speaker's fallback slot.
  Development builds signed for the bench install on production speakers too, after the press.
- **One favorite**: the presets page shows the six presets and one favorite. Press and hold a
  station to keep it as your favorite; a new one takes its place. Favorites saved earlier stay
  on the speaker and in a backup; the page shows the first.
- **Play from a link** is in the TuneIn search: under the results, for a station TuneIn does
  not list. Its page folds away what to check when a stream does not play. The TuneIn page
  itself no longer has a row for it.
- **The search as designed**: its own bar with the title and a way back, the field under it.
- **Media servers step by step**: a list of the servers on your network; a server opens on its
  own page, and each folder opens deeper, with Back to go up. Starting a track no longer shows
  a message.
- **Spotify**: more room around a playlist's cover, and its play button is black with a white
  glyph.
- **TuneIn in its own colours**: its logo in soft teal on navy. The speaker bar at the bottom
  stands off the page with a line and a soft shadow.
- **The USB stick at power-on needs no signature and also takes Bose's own update file**:
  `Update.stu` alone, without `Update.stu.sig`; holding the keys is the permission. A SoundTap
  package puts SoundTap back; Bose's file for the model goes back to Bose, its bootloader
  included. No install from a stick has run on any model yet.
- **Multiroom sends lossless FLAC between speakers instead of raw PCM**, roughly half to two
  thirds of the data, so a SoundTouch 20 leading a group has far less to push through its
  network chip, where followers dropped out. **Update every SoundTap speaker to this Core
  before grouping them:** a speaker on an older Core can still lead a group but stays silent
  when it follows an updated one.
- **Settings, laid out again as Stockholm's**: straight rows in titled groups (Speakers,
  Household and This app; on a speaker Sound, Speaker, Connection and Maintenance), a chevron on
  every row that opens a page, and switches and sliders that apply at once; the name and the
  alarm keep their own Save. Media servers moved to the menu, your own station to the TuneIn
  search, and firmware upload and crash reports under For developers. The MQTT
  port, TLS and discovery prefix wait behind More options. The stereo/mono switch shows only
  on the SoundTouch 10, as on stock. The colour scheme follows the system; the AUX name and the
  appearance setting are gone. Every group has a grey bar with its title, rows are white with
  line icons, and a speaker's page opens with its drawing large, its name, model and version,
  as in the installer.
- **Now playing shows the artwork large** at the top of the page; on a short screen it is
  small, and on a phone on its side it is left out, so the controls and the volume stay in
  view.

### Removed

- **No brightness setting for the standby clock** (SoundTouch 20): like stock's, the clock
  does not dim, and walks against burn-in instead. A brightness an older page sends is
  ignored.
- **The weather and the date on the SoundTouch 20's standby clock**, with the town search
  (`GET /api/geocode`) and the `city`, `lat`, `lon` and `weatherOn` display settings: the
  clock shows the time alone, as stock's, which keeps the least of the OLED lit, and the
  speaker no longer contacts Open-Meteo. The clock keeps the browser's timezone.
- **Backup and restore in the web UI**; `GET /api/backup` and `POST /api/restore` remain.

### Fixed

- **The favorite is one favorite**: saving a favorite keeps that one alone, and removing it
  leaves the list empty. Favorites an earlier build saved behind the first, which could not be
  seen or removed, go with the next change.
- **The bass no longer swells and fades while the volume changes** on the SoundTouch 10 and
  20: their codec now gets its level as stock sends it, a gain word and a decibel word,
  instead of one 48-bit number.
- **No more pop on a SoundTouch 20 leading a multiroom group**: the stream server and the radio
  decoder run below the sound card's feed, which ran dry for a moment.
- **The package report lists the SoundTouch 300** among the models a Core package installs on;
  it takes the Wireless Link's modules and was left out.
- **The SoundTouch 20 holds its Wi-Fi uploads back instead of dropping them on the network
  chip**: when the chip's transmit buffers are full, frames wait on the speaker, the chip
  has one buffer more and tries a frame on air seven times instead of five. A multiroom
  leader lost about one TCP segment in ten this way, and followers dropped out. `/api/health`
  shows the chip's transmit counters as `bco`.
- The Wireless Link drew as a SoundTouch 10 where its model came as its short name.

## [app-v0.1.0-alpha.3] - 2026-11-23

- The SoundTap app that SoundTap Core 0.1.0-alpha.3 carries; what it fixes is listed under
  that release.

## [os-v0.1.0-alpha.3] - 2026-11-23

The third alpha of SoundTap Core 0.1.0.

### Security

- **The MQTT bridge's websocket transport** masks its frames with a cryptographic random key
  (gorilla/websocket, GO-2026-6278).

### Fixed

- **The bootloader no longer stores board values it cannot read**, which on some speakers
  filled its settings with unreadable data.
- **Turning the volume on a SoundTouch 20 right after starting a preset** no longer makes the
  sound drop out for a moment, heard as a pop.
- **Spotify Connect starts once the speaker is on the network**, instead of failing once at
  every start-up and trying again.

## [app-v0.1.0-alpha.2] - 2026-11-23

- The SoundTap app that SoundTap Core 0.1.0-alpha.2 carries; what it fixes is listed under
  that release.

## [os-v0.1.0-alpha.2] - 2026-11-23

The second alpha of SoundTap Core 0.1.0. Install it over 0.1.0-alpha.1: on some speakers that
version could not confirm its own boot and would have gone back to the previous version after
a few restarts.

### Fixed

- **A new version stays on the speaker.** SoundTap's bootloader can leave a value of several lines in
  its settings; the player could not read them then, so it never confirmed the new version and
  the speaker would have returned to the previous one after four restarts or power cuts.
- **A restart in the first minute of a new version** no longer counts as proof that it works:
  the speaker still goes back to the previous version if the new one keeps failing.
- **A package that is not the one its signature names** no longer leaves its system in the
  other slot when the install refuses it.

## [app-v0.1.0-alpha.1] - 2026-11-23

- The SoundTap app that SoundTap Core 0.1.0-alpha.1 carries; what it brings is listed under
  that release.

## [os-v0.1.0-alpha.1] - 2026-11-23

The first public alpha of SoundTap Core 0.1.0, with app 0.1.0-alpha.1: a prerelease, signed
like a release but published before the hardware tests of 0.1.0 have passed on every model.

### Added

- **A complete system for the speaker.** SoundTap's own bootloader, mainline Linux 6.12 and one
  player, `soundtapd`, replace Bose's software on the SoundTouch 10, the SoundTouch 20
  (Series I), the SoundTouch Wireless Link adapter and the SoundTouch 300. One universal
  package installs on all of them; the SoundTouch 20 and 30 of other series install it as a
  preview.
- **Installing from Bose's software without a cable.** The installer finds every speaker on
  the network that still runs Bose's software and installs the ones you pick, from one
  command in Terminal or PowerShell or from the browser by IP address. Uploading the package
  over the setup network and a USB stick are the fallbacks. Your stock Wi-Fi profile is
  carried over when it can be read.
- **The speaker's own web page**, at `http://soundtap.local`, that works like an app on any
  phone, tablet or computer: start page, presets, now playing, settings, light and dark
  themes, and 25 languages.
- **Internet radio** from TuneIn and your own stream URLs, with the song and album art read
  from the station's stream. A station keeps playing from its last known streams when TuneIn
  does not answer.
- **Spotify Connect**, and browsing your playlists, albums and liked songs from the speaker's
  page.
- **AirPlay 2**: play from iPhone, iPad and Mac, group with HomePods, add the speaker to the
  Apple Home app.
- **Multiroom** through Snapcast: group speakers with a volume per room, let any speaker
  lead, and add any Snapcast client. Two speakers of any model can be a stereo pair that
  acts as one speaker.
- **Six presets** on the speaker's buttons and the remote of the SoundTouch 10 and 20: a
  station, a Spotify playlist or something from your media server.
- **Your own music**: browse a NAS or media server over UPnP/DLNA, or push music from apps
  such as BubbleUPnP and VLC.
- **MQTT** for home automation: power, volume, presets, play/pause and what is playing, with
  discovery so compatible hubs find the speaker by themselves.
- **The SoundTouch 20's display**: now playing, and a standby clock with the weather for a
  town you pick.
- **The SoundTouch 300 soundbar**: radio, Spotify, the TV and HDMI inputs, volume and mute
  from the page, the bar's buttons and its remote; the TV input can be shared with a group.
- **Bluetooth** on the models that have it (the eight newest pairings are kept, as on stock),
  and AUX on the SoundTouch 10 and 20.
- **Sleep timer, alarm, recently played and announcements.**
- **Safe updates.** Core and app update from the speaker's Updates page into the slot that is
  not running, and the speaker keeps a new version only after it has started cleanly; a
  failed start falls back to the previous one. Every package is signed, and a speaker refuses
  one without a valid signature.
- **Recovery with a USB stick**: a signed package on a stick, and Volume Down + Preset 4
  (SoundTouch 10 and 20) or both buttons (Wireless Link) at power-on.
- **The way back to Bose**: upload Bose's own update file on the Updates page and confirm with
  a press on the speaker.
- **Your own builds**: set your own signing key on the Updates page and install builds you
  signed yourself.
- **A support archive** under _Settings_, redacted, for bug reports.

### Security

- No SoundTap account, cloud service or tracking. The speaker contacts only what it needs:
  your network's time servers first, public time services, the music services you use, and
  GitHub for updates, and it asks GitHub nothing before its clock is set.
- Changes that matter need a button held on the speaker itself: a reboot, a factory reset,
  Wi-Fi changes, a restore, installing a package file by hand (the way back to Bose
  included), setting a signing key and debug access. Installing the latest release with the
  Update button needs no press. A web page on the internet cannot drive the speaker through
  your browser.
- Production images have no SSH, no root login, a read-only root filesystem and an inbound
  filter; the player and the media services run as their own users, and only a small helper
  that writes the flash and reboots runs as root. Development images built with the alpha
  profile still accept a root login without a password and belong only on a network you
  trust; releases and alphas such as this one are production images.
- The setup access point is open only while it is needed and answers only the speaker's own
  subnets.
