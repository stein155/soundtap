<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="docs/assets/hero-dark.png">
    <img src="docs/assets/hero-light.png" alt="SoundTap. SoundTouch, the way it should have been. New software for the Bose speaker you already own. AirPlay 2, Apple Home and multiroom with anything, with no cloud, no account and no extra box. The SoundTap app on a laptop, a tablet and a phone, between two speakers.">
  </picture>
</p>

<p align="center">
  <a href="https://stein155.github.io/soundtap/installer/"><picture><source media="(prefers-color-scheme: dark)" srcset="docs/assets/install-button-dark.svg"><img src="docs/assets/install-button-light.svg" alt="Install SoundTap" width="248" height="54"></picture></a>&emsp;
  <a href="https://play.google.com/store/apps/details?id=app.soundtap"><img src="docs/assets/google-play.svg" alt="Get it on Google Play" width="182" height="54"></a>&emsp;
  <a href="https://apps.microsoft.com/detail/9p9xnv4phv3n"><img src="docs/assets/microsoft-store.svg" alt="Get it from Microsoft" width="198" height="54"></a>
</p>

<p align="center">
  <a href="docs/owners/install.md">Install guide</a> ·
  <a href="docs/owners/faq.md">FAQ</a> ·
  <a href="docs/owners/compatibility.md">Supported models</a> ·
  <a href="CONTRIBUTING.md">Contribute</a>
</p>

<br>

<p align="center">
  <b>SoundTap is open-source firmware for Bose SoundTouch speakers.</b>
  Bose switched off the SoundTouch cloud in May 2026. SoundTap runs on the speaker itself,
  so you can keep playing music without a cloud service or an account.
  <a href="docs/owners/compatibility.md">Check your model</a> before installing.
</p>

<table>
  <tr>
    <td valign="top" width="33%"><img src="docs/assets/readme/plays.svg" alt="" width="307"><br><b>It plays again</b><br>Presets, internet radio, Spotify Connect and the music on your NAS.</td>
    <td valign="top" width="33%"><img src="docs/assets/readme/together.svg" alt="" width="307"><br><b>It plays together</b><br>Your SoundTap speakers in sync, each at its own volume.</td>
    <td valign="top" width="33%"><img src="docs/assets/readme/more.svg" alt="" width="307"><br><b>It does more</b><br>AirPlay 2, Apple Home and Home Assistant.</td>
  </tr>
</table>

