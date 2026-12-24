# 0146. Untested models install from the ordinary package, on trial until their owner approves

Status: accepted — 2026-12-24

## Context

The SoundTouch 20 Series III (`spotty3`), the SoundTouch 30 Series III (`mojo3`) and the
SoundTouch 30 Series I/II (`mojo`) were previews ([ADR 0133](0133-more-soundtouch-models-from-stock.md)):
worked out from Bose's software, with a package of their own. Nobody on the project owns one, so
no hardware record will come from the project itself. The three run on the modules of the
SoundTouch 10 and 20, with the same kernels.

What was missing is protection for the first owner. A boot counted as good after a minute with
an answering API ([ADR 0010](0010-ab-slots-boot-confirm-rollback.md)), whatever the sound or the network did,
and nothing tested the way back to Bose's software on every build.

## Decision

These three boards are **untested**: `untested` in `os/models.json`, where the other boards of
ADR 0133 stay `preview`. The ordinary package installs on them. Three things take the place of
the separate package.

**The owner is told and asked.** Every installer, the app and the speaker's own list of Bose
speakers offer an untested model with the words that SoundTap was not tested on it yet, and ask
once more before they start. `/api/info` and `/api/settings` report `untested`, and the settings
page says so.

**A simulator test per board holds up the release.** For each untested board the build runs the
package: the install onto simulated NAND, by the soundtapd of the same build, the same install cut off by a power loss, our
U-Boot starting the installed kernel, and U-Boot going back to the other slot after four boots
nobody confirmed. A build in which one of them fails gives no release candidate. The other slot
holds a stand-in there, since no Bose file is in the repository
([ADR 0049](0049-no-stock-bytes.md)). A pass says that the boot chain does what it should. It says nothing about
sound, radio, display or the board itself.

**SoundTap is on trial until its owner approves it.** On an untested board, a boot that is on
trial (`flash.OnTrial`) is confirmed only when ADR 0010's checks pass and its owner said, in the
app or the web UI, that sound and network work.

- The approval is kept on the speaker and holds for later updates, which confirm as on any other
  model: it is about the speaker, not about the version. A factory reset keeps it and no settings
  backup carries it.
- Approving needs no key held on the speaker ([ADR 0055](0055-household-token-and-windows.md)):
  nobody has tested the keys of these boards, and on every other model the same confirmation
  comes by itself after a minute.
- The owner can say that it does not work. That is a restart into other software, so it waits for
  a key held on the speaker as `POST /api/reboot` does. The speaker then goes back at once. With
  keys that do not work the limits below remain, and the power cuts.
- It goes back by itself when nobody answered within 24 hours of power-on, and when it had no
  network address in the first hour after it. Without an address nobody can answer. A restart of
  soundtapd does not start the clock again.
- Going back is U-Boot's own fallback, the one the simulator tests: soundtapd sets the count in
  the environment to the limit and restarts, and U-Boot starts the slot that booted before. After
  a first install that is Bose's software.
  Where U-Boot does not count starts, nothing goes back by itself, and `/api/trial/back` says so.
- Power cuts count as before: the fifth start after four without approval goes back too.
- Until the approval no update installs (`boot_unconfirmed`), so the other slot stays whole.

The trial is for untested boards only. On a preview board the way back is not in the simulator
test, and sending a working speaker there after 24 hours could break it.

Alternatives that lost:
- Leaving them previews: their owners do not find them, so no record ever comes.
- Calling them supported on the strength of the simulator: it has no sound, radio or display.
- Restarting for want of a network on every model: ADR 0031 forbids it on a confirmed boot, and
  that stays so.

## Consequences

- ADR 0133's preview package and feed stay for the Portable, the SA-5 and the adapters. The feeds
  move the device ids 0x0924, 0x093B and 0x093C to `updates/soundtouch`, with the first release
  whose installer takes them and not before: an older package refuses these boards.
- The installer page and scripts are published from `main` and can be ahead of the newest
  release. The scripts and the speaker's own list start an untested model only when that
  release's feed lists its device id, and the page compares the release with `after` in
  `versions.json`. `feed_check.py` holds a feed to the split of the release it names.
- `untested` comes off a board only with its hardware record, as `preview` does.
- Do not mark a board `untested` that the simulator test does not cover, and do not infer from a
  pass that the board works.
- The SoundTouch 30 Series I/II has the SoundTouch 20's network processor (BCO), and the first
  start puts SoundTap's app on it. Going back changes the main processor only: Bose's software then
  has to put its own app back. It does so on a SoundTouch 20 ([ADR 0130](0130-usb-stick-recovery.md)),
  after a return through Bose's package; after U-Boot's fallback, or on a SoundTouch 30, nobody has
  seen it. The owner has to set up Wi-Fi again there. The Series III has no such processor.
- A speaker that gets no network address in the first hour after a start on trial goes back: after
  a first install to Bose's software, also when only the router was off. An outage after it had an
  address in that boot does not send it back.

## Code

- `os/models.json`, `os/support/models_gen.py`: the mark.
- `app/cmd/soundtapd/`: the trial and its limits; `app/internal/web/`: `/api/trial`.
- `os/installer/module/installer.c`: which boards the ordinary package takes.
- `os/tests/boot/`: the simulator test.
