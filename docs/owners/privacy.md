# Privacy

This page covers the SoundTap app for Android and iOS and the web UI your speaker serves. The
short version: SoundTap has no account, no analytics, no ads and no server of its own. The app
talks to the speakers on your home network; nothing about you or how you use it is collected.

## What the app does

- **Finds your speakers** on the local network (mDNS), which is why it asks for the
  local-network permission. It sends your speakers what you ask of them: play, volume,
  presets, settings.
- **Keeps a few preferences on your phone**: the speaker it last used and the language. They
  stay on the phone and are removed with the app.
- **Shows artwork** that the speaker or the music service names, loaded straight from that
  service (for example TuneIn's or Spotify's image servers).
- **Installs SoundTap on a stock speaker**, when you choose to: it then reads the list of
  releases from GitHub (`api.github.com`, `raw.githubusercontent.com`) and downloads the
  update file from there.

## What it does not do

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
