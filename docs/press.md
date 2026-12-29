<!--
SPDX-License-Identifier: GPL-3.0-only
SPDX-FileCopyrightText: 2026 SoundTap contributors
-->

# Press and media

SoundTap is open-source firmware for Bose SoundTouch speakers. In May 2026 Bose switched off the
SoundTouch cloud and stopped updating the speakers. SoundTap replaces the speaker's software
with its own: a current Linux, its own bootloader and its own app, with no Bose software, no
cloud and no account. It is free and open source under GPL-3.0.

## In one sentence

> SoundTap gives an abandoned Bose SoundTouch speaker a second life: open-source firmware that runs
> on the speaker itself, keeps its presets and buttons, and adds AirPlay 2, Apple Home and
> multiroom between SoundTap speakers, without a cloud or an extra box.

## Facts

| | |
| --- | --- |
| What it is | Replacement firmware for Bose SoundTouch speakers: Linux 6.12, its own bootloader, signed A/B updates |
| Models | Bose SoundTouch speakers and adapters. See [compatibility](owners/compatibility.md). |
| Status | Released: 1.0.0 is the first stable release. The newest release is on [GitHub](https://github.com/stein155/soundtap/releases) |
| Price and licence | Free, GPL-3.0, no account |
| Started | July 2026 |
| Source | [github.com/stein155/soundtap](https://github.com/stein155/soundtap) |
| Way back | Every supported model can go back to Bose's own software ([install guide](owners/install.md#6-going-back-to-bose)) |

## What sets it apart

- **It replaces the whole system.** Other projects keep Bose's software on the speaker and
  stand in for the cloud. SoundTap replaces the software itself, so the speaker gets security
  updates again ([why a whole new system](owners/faq.md#why-a-whole-new-system)).
- **It runs on the speaker.** No server, phone or computer has to stay on: each speaker serves
  its own app at `soundtap.local`.
- **Music around the house.** AirPlay 2, Apple Home, multiroom between SoundTap speakers with
  Snapcast players playing along, Home Assistant through its SoundTap integration, MQTT for
  other hubs, and music from a NAS. What works on which model is on [one page](owners/features.md).

## Please get these right

- SoundTap is an independent project, not affiliated with or endorsed by Bose. Bose and
  SoundTouch are trademarks of Bose Corporation.
- SoundTap **replaces** the Bose firmware; it is not a patch or an add-on to it.
- Most models had AirPlay 1 from Bose. SoundTap includes AirPlay 2. The SoundTouch 20 Series I
  and II had no AirPlay 2 from Bose; with SoundTap they have AirPlay 2 and Apple Home.
- Bose ended the cloud and the updates; the speakers were not switched off.
- Spotify Connect needs Spotify Premium.
- SoundTap is tested on hardware on four models; the others it installs on are not tested yet
  or a preview ([compatibility](owners/compatibility.md)). The way back to Bose is documented for
  every supported model.

## Images and logo

Free to use with a credit to SoundTap.

- Logo: [logo.svg](assets/logo.svg)
- Social preview, 1280 × 640: [social-preview.png](assets/social-preview.png)
- Hero, the app on a laptop, a tablet and a phone between two speakers:
  [light](assets/hero-light.png), [dark](assets/hero-dark.png)
- Features: [light](assets/features-light.png), [dark](assets/features-dark.png)
- Five app screens: [light](assets/screens.png), [dark](assets/screens-dark.png)
- The four supported speakers: [light](assets/speakers-light.png), [dark](assets/speakers-dark.png)

## Contact

Start a discussion on [GitHub](https://github.com/stein155/soundtap/discussions) or write to
[@stein155](https://github.com/stein155).
