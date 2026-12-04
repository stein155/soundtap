# Road to 1.0

> [!NOTE]
> This is the pre-1.0 tracking page. It is removed after the 0.1.0 release; from then on the
> [changelog](../../CHANGELOG.md) says what each release brings.

SoundTap starts again at 0.1.0 ([ADR 0035](../decisions/0035-releases.md)). This page lists what
stands between today's alpha and a first release a stranger can install on their own speaker. A
design choice is closed by an ADR, not by this page.

## Where SoundTap stands

Status on 2026-12-04. The newest release is 0.1.0-alpha.15, published on 2026-12-03 as SoundTap
Core and app. It is the candidate for 1.0 and covers all four models: the ST10, the
ST20, the ST300 and the Wireless Link. alpha.15 gives every speaker the same
bootloader, as Bose's own firmware does: one SPL and one U-Boot, which tell the models apart by
the chip package.

The package also carries previews for other SoundTouch models, worked out from Bose's software
and never run on hardware ([ADR 0133](../decisions/0133-more-soundtouch-models-from-stock.md));
a preview becomes a supported model once an owner has run its hardware checklist. Per-model
results are in [compatibility](compatibility.md) and the
[install records](../hardware/install-records.md).

## Done

- **Release route.** `build.yml` builds `main` on the public repository and `release.yml`
  published 0.1.0-alpha.1 up to 0.1.0-alpha.15 from it.
- **Signed updates.** Published Core packages and app binaries are signed; a speaker that fetches
  a release updates after one confirmation in the app, and every upload waits for the press on
  the speaker ([ADR 0048](../decisions/0048-signed-updates.md)).
- **No SSH in production.** Release images carry no SSH server and no root login; support goes
  through the support bundle in the web UI ([ADR 0119](../decisions/0119-no-ssh-in-production.md)).
- **Security audit** of a production image, against the
  [threat model](../decisions/0113-threat-model.md), and a dependency audit for Go and npm on
  every pull request. Changes that matter wait for a key held on the speaker, or on the remote
  for the SoundTouch 300 ([ADR 0055](../decisions/0055-household-token-and-windows.md)).
- **Public home.** The repository is public under GPL-3.0 at
  [stein155/soundtap](https://github.com/stein155/soundtap).
- **One bootloader for every speaker**, installed and rebooted ten times on the ST10, ST20 and
  ST300 in a development build; the Wireless Link installed it and passed ten reboots and a
  memory test on the final development build, and its boot chain was read back and restored over USB.
- **Going back to Bose by USB stick** on the ST10: on 2026-12-03 a development build with the
  alpha.14 environment fix took it back to stock Bose software 27.0.6 (volume down + preset 4 at
  power-on). Before that fix the stick failed on the ST10 with `-27`.
- **Backing up over USB** with `soundtap-recovery`, also for a speaker that does not start
  ([guide](usb-backup.md)).
- **Bluetooth pairing, clearing pairings and the pairing window, custom radio, song names and
  media-server queues** were rerun on the alpha.13 code in the last days; what each release
  fixes is in the [changelog](../../CHANGELOG.md). Still open: AirPlay 2 from an iPhone,
  Spotify's artist context, Liked Songs and discovery, multiroom on the newest code, and radio
  through a short network stall (see below).
- **Audio details:** the ST20 amplifier pop at a multiroom follower's start is gone, and AUX in
  has about 0.19 s of delay, accepted for the first release.
- **IR remote** on the ST10 (2026-09-23) and the ST20 (2026-10-10).
- **Owner docs, API stability tooling** ([ADR 0108](../decisions/0108-http-api-compatibility-for-1-0.md))
  and provenance checks for every blob in the image.

## Blocks the first release

- [ ] **Real-phone checks.** Bluetooth from a phone (volume from the phone, reconnecting, two
      phones) and AirPlay 2 from an iPhone (pause, time bar, title, Apple Home) on each model
      that has them. So far Bluetooth ran with a Pi standing in for the phone, plus one iPhone
      on the ST300.
- [ ] **Listening and soak test.** Long playback by ear on every model, including switching
      between sources without pops and multiroom in step by ear.
- [ ] **Buttons and IR.** Keypad, LEDs, the ST20's panel, IR remotes, the ST300's remote
      hold, and chords held during an install.
- [ ] **First install and the way back, from alpha.15.** First install from Bose's software
      using the [install scripts](install.md#3-install-automatically), with presets kept.
      Also test the USB stick back to Bose and rollback after unconfirmed boots on the
      release candidate. The stick is proven on the ST10 only; on the Wireless Link,
      the ST20 and the ST300 it has not been run since the fix.
- [ ] **Multiroom and radio on the newest code.** Leader and follower, leaving and regrouping,
      a leader whose server restarts, and radio through a 5 s network stall (it failed on the
      ST20 and ST300 before alpha.15's read-ahead fix and has not been rerun).
- [ ] **Support bundle privacy.** The support bundle must not reveal the speaker's MAC address;
      it did on earlier builds, so it is checked again on the candidate.
- [ ] **Smoke test on the candidate.** Install, reboot, play and health on each of the four
      models, and the same release candidate installed unchanged on all four.
- [ ] **The automated release flow.** One `build.yml` candidate from `main` published by
      `release.yml` as `os-v0.1.0` and `app-v0.1.0` ([RELEASING.md](../../RELEASING.md)), signed
      by `sign.yml` after the maintainer's bench speakers took it. The alphas ran this route; the
      release itself has not.
- [ ] **A last pass over the OS packages' known CVEs** (`make os-cves`) on the candidate.

Wi-Fi checks (joins, the setup network, taking over Wi-Fi from Bose's software) are not rerun
for 1.0 by the owner's decision; their earlier results stay in the install records.

## Wanted before the first release

- [ ] First install from Bose software older than 27.0.6. The installers' minimums stay the
      oldest recorded install per model ([versions.json](../installer/versions.json)).
- [ ] Tests that fail by timing under load, on the CI runner as well as the machines tried
      so far.
- [ ] Multiroom sync ([ADR 0013](../decisions/0013-multiroom-through-snapcast.md)) checked by ear
      and by recording: followers within about 20 ms of the leader.

## After the first release

- [ ] PR CI under 15 minutes, and a cold `build.yml` under an hour on a GitHub-hosted runner.
      CI takes 6 to 13 minutes per push to `main` and `build.yml` 29 to 82 minutes with its
      caches. A cold run there, and the weekly reproducibility check
      ([ADR 0011](../decisions/0011-one-buildroot-pipeline.md)), are still to see.
