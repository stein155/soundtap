# Privacy

This page covers the SoundTap app for Android, the SoundTap desktop app for macOS, Windows
(also from the Microsoft Store) and Linux, and the web UI your speaker serves. It also covers
the planned app for iPhone and iPad, which is not in the App Store.
The short version: SoundTap has no account, no analytics, no ads and no server of its own. The
apps talk to the speakers on your home network; nothing about you or how you use them is
collected.

## What the Android app does

- **Finds your speakers** on the local network (mDNS), which is why it asks for the
  local-network permission. It sends your speakers what you ask of them: play, volume,
  presets, settings.
- **Keeps a few preferences on your phone**: the speaker it last used and the language. They
  stay on the phone and are removed with the app.
- **Keeps what a home screen widget shows**, if you place one: the speaker you chose for it,
  that speaker's presets and what it last played, with their pictures. The widget asks that
  speaker again about every half hour, also while the app is closed. This too stays on the
  phone and is removed with the app.
- **Shows artwork** that the speaker or the music service names, loaded straight from that
  service (for example TuneIn's or Spotify's image servers).
- **Searches podcasts**, when you type in the podcast search: what you type and your country go
  to Apple's public podcast search (`itunes.apple.com`), without an account.
- **Installs SoundTap on a stock speaker**, when you choose to: it then reads the list of
  releases from GitHub (`api.github.com`, `raw.githubusercontent.com`) and downloads the
  update file from there.

If the app for iPhone and iPad reaches the App Store, it will do the same, with one difference in
its widgets: they keep what every speaker plays and has on its presets, as iOS does not tell the
app which speaker a widget is for, and they ask only when you tap one or leave the app.

## What the desktop app does

- **Finds your speakers** on the local network (mDNS) and opens the first one that answers,
  or an address you type in. It talks to speakers only at addresses on your local network
  (`.local` names and private addresses), and sends them what you ask of them.
- **Remembers the speaker it last used**, together with the language, the rooms as it last saw
  them and whether you dismissed a tip. These stay on the computer.
- **Shows artwork** the same way as the Android app, loaded straight from the music service.
- **Searches podcasts** the same way as the Android app.
- **Adds a stock speaker** through one of your SoundTap speakers, when you choose Add speaker:
  that speaker runs the install and downloads the update itself. The desktop app does not
  contact GitHub.

## What the apps do not do

- No account, sign-in or registration.
- No analytics, crash reporting service, advertising or tracking.
- No data sold or shared with anyone.

## The speaker itself

What a speaker running SoundTap contacts on its own (radio, Spotify, the clock, update checks)
is listed in the FAQ under
[Does it phone home?](faq.md#does-it-phone-home). Crash reports are off unless you turn them
on, and even then nothing is sent without you: you read and send the report yourself.

## Questions

Open an issue on [GitHub](https://github.com/stein155/soundtap/issues).
