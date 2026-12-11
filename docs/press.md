<!--
SPDX-License-Identifier: GPL-3.0-only
SPDX-FileCopyrightText: 2026 SoundTap contributors
-->

# Press and media

SoundTap is new, open software for Bose SoundTouch speakers. In May 2026 Bose switched off the
SoundTouch cloud and stopped updating the speakers. SoundTap replaces the speaker's software
with its own: a current Linux, its own bootloader and its own app, with no Bose software, no
cloud and no account. It is free and open source under GPL-3.0.

## In one sentence

> SoundTap gives an abandoned Bose SoundTouch speaker a second life: new, open software that runs
> on the speaker itself, keeps its presets and buttons, and adds AirPlay 2, Apple Home and
> multiroom with any Snapcast player, without a cloud or an extra box.

## Facts

| | |
| --- | --- |
| What it is | Replacement firmware for Bose SoundTouch speakers: Linux 6.12, its own bootloader, signed A/B updates |
| Supported models | SoundTouch 10, SoundTouch 20, SoundTouch 300 and the Wireless Link adapter; [previews](owners/compatibility.md#previews) for other models |
| Status | Alpha. The newest release is 0.1.0-alpha.19 (8 December 2026); 1.0 follows the checks on the [road to 1.0](owners/roadmap.md) |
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
- **It adds what SoundTouch never had.** AirPlay 2 on the SoundTouch 20 too, Apple Home,
  multiroom with any Snapcast player, Home Assistant through its SoundTap integration, MQTT
  for other hubs, and music from a NAS.

## Please get these right

- SoundTap is an independent project, not affiliated with or endorsed by Bose. Bose and
  SoundTouch are trademarks of Bose Corporation.
- SoundTap **replaces** the Bose firmware; it is not a patch or an add-on to it.
- AirPlay 2 is only **new** on the SoundTouch 20. The SoundTouch 10, 300 and Wireless Link had it
  from Bose; SoundTap keeps it.
- Bose ended the cloud and the updates; the speakers were not switched off.
- Spotify Connect needs Spotify Premium.
- SoundTap is still alpha. Installing it is a choice the owner makes, and the way back to Bose
  is documented for every supported model.

## Images and logo

Free to use with a credit to SoundTap.

- Logo: [logo.svg](assets/logo.svg)
- Social preview, 1280 × 640: [social-preview.png](assets/social-preview.png)
- Hero, the app between a SoundTouch 10 and a SoundTouch 300:
  [light](assets/hero-light.png), [dark](assets/hero-dark.png)
- Features: [light](assets/features-light.png), [dark](assets/features-dark.png)
- Five app screens: [light](assets/screens.png), [dark](assets/screens-dark.png)
- The four supported speakers: [light](assets/speakers-light.png), [dark](assets/speakers-dark.png)

## Contact

Start a discussion on [GitHub](https://github.com/stein155/soundtap/discussions) or write to
[@stein155](https://github.com/stein155).
