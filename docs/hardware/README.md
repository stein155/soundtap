# Hardware

What is known about each speaker, what a release must prove on it, and how a board comes back.
[The contract](../../CONTRIBUTING.md#the-contract) says what may be done to a speaker; these pages hold the facts.

## Per model

| Model | Codename | Page |
| --- | --- | --- |
| SoundTouch 10 | `rhino` / sm2 | [st10](st10/README.md) |
| SoundTouch 20 | `spotty` / scm | [st20](st20/README.md) |
| Wireless Link adapter | `binky` / sm2 | [wla](wla/README.md) |
| SoundTouch 300 | `ginger` / sm2 | [st300](st300/README.md) |

Untested: the ordinary package installs on them, from what the stock packages show; nothing has been
seen on one ([ADR 0146](../decisions/0146-untested-models-in-the-ordinary-package.md)).

| Model | Codename | Page |
| --- | --- | --- |
| SoundTouch 30 Series I/II | `mojo` / scm | the ST20's board: [st20](st20/README.md) |
| SoundTouch 20/30 Series III | `spotty3`, `mojo3` (stock `spotty`, `mojo`) / sm2 | the ST10's module: [Series III tree](../../os/board/common/dts/ti/omap/am335x-soundtap-st20-iii.dts) |

Previews: a package of their own installs on them, and nothing has been seen on one either
([ADR 0133](../decisions/0133-more-soundtouch-models-from-stock.md)).

| Model | Codename | Page |
| --- | --- | --- |
| SoundTouch Portable | `taigan` / scm | [portable](portable/README.md) |
| SoundTouch SA-5 | `burns` / sm2 | [sa5](sa5/README.md) |
| Lifestyle 600/650 module | `bardeen` / sm2 | [ls650](ls650/README.md) |
| SoundTouch adapter (SA-4, Stereo JC, Wave, CineMate, Lifestyle, VideoWave) | `lisa` / scm, `lisa2` / sm2 | [lisa](lisa/README.md) |

What SoundTap does on each model is on [what works on which model](../owners/features.md).

## Board facts

|                         | SoundTouch 10 | SoundTouch 20 Series I and II | Wireless Link | SoundTouch 300                          |
| ----------------------- | ------------- | ----------------------------- | ------------- | --------------------------------------- |
| Board / variant         | `rhino_sm2`   | `spotty_scm`                  | `binky`       | `ginger`                                |
| CPUs                    | one (AM335x)  | two: AM335x + BCO front CPU   | one (AM335x)  | two: AM335x module + soundbar processor |
| LAN reaches SoundTap on | `:80`         | `:80` (own BCO app, ADR 0001) | `:80`         | `:80`                                   |

The untested and preview boards, as SoundTap runs them:

| Model | Variant | Runs as | Recovery gesture | Page |
| --- | --- | --- | --- | --- |
| SoundTouch 30 Series I/II | `mojo` / scm | ST20 | Volume Down + Preset 4 (SoundTap's U-Boot) | [st20](st20/README.md) |
| SoundTouch 20 Series III | `spotty3` / sm2 | ST10, with the panel and the rear Ethernet port | Volume Down + Preset 4 | [hardware](README.md) |
| SoundTouch 30 Series III | `mojo3` / sm2 | as the ST20 Series III | Volume Down + Preset 4 | [hardware](README.md) |
| SoundTouch Portable | `taigan` / scm | ST20, with its battery on `/api/health` | Volume Down + Preset 4 | [portable](portable/README.md) |
| SoundTouch SA-5 | `burns` / sm2 | ST10, with its amplifier controller and Ethernet | its one button at power-on (SoundTap's U-Boot) | [sa5](sa5/README.md) |
| Lifestyle 600/650 module | `bardeen` / sm2 | nothing: refused, not a preview (the code carries the ST300's tree for it) | none, and none in stock either: the installers and the STU installer refuse it | [ls650](ls650/README.md) |
| SoundTouch adapter: SA-4, Stereo JC, Wave, CineMate, Lifestyle 135, 235, 525 and 535 and VideoWave (on a Lifestyle the installers offer the scm adapter only) | `lisa` / scm, `lisa2` / sm2 | ST20 (scm) or ST10 (sm2) board, master of the Bose link to the host | its one button at power-on (SoundTap's U-Boot) | [lisa](lisa/README.md) |

| Firmware                                  | Role                                                                                       |
| ----------------------------------------- | ------------------------------------------------------------------------------------------ |
| Stock Bose ST10                           | First-install source and recovery target; SoundTap replaces its boot chain                 |
| Stock Bose ST20 (BCO `3.x-3_8_0-9423_ER`) | Starting point. SoundTap installs its own BCO app image (ADR 0031); BFL and BSL stay stock |
| SoundTap                                  | One universal STU for every supported model                                                |
| SoundTap, older release                   | Update forward                                                                             |

## Across models

- [What we tested](tested.md): the release tests, with a tick per speaker for each one that
  passed.
- [Hardware test](hardware-test.md): what a release candidate must prove on each model, and the
  open rows.
- [Install records](install-records.md): what has run on which speaker during install and restore,
  and the developer recovery tools.
- [Stock MPU clock](stock-mpu-clock.md): the clock and reboot path of Bose's own firmware, which
  SoundTap's SPL follows.
- [Co-processor facts](coprocessor-facts.md): what stock's own binaries say about the SA-5
  amplifier controller, the Portable's battery and the adapter's host link, and the tests that
  pin it.
- [ST30 and Series III: stock's own values](st30-stock-values.md): where Bose's settings differ from
  the SoundTouch 20's, what SoundTap takes over and what is still open.
- [ST30 sync-out clock](st30-sync-out.md): the clock Bose runs on the SoundTouch 30 alone, and
  what SoundTap does about it. Unproven on hardware.
- [Infrared contract](st10/remote-control.md#the-infrared-contract): receive only, for the ST10
  and the ST20.
