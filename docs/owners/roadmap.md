# Road to 1.0

> [!NOTE]
> This is the pre-1.0 tracking page. It is removed after the 1.0.0 release; from then on the
> [changelog](../../CHANGELOG.md) says what each release brings.

SoundTap is on the 0.1.0 alpha series; the first stable release will be 1.0.0 ([ADR 0140](../decisions/0140-one-soundtap-release.md)). This page lists what
stands between today's alpha and a first release a stranger can install on their own speaker. A
design choice is closed by an ADR, not by this page.

## Where SoundTap stands

Status on 2026-12-06. The newest release is 0.1.0-alpha.18, published on 2026-12-06 as SoundTap
Core and app by `release-all.yml`, after the owner approved its rollout. It covers all four
models: the ST10, the ST20, the ST300 and the Wireless Link. Since alpha.15 every speaker has the
same bootloader, as Bose's own firmware does: one SPL and one U-Boot, which tell the models apart
by the chip package.

`main` also carries the ST300's processor recovery for the next release: SoundTap keeps answering
the soundbar's health checks while it is busy or restarting, and restarts the bar at most once an
hour when it gave the module up anyway. It passed on an ST300 with a development build of the same
code on 2026-12-06; it is not in alpha.18, so the ST300 gets a short recheck on the next release.

The package also carries previews for other SoundTouch models, worked out from Bose's software
and never run on hardware ([ADR 0133](../decisions/0133-more-soundtouch-models-from-stock.md));
a preview becomes a supported model once an owner has run its hardware checklist. Per-model
results are in [compatibility](compatibility.md) and the
[install records](../hardware/install-records.md).

## Done

- **Release route.** `build.yml` builds `main` on the public repository, and 0.1.0-alpha.1 up
  to 0.1.0-alpha.18 were published from it. alpha.16 (2026-12-05) and alpha.18 (2026-12-06) went
  through `release-all.yml` in one run: production build, CVE check, install gates for all four
  models, signed drafts, the owner's approval of the `rollout` environment, then publication with
  the first-install feeds.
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
  On 2026-12-06 the Wireless Link passed the bootloader checks of the current chain: memory
  tests (2 x 10 minutes, no failures), 20 cold and 20 warm confirmed boots, and 5 out of 5 starts
  over ROM USB that read the boot partition back intact. The ST10 passed 10 install and reboot
  cycles and 20 warm reboots on alpha.17, whose boot and install code alpha.18 keeps.
- **Going back to Bose by USB stick** on the ST10: on 2026-12-04 a development build of alpha.13
  with the environment allow-list fix took it back to stock Bose software (volume down + preset 4
  at power-on). Before that fix the stick failed on the ST10 with `-27`. The ST20 took the
  SoundTap file and Bose's file from a stick on 2026-12-14 (owner, alpha.32).
- **Backing up over USB** with `soundtap-recovery`, also for a speaker that does not start
  ([guide](usb-backup.md)). Proven on the Wireless Link: backup of all 13 partitions, verify,
  boot-chain repair, `.stu` install and rescue (2026-12-03, 2026-12-04); by the owner's decision of
  2026-12-02 that counts for the ST10, ST20 (BUSY pad held) and ST300.
- **Bluetooth pairing, clearing pairings and the pairing window, custom radio, song names and
  media-server queues** were rerun on the alpha.13 code, and again on the Wireless Link on
  alpha.18 (2026-12-06): pairing in the window selects Bluetooth, a connection alone takes
  nothing over, clearing pairings during a stream ends it; a custom radio link and song names
  play; a media-server queue of five tracks played in order without an underrun. What each
  release fixes is in the [changelog](../../CHANGELOG.md).
- **Radio through a 5 s network stall** on the Wireless Link on alpha.18 (2026-12-06): both 5 s
  drops were bridged by the read-ahead without an underrun, and after a 30 s drop the stream came
  back by itself 11 s after the network did.
- **Error paths of the services** on the Wireless Link (2026-12-06, alpha.17 code that alpha.18
  keeps): soundtapd runs as its own user without spare capabilities, the media services come back
  after a crash with a growing delay, and a failing SSH start, a failing Bluetooth reconnect and a
  crashed `bluetoothd` are logged and recovered.
- **Confirm without internet** on the Wireless Link on alpha.18 (2026-12-06): with the router's
  uplink cut, an update installed, its first boot confirmed after 88 s as it does online, and it
  stayed on the new slot for five minutes and through a further reboot, without a rollback.