[Try the app in your browser](https://stein155.github.io/soundtap/demo/), with a demo speaker, or see
[what works on which model](docs/owners/features.md).

## Click your speaker

<table>
  <tr>
    <td align="center" valign="top" width="25%"><a href="https://stein155.github.io/soundtap/installer/?model=st10"><img src="docs/assets/readme/st10.svg" alt="" width="227"><br><b>SoundTouch 10</b></a><br>🟢 Tested on hardware</td>
    <td align="center" valign="top" width="25%"><a href="https://stein155.github.io/soundtap/installer/?model=st20"><img src="docs/assets/readme/st20.svg" alt="" width="227"><br><b>SoundTouch 20 Series I and II</b></a><br>🟢 Tested on hardware</td>
    <td align="center" valign="top" width="25%"><a href="https://stein155.github.io/soundtap/installer/?model=st20-3"><img src="docs/assets/readme/st20.svg" alt="" width="227"><br><b>SoundTouch 20 Series III</b></a><br>🟡 Not tested yet</td>
    <td align="center" valign="top" width="25%"><a href="https://stein155.github.io/soundtap/installer/?model=st30"><img src="docs/assets/readme/st30.svg" alt="" width="227"><br><b>SoundTouch 30</b></a><br>🟡 Not tested yet</td>
  </tr>
  <tr>
    <td align="center" valign="top" width="25%"><a href="https://stein155.github.io/soundtap/installer/?model=portable"><img src="docs/assets/readme/portable.svg" alt="" width="227"><br><b>SoundTouch Portable</b></a><br>🟠 Preview, not validated</td>
    <td align="center" valign="top" width="25%"><a href="https://stein155.github.io/soundtap/installer/?model=st300"><img src="docs/assets/readme/st300.svg" alt="" width="227"><br><b>SoundTouch 300</b></a><br>🟢 Tested on hardware</td>
    <td align="center" valign="top" width="25%"><a href="https://stein155.github.io/soundtap/installer/?model=wla"><img src="docs/assets/readme/wla.svg" alt="" width="227"><br><b>Wireless Link adapter</b></a><br>🟢 Tested on hardware</td>
    <td align="center" valign="top" width="25%"><a href="https://stein155.github.io/soundtap/installer/?model=sa5"><img src="docs/assets/readme/sa5.svg" alt="" width="227"><br><b>SoundTouch SA-5</b></a><br>🟠 Preview, not validated</td>
  </tr>
</table>

On a speaker that is not tested yet, SoundTap stays only once you say that sound and network
work. A preview has a package of its own. What that means for you, with every series and adapter,
is under [supported models](docs/owners/compatibility.md).

## Install in three steps

There is nothing to install on your phone. The speaker itself serves the whole SoundTap app
at **http://soundtap.local**. Open it in any browser on your phone, tablet or computer.

The optional [Android app on Google Play](https://play.google.com/store/apps/details?id=app.soundtap)
is the easiest way to install SoundTap on your speaker and can control it too. The
[free web installer](https://stein155.github.io/soundtap/installer/) does the
same job from any phone or computer.

<table>
  <tr>
    <td valign="top" width="33%"><b>1. Open the Android app or the web installer</b><br>Use the same Wi-Fi as the speaker.</td>
    <td valign="top" width="33%"><b>2. Pick your speaker</b><br>Follow the steps for your model.</td>
    <td valign="top" width="33%"><b>3. Open soundtap.local</b><br>That's it. Updates come from there too.</td>
  </tr>
</table>

The [install guide](docs/owners/install.md) has every route in detail and the way back to
Bose's software.

### Desktop app

SoundTap for macOS, Windows and Linux finds your SoundTap speakers by itself. On Windows the
easiest way is [SoundTap for SoundTouch in the Microsoft Store](https://apps.microsoft.com/detail/9p9xnv4phv3n). Every
[release](https://github.com/stein155/soundtap/releases) also has the desktop app as a direct
download: the `.dmg`, the `-setup.exe`, or the `.AppImage` and `.deb`. The direct downloads are
not signed yet, so the first start asks once: on macOS open it, then choose **Open Anyway** under
System Settings › Privacy & Security; on Windows choose **More info › Run anyway**.

> [!WARNING]
> SoundTap is **alpha** software. Its web page has no login: anyone on your network can control
> the speaker. Use it on a network you trust.

SoundTap is free. Donations through [GitHub Sponsors](https://github.com/sponsors/stein155) keep SoundTap and its apps developing. An iOS app is planned; whether and when it reaches the App Store depends on sponsors.

## For developers

One Go program on mainline Linux, with its own bootloader and signed A/B updates. Start with
the [technical design](docs/contributors/design.md); setup, checks and pull requests are in
[CONTRIBUTING.md](CONTRIBUTING.md).

Every speaker has an HTTP API, with a reference you can try it from at
**http://soundtap.local/docs** (also under Settings › Integrations). What you can build on is in
[API stability](docs/owners/api-stability.md).

## Thanks and legal

SoundTap stands on [Linux](https://kernel.org), [U-Boot](https://u-boot.org),
[Buildroot](https://buildroot.org), [librespot](https://github.com/librespot-org/librespot),
[shairport-sync](https://github.com/mikebrady/shairport-sync),
[Snapcast](https://github.com/badaix/snapcast), [BlueALSA](https://github.com/arkq/bluez-alsa)
and [Avahi](https://avahi.org), and owes a lot to everyone in the SoundTouch community who
documented these speakers after the cloud went dark.

SoundTap's own code is licensed under the [GNU GPL v3.0](LICENSE); bundled open-source
components keep their own licenses, listed in [NOTICE.md](NOTICE.md). SoundTap is an
independent project, **not affiliated with, endorsed by or sponsored by Bose Corporation**.
*Bose* and *SoundTouch* are trademarks of Bose Corporation, used only to identify the speakers
SoundTap runs on. Installing alternative firmware is at your own risk.

<sub>Google Play and the Google Play logo are trademarks of Google LLC. Microsoft and the Microsoft Store logo are trademarks of the Microsoft group of companies.</sub>