- **Support bundle privacy** on the ST10, ST20 and Wireless Link on alpha.17 (2026-12-06): the
  bundle showed none of the speakers' serial numbers or MAC addresses, nor test values written to
  the log in every form. alpha.18 keeps the bundle code.
- **Waking up muted** on the ST10, ST20 and Wireless Link on alpha.17 (2026-12-06): a speaker that
  is muted stays muted at its level when it is switched on or a source is chosen. alpha.18 keeps
  the wake code.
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
- [ ] **Buttons and IR.** Keypad, LEDs, the ST20's panel (including its standby clock at the
      dimmer level of alpha.18), IR remotes, the ST300's remote hold, and chords held during an
      install.
- [ ] **First install and the way back, on the candidate.** First install from Bose's software
      using the [install scripts](install.md#3-install-automatically), with presets kept.
      Also test the USB stick back to Bose and rollback after unconfirmed boots on the
      release candidate. The stick passed on the ST20 (2026-12-14, alpha.32) and the ST10
      (2026-12-04, a development build; a rerun on the current U-Boot is planned); the ST300
      has no stick run yet, and the Wireless Link has no stick route (it recovers over ROM USB).
- [ ] **Multiroom and radio on the newest code.** Leader and follower, leaving and regrouping,
      and a leader whose server restarts, between two speakers on alpha.18: alpha.18 changed how
      a leader takes in a new follower, so the two-speaker runs on alpha.17 do not count. The
      Wireless Link's own refusals passed on alpha.18. Radio through a 5 s network stall on the
      ST10, ST20 and ST300; it passed on the Wireless Link.
- [ ] **Support bundle privacy on the ST300.** It passed on the other three models.
- [ ] **Smoke test on the candidate** on the ST20 and the ST300: install, reboot, play and health,
      and the same release candidate installed unchanged on all four. It passed on the Wireless
      Link on alpha.18 and on the ST10 on alpha.17.
- [ ] **The automated release flow.** `release-all.yml` builds the candidate from `main`, checks
      it, signs the drafts and publishes them after the owner's `rollout` approval
      ([RELEASING.md](../../RELEASING.md)); alpha.16 and alpha.18 went this way. Still
      open: the 1.0.0 release itself has not run.
- [x] **A last pass over the OS packages' known CVEs** (`make os-cves`) on the candidate. Release
      all runs it on every candidate's SBOM and refuses on an open CVE scoring 7.0 or more, or one
      without a score, so the 1.0 candidate gets it automatically. alpha.18 had none.

Wi-Fi checks (joins, the setup network, taking over Wi-Fi from Bose's software) are not rerun
for 1.0 by the owner's decision; their earlier results stay in the install records.

## Wanted before the first release

- [x] First install from Bose software older than 27.0.6. Recorded on 2026-11-14 with a
      development build from before 0.1.0-alpha.1: the Wireless Link from 20.0.6 and the ST10
      from 22.0.3 ([install records](../hardware/install-records.md)); the owner counts these
      for the first release. The ST20 and the ST300 have only been installed from 27.0.6. The
      installers check no Bose version; [versions.json](../installer/versions.json) and the
      [install guide](install.md) name the oldest recorded install per model.
- [ ] Tests that fail by timing under load, on the CI runner as well as the machines tried
      so far.
- [ ] Multiroom sync ([ADR 0013](../decisions/0013-multiroom-through-snapcast.md)) checked by ear
      and by recording: followers within about 20 ms of the leader.
- [ ] An optional login for the web page and the API: off unless the owner turns it on, and
      offered during setup.

## After the first release

- [ ] A Home Assistant integration (`soundtap`, through HACS) with a full media player, so a
      speaker needs neither DLNA nor MQTT in Home Assistant. Optional: both keep working.
- [ ] A Sendspin player, so Music Assistant plays to SoundTap speakers in sync.
- [ ] An Android app that finds the speakers and installs SoundTap from the phone.

- [ ] PR CI under 15 minutes, and a cold `build.yml` under an hour on a GitHub-hosted runner.
      CI takes 6 to 13 minutes per push to `main` and `build.yml` 29 to 82 minutes with its
      caches. A cold run there, and the weekly reproducibility check
      ([ADR 0011](../decisions/0011-one-buildroot-pipeline.md)), are still to see.
