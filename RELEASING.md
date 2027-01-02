# Releasing

SoundTap ships one release from `os/VERSION`, titled `SoundTap X.Y.Z` and tagged
`vX.Y.Z`. Its `SoundTap-X.Y.Z.stu` and preview package contain the whole system;
there is no separate app release. The first stable release will be `1.0.0`.
Raise the version in a PR before releasing. An `X.Y.Z-alpha.N` version is a GitHub
prerelease published before hardware approval ([Alphas](#alphas)).

## Changelog

[`CHANGELOG.md`](CHANGELOG.md) tells owners what changed, in Keep a Changelog style. Every tag,
gets its own section, written for owners rather than copied from commit
subjects. Changes collect under `## [Unreleased]` as they merge; the PR that raises
`os/VERSION` moves the ones that ship into a section headed by the tag and the
release date:

```md
## [v0.1.0] - 2026-12-01
```

An alpha's tag gets its own section the same way (`## [v0.1.0-alpha.1] - 2026-11-23`).
`tools/release/changelog.py check <tag>` refuses a tag without that section, without a date
or without a `- ` entry. `dry-run.sh` runs it for the candidate's `vX.Y.Z` on the commit it
checks, and `release.yml` runs it before it creates the draft.
That section is the release notes' *What changed*, word for word (`tools/release/notes.py`):
no commit subjects go into the notes.

The release publishes only a commit on which CI (`build-stu.yml`) passed on `main`
([ADR 0140](docs/decisions/0140-one-soundtap-release.md)).

## Route to public

A release goes out only when the maintainer says so, every time. Before that it travels one route:

1. **CI on `main`.** Every push to `main` runs CI (`build-stu.yml`) and, unless it changes
   only docs or a release's hardware reports, Build (`build.yml`): the checks, the image, the install gate on every model and the boot test of the untested boards.
   No speaker is touched ([ADR 0117](docs/decisions/0117-no-automated-speaker-install.md)). A
   red run on `main` is a bug to fix before anything moves on.
2. **Short tests of what changed.** From 1.0.1 on, no release has a soak, an overnight run or any
   other test that keeps a speaker occupied for hours, and none is a release condition. The
   production candidate (step 1 of [Steps](#steps)) gets the short tests of what changed since the
   release before it, as the [release checklist](docs/hardware/hardware-test.md#release-checklist-per-model)'s
   carry rule says, one speaker at a time and never while the maintainer uses that speaker: a test
   waits until the speaker is free. Memory is read within those tests, `memory.availableBytes` in
   `GET /api/health` in standby before the install and twice after the tests, and judged by the
   checklist's memory row against the release before on the same model (the `memory-short` check
   of each hardware report, which only passes).

   **Soak (1.0.0 only).** The production candidate of 1.0.0 ran for **12 hours** on the maintainer's
   bench speakers: ST10, ST20, ST300 and WLA (the `soak-12h` check of each 1.0.0 hardware report),
   without a restart or a failed check. A fix for a serious bug in that time makes a new candidate
   and starts the soak again. One condition came with the 12 hours, and it was a row of the
   [release checklist](docs/hardware/hardware-test.md#release-checklist-per-model), which
   `release_approval.py` reads before `sign.yml` signs, so a release that skipped it was refused:
   this row was never `n/a` or left untested. **Memory holds:** each
   speaker's available memory (`memory.availableBytes` in `GET /api/health`) is read every 5
   minutes. Judged are the readings taken in standby from hour 1 to hour 12: at least 120 of
   them, at least 65 of those in hours 6 to 12, and at least 10 in each of hours 1 to 2 and 11
   to 12. Memory passes when all three hold:
   - the least-squares line through the readings of hours 6 to 12 falls by at most 1 MiB over
     those hours;
   - the median of hours 11 to 12 is at most 4 MiB below the median of hours 1 to 2;
   - the median of hours 11 to 12 is at least 36 MiB.

   Otherwise, or with too few readings, memory has not passed for that speaker. The soak is not
   extended: the cell stays open and the release waits for a decision, which the maintainer alone
   takes after seeing the figures. Too few readings, less than 36 MiB in hours 11 to 12, a restart
   or a failed check fail the speaker's `soak-12h`, which is never accepted (1.0.0 alone carries
   the soak of the candidate before it, as [Hardware approval](#hardware-approval) says). For 1.0.0 only, the
   maintainer may accept a measured result outside the first two limits: the cell then reads
   `accepted for 1.0.0, <date>: <reason with the build and the three figures>. Risk: <risk>`.
   It is no pass: the limits stay as they are, the approval lists the cell as `ACCEPTED` with its
   figures, and [what we tested](docs/hardware/tested.md) gives that speaker no tick for the row.
   A one-time step that levels off is no leak, which is why the slope is taken over the second
   half only; what this rule cannot show is a leak slower than about 0.3 MiB an hour, a leak or
   step that starts in the last hours, the nightly work when it falls outside the 12 hours, or
   what weeks of standby or playback do to memory. 1.0.0's checklist cell gave the hours run and the
   three figures in this form, which `release_approval.py` reads: `fall 0.75 MiB in hours 6 to
   12, 0.7 MiB below hours 1 to 2, 45.1 MiB free in hours 11 to 12`. A pass whose figures broke a
   limit was refused. From 1.0.1 on, that row is the memory row of the short tests.
3. **Dry run.** `tools/release/dry-run.sh` runs the pre-publish checks on the candidate
   (see [Dry run](#dry-run)). It publishes nothing.
4. **Public.** With the [release criteria](#release-criteria) met, the maintainer gives the OK
   and steps 4 to 8 of [Steps](#steps) publish it: signed as a draft, installed on the maintainer's bench speakers through the
   signed upload route, then published, with its update feeds.

Approval is needed to start the tests (for 1.0.0: the soak), to sign, and to publish; each is a
separate yes.

## Dry run

```sh
# in a checkout of the candidate's commit
tools/release/dry-run.sh SoundTap-X.Y.Z.stu <commit> SoundTap-X.Y.Z.cdx.json SoundTap-X.Y.Z.stu.sig
```

It checks the version and the tag's [CHANGELOG section](#changelog), runs `stu_check.py accept` on the package, checks the
hardware reports in this checkout's `releases/vX.Y.Z` with `release_approval.py`, as `sign.yml` does before it signs (a release needs them and its [release checklist](docs/hardware/hardware-test.md#release-checklist-per-model); an alpha's reports are checked when there, its checklist is not), runs `os_cves.py` on the
SBOM, verifies the `.sig` against `release.PublicKey` (its statement: kind `core`, profile `production`, this version and digest) and writes the static
update feed into a temporary directory to check it. It never reads the private key and never
contacts GitHub. With the rescue bundle's five files beside the package (the draft's
`SoundTap-X.Y.Z-recovery-*`, step 4) it checks them as `sign.yml` does, with
`tools/release/recovery_bundle.py check`. Without them, an SBOM, a `.sig` or a release's `releases/vX.Y.Z` (check out `main` once the reports PR is merged, or copy the reports there), or while the commit's `release.ReservePublicKey`
is still the empty placeholder, it says which step is incomplete and exits 3: a skipped step
is not a pass. The `.sig` is the release's own, which `sign.yml` puts on the draft (step 5);
run the dry run again with it before publishing.

## Release criteria

All of these hold on the commit that is released:

- no open issue labelled `P0` (bricks a speaker, loses data or settings, or a security hole)
  or `P1` (a main feature broken on a model);
- every CI and Build run on `main` green during the tests, and CI green on the
  released commit (its `vuln` job runs `govulncheck` on soundtapd and
  `npm audit --omit=dev --audit-level=high` for the UI, `make vuln`);
- the security audit closed;
- `BUILDROOT_COMMIT` in the `Makefile` is the newest point release of its Buildroot LTS
  branch, and `make os-cves SBOM=SoundTap-X.Y.Z.cdx.json` on the candidate's SBOM passes:
  no open CVE scoring 7.0 or more, or not scored yet, in an OS package. That includes the
  host packages whose output ships (SPL/U-Boot and the BCO app); shipped packages without a
  CPE, and those whose CPE NVD does not know, are listed as not checked, and an empty or
  partial SBOM fails. NVD gives a CVE its CPEs only once it has analysed it, so the check also
  looks each package up by name: a CVE NVD has not analysed yet counts by the score its CNA gave,
  or as not scored, and a match that is about another product is cleared with a reason like any
  other. The kernel's unanalysed CVEs, thousands of them, are only counted; they are judged by
  the kernel CNA's fix releases. It asks NVD over the network. A CVE that does not apply to us
  goes into the package's `<PKG>_IGNORE_CVES` in `os/ignore-cves.mk`, one per line, with its
  reason in a form `os/support/ignore_cves.py` checks (the file's header lists them);
- the version is real: `os/VERSION` raised in a PR to a
  number never released before, `X.Y.Z` or for an alpha `X.Y.Z-alpha.N`. The build writes
  `os/VERSION` into the image (`os/board/image/post-build.sh`) and `sign.sh` into the `.sig`;
  `dry-run.sh` fails on a malformed version or an existing `v<version>` tag;
- `CHANGELOG.md` has the release's dated section ([Changelog](#changelog));
- the memory row of the release checklist passed ([Route to public](#route-to-public), step 2):
  per model, the short tests' standby readings (for 1.0.0: memory held over the 12-hour soak by all
  three figures);
- `release.ReservePublicKey` holds the reserve key's public half, not the empty placeholder
  (see [Release keys](#release-keys));
- the contributor contract in `CONTRIBUTING.md` names no maintainer speaker, host, network
  or private permission, and `os/tests/docs/test_public_tree.py` passes on it.

The first public release is cut from a new public repository that starts from one commit; the
development history stays private. Releases are built by GitHub Actions: Build, CI
(`build-stu.yml`) and Release runs on GitHub-hosted `ubuntu-24.04` runners
([ADR 0011](docs/decisions/0011-one-buildroot-pipeline.md)). Fork PRs use read-only
permissions and no secrets. Development builds run the same entry points
(`tools/ci/run-build.sh`) on any Linux machine with Docker.

## Steps

Before step 1, once the web UI is final for this release, refresh the README screenshots
from it, in the PR that raises the version or one after it: `make screenshots` builds the web
UI from the checkout (`make web`), serves it with a fake speaker, photographs it in a pinned
Chromium ([`docs/tools/`](docs/tools/)) and rewrites the hero, features, screens, speakers and
social-preview images in `docs/assets/`. Next to them it writes `docs/assets/screenshots.source`, a hash
of the git trees of `app/frontend` and `docs/tools` they were made from, the frontend's unit tests
(`*.test.ts(x)` under `app/frontend/src`, `app/frontend/src/__tests__/` and `app/frontend/src/test/`) left out; it refuses uncommitted changes under
either, tests aside. Look at the images, then commit `docs/assets`. Both `release.yml` and
`dry-run.sh` refuse a commit whose `app/frontend` or `docs/tools` differs from that record
(`tools/release/screenshots.py check`), so a UI fix during the tests needs `make screenshots`
again. The check proves which UI the images come from, not that they look right.

1. On `main`, run **Build** (`build.yml`) with `profile=production`. It builds SoundTap (`make os`)
   (kernel, root filesystem, and the one SPL and U-Boot for every model) and packages it with `make stu`, which
   also builds the preview package `SoundTap-X.Y.Z-preview.stu`: the same payloads with
   the preview build of the installer, the only package a preview model installs from
   ([ADR 0133](docs/decisions/0133-more-soundtouch-models-from-stock.md)). The result is the run's `candidate` artifact,
   together with the commit it was built from and its profile. The run is green only when the
   install gate and the [boot test](docs/contributors/testing/boot-test.md) of the untested boards
   ([ADR 0146](docs/decisions/0146-untested-models-in-the-ordinary-package.md)) pass on that candidate, and Release
   takes no other. Release refuses an alpha
   candidate ([ADR 0011](docs/decisions/0011-one-buildroot-pipeline.md)); pushes to
   `main` build alpha, except the push of a `chore(release)` commit, which builds production
   (see [Alphas](#alphas)). Each hosted run starts with a fresh Buildroot output tree. It restores only source
   downloads and compiler-cache entries; it does not restore a configured Buildroot tree,
   package build directories or a previous root filesystem. "Cold" here means a fresh
   output tree, not an empty compiler cache. Source hashes and ccache's input keys govern
   reuse; this is not proof of equivalence with a cache-free build. A production build also
   runs `make legal-info`: `SoundTap-X.Y.Z-sources.tar` (license texts and the exact source
   of every package, which the GPL requires next to the binaries; for the BCO firmware, the
   bootloaders and the kernel's ST10 audio driver, the repository files their recipes read sit
   under `soundtap-inputs/` at their repository paths, and `make legal-info` fails without them) and
   `SoundTap-X.Y.Z.cdx.json` (CycloneDX SBOM). Release refuses a candidate without them and
   publishes both. The Build's `attest` job also attests the package's
   provenance (`gh attestation verify SoundTap-X.Y.Z.stu -R stein155/soundtap`; ADR 0150).
2. Install that exact candidate on the ST10, ST20, WLA and ST300 (see
   [`docs/owners/install.md`](docs/owners/install.md)) and run `docs/hardware/hardware-test.md`.
   Test the exact bytes you will publish. Do not rebuild or rename them. Every applicable
   open hardware check must be recorded against this candidate. Historical passes
   need candidate regression evidence; unavailable hardware and prohibited tests remain
   explicit limitations for the maintainer to resolve in release scope, never implied passes.
   The checklist's ROM-USB and `soundtap-recovery` rows run with a rescue bundle of this
   commit: dispatch **Recovery bundle** (`recovery-bundle.yml`) with the commit and `arm64`
   next to the Build, and record its `SOURCE` and sums. Step 4 builds the release's own bundle
   from the same commit again.
3. Write one schema 2 report per model, `hardware-st10.json`, `hardware-st20.json`,
   `hardware-wla.json` and `hardware-st300.json`, with its evidence files, into
   `releases/vX.Y.Z/` and open a PR with them (see [Hardware approval](#hardware-approval)).
   Merge it only after step 4: it moves `main`, and step 4 releases the candidate's own commit.
4. Run **Release** (`release.yml`) on the same `main` commit. It checks that the candidate
   was built from that commit, verifies the checksums and the STU structure, checks that the
   preview package differs from the package in its installer alone (`stu_check.py
   same-payloads`), and creates a **draft** release with the package, the preview package,
   each with its `.sha256`, sources, SBOM and the release notes.
   The hosted job allows 60 minutes for downloading and uploading the sources archive.
   Next to its CI check it builds the rescue bundle ([Backing up over USB](docs/owners/usb-backup.md))
   from the same commit with the **Recovery bundle** workflow, on x64 and arm64, and attests their
   provenance; `tools/release/recovery_bundle.py assemble` makes the draft's five rescue assets
   of them (see [Assets](#assets)) and checks them. No bundle, no draft.
5. Sign: merge the reports PR, then run **Sign** (`sign.yml`) on `main` with the tag. In the
   [release environment](#the-release-environment) it runs `tools/release/sign-release.sh`,
   which downloads the draft, checks the digests and the rescue bundle (`recovery_bundle.py
   check`: the five assets, built from the tag's commit; `gh attestation verify`: each tar is
   the one `release.yml` attested for that commit), refuses to sign unless all four reports in
   `releases/vX.Y.Z/` pass against those exact bytes and uploads `<asset>.sig`. It signs
   the preview package too, with the same statement fields over its own digest, once
   `stu_check.py same-payloads` shows its payloads are the package's, and uploads its `.sig`.
   The release stays a **draft**: no speaker but the maintainer's can see it.
6. **Staged rollout: the maintainer's bench speakers first.** Download the signed draft
   (`gh release download vX.Y.Z -p 'SoundTap-*'`) and install it on each of the
   maintainer's bench speakers through its Updates page, choosing the `.stu` and its `.sig`
   together: that is `POST /api/firmware` with the release's own signature, the route an
   owner uses, which a test candidate installed over SSH or unsigned does not exercise. Each
   speaker must come back on the new version and confirm its boot (ADR 0010). A failure
   here stops the release: fix it, and the fix is a new candidate from step 1.
7. Publish: run **Sign** again with `publish=true`. It signs again, which gives the same
   `.sig` (an ed25519 signature is deterministic), and `sign-release.sh --publish` checks that
   the draft holds the `.sig` that states this tag's kind, version and digest, for the package
   and for the preview package, and that its rescue bundle still passes `recovery_bundle.py check`, attaches the two first-install feeds to the draft (Step 8), then makes the
   release public and latest (an [alpha](#alphas): a prerelease, never latest). From now on speakers on SoundTap see it on their Updates page (within
   the ten minutes soundtapd caches the release list).
8. The update feeds go with the release; there is nothing to do. A speaker still on Bose's
   software installs from a feed, an index that names the release asset: `soundtouch` for the
   supported and the untested models, `soundtouch-preview` for a preview model (which the installers send a speaker
   to only after its owner confirmed the preview). Step 7 writes both from the signed bytes of
   the release, checks them with `tools/release/feed_check.py` against those bytes and their
   `.sig`, and attaches them to the draft as assets, so they become public together with the
   release and never differ from it. The installers read the newest
   published release from GitHub's release list and send the speaker to that release's
   feed (see [The first-install feed](#the-first-install-feed)). The repository has to be public
   for this route to work. To look at a feed before a release, `tools/release/dry-run.sh` writes
   and checks both for a candidate.
9. **The same evening: the update from the Updates page, on each model.** A speaker on an
   older release takes the new one from its Updates page (*Update*, `/api/core-update`,
   [ADR 0118](docs/decisions/0118-update-button-without-press.md)) only once the release is published,
   so this route cannot be part of the release checklist and its approval. On each model of the
   release checklist, put the newest published release before it back on a bench speaker (an
   upload of an older release: one hold on the speaker), then take the new release from the
   Updates page: one question in the app, no press, it restarts by itself and confirms its boot
   at U-Boot count 1 (ADR 0010). Record the result with the release's evidence in a PR after
   publishing; until then no document calls this route tested on the release. A failure here
   does not withdraw the release (a speaker takes it as a file instead), but it is fixed in the
   next one.

```sh
# raise os/VERSION and give the tag its CHANGELOG.md section in a PR, merge it
make screenshots    # once the UI is final; commit docs/assets in a PR, merge it
gh workflow run build.yml -f profile=production
# ...hardware test; the reports and evidence in releases/vX.Y.Z/ in a PR, not merged yet...
gh workflow run release.yml
# ...merge the reports PR...
gh workflow run sign.yml -f tag=vX.Y.Z
gh release download vX.Y.Z -p 'SoundTap-*' -D ~/soundtap-stage/vX.Y.Z
# ...install the .stu with its .sig on each of your own speakers through its Updates page...
gh workflow run sign.yml -f tag=vX.Y.Z -f publish=true
# ...the same evening: the older release back on each model, then vX.Y.Z from its Updates page (step 9)...
```

If `main` moves between steps 1 and 4, the Release workflow refuses to publish. Run
step 1 again.

## Alphas

An alpha is a release published before its hardware approval: version `X.Y.Z-alpha.N` in
`os/VERSION` (N from 1 up, no leading zero), tag `vX.Y.Z-alpha.N`, published on GitHub as a **prerelease** and never as latest
([ADR 0140](docs/decisions/0140-one-soundtap-release.md#alphas-prereleases-before-the-hardware-approval)).
It follows the [Steps](#steps) above with two differences:

- **No hardware reports.** Steps 2 and 3 are not required, so `release.yml` has `sign.yml`
  sign the draft right after making it, without reports, saying that it does; reports in
  `releases/vX.Y.Z-alpha.N/` would still be checked. It stays a draft. Everything else
  holds: the release criteria, CI on the commit, a `profile=production` candidate from Build on
  that commit with its sources and SBOM, the CHANGELOG section, the release key under its
  passphrase, and the maintainer's own speakers before publishing.
- **A prerelease.** `release.yml` creates the draft as a prerelease, and
  `sign-release.sh --publish` publishes it as one, never as latest.

An alpha is a production image like a release; it has nothing to do with the alpha *profile*
(root SSH, bench builds), which is never published.

What speakers are offered: a speaker on a release is never offered an alpha. A
speaker on an alpha is offered the highest newer alpha or release, so the release that follows
moves it off the alpha line. Versions order as semver: `0.1.0-alpha.1 < 0.1.0-alpha.2 < 1.0.0`,
so installing an older alpha over a newer one, or an alpha over its release, is a downgrade.

```sh
# set os/VERSION to X.Y.Z-alpha.N with a CHANGELOG.md section, merge
gh workflow run release-all.yml    # at once: it waits for the Build of the push. Approve "rollout" when your speakers took the draft
```

**Release all** (`release-all.yml`) is every per-release step of [Steps](#steps) for an
alpha in one run, with the gates of the workflows it calls. The dispatch is the maintainer's
OK; the one thing that stays a person's is the staged rollout (**Rollout** below), which waits on the
approval of the `rollout` environment instead of a second dispatch:

1. **Preflight**, in a minute and before the hours of build: the run is on `main`;
   `os/VERSION` is valid and the tag does not exist;
   `CHANGELOG.md` has a dated section with entries for the tag; no draft release of the tag is
   left from an earlier run (it names the draft's ID, page, target and whether both `.sig` files
   are on it, and deletes nothing: drop it yourself, by its ID, or raise the version if its signed
   files may have reached a speaker); the commit's `.github/workflows` are `main`'s, since GitHub
   refuses a release on a commit whose workflows differ (HTTP 403); `release.yml` checks those
   two again right before it creates the draft; the README screenshots come from
   this commit's UI; and the `rollout` environment really has a required reviewer and takes
   deployments from `main` only (see [The rollout environment](#the-rollout-environment)).
   The run summary states the hardware reports: **skipped for an alpha** (ADR 0140), whose bench
   speakers are the rollout approval.
2. **Build**: the push of the release commit builds it as production (`build.yml`), next to CI,
   with the install gate, the boot test and the CVE check in the same run. This run waits for that Build to be
   green and takes its candidate, so a release is built once, and a second dispatch (after a
   failed step) builds nothing. When the commit has no production Build at all (a push of only
   docs, or a release commit that was not the last of its push), the run dispatches one of `main`,
   once, and only while `main` is still that commit; if `main` moved on, it says so and stops. A
   production Build that failed is not built again: the run links it, for a re-run of its failed
   jobs. While it waits, CI on the commit that finished without passing, with no run of it still
   going, fails the run at once with its link.
3. **Release** (`release.yml`) for the release. Its CI check waits for CI on this commit and fails
   when CI fails, so the workflow never publishes a commit CI has not passed. It publishes the
   candidate of that Build, byte for byte, with the rescue bundle it builds from the same commit
   next to the CI check (see [Assets](#assets)). An alpha's draft is signed there. Then
   `desktop.yml` builds the macOS, Windows and Linux apps of the same commit, with the Windows
   app also as an MSIX for the Microsoft Store (`SoundTap-X.Y.Z-windows-x64.msix`, unsigned: the
   Store signs it), and adds them to the release with one `SoundTap-X.Y.Z-desktop.SHA256SUMS`; that name keeps them out of
   `sign-release.sh`, which signs only the STU. The apps are not signed yet. Nothing waits for
   them: a failing desktop build never holds back the speaker release or the Android app
   (**Publish** and **Android app** below). When the build fails or is cancelled on one system (GitHub
   cancels a job no runner takes in time, as `macos-15` in 0.1.0-alpha.56), the apps of the other systems still go
   in and the desktop job then fails, so the Store submission waits. While the release is a draft,
   *Re-run failed jobs* on that run adds the missing ones; a dispatch of `desktop.yml` from `main` with the
   tag does so only while `main` is still the draft's commit: `desktop-upload.sh` refuses apps for a draft
   that were not built from the draft's own commit. Once it is published, *Re-run failed jobs* or a
   dispatch of `desktop.yml` from `main` with the tag adds them; such a dispatch builds the commit of the
   tag, not `main`'s newest. When GitHub has no Apple-silicon runner for a long time, a dispatch can build
   the same universal macOS app on Intel: `gh workflow run desktop.yml -f tag=vX.Y.Z -f macos-runner=macos-15-intel`
   (a re-run keeps the runner of its run). If the release is published by then, its apps
   are only added (`tools/release/desktop-upload.sh`): files it already has stay as they are, and the
   checksum file gains the new apps' lines.
4. **Rollout.** The run summary lists the commands for the signed draft. Install it on your own
   speakers, then approve the **rollout** deployment of the run.
5. **Publish**: `sign.yml` with `publish` for the tag. That step also
   attaches its two first-install feeds, written from the signed bytes and checked, to the draft
   before it goes public (see [The first-install feed](#the-first-install-feed)). Nothing is committed to `main`: a feed belongs to its release.
6. **Android app**: `play.yml` (track `beta`, Google Play's open test) builds the app bundle of
   the release commit beside the **Build** above, as the tag it is about to get (`os/VERSION`
   names it; the tag exists in that checkout only), and signs it with the upload key. After the
   publish, and so after the rollout approval, a second call hands that same bundle to Play.
   A failing app build holds back no speaker release; the upload then does not run.
   Both calls read the Play upload keys from the `google-play` environment's secrets. The app's `versionName` is the tag without
   the `v` and its `versionCode` rises with it (`app.config.js`: 0.1.0-alpha.33 is 100033,
   0.1.0 is 100999, 1.0.0 is 10000999), so each release is a version Play has not seen. Play
   sends the changes for review itself (with managed publishing on they wait for your publish in Play Console; if Play refuses them, the run fails with its error). A run
   refuses when the tag is not the newest one of its checkout.
7. **Microsoft Store**: `store.yml` hands the published release's MSIX to the Store as a new
   submission of "SoundTap for SoundTouch", after the publish and once the desktop apps are in
   the release; the Store certifies and publishes it itself. Until the `microsoft-store`
   environment holds its credentials ([The microsoft-store environment](#the-microsoft-store-environment))
   it submits nothing and says so in the run, so the release goes on without it. A failing
   desktop build skips it; dispatch `desktop.yml` and then `store.yml` from `main` with the tag.

A release (not an alpha) stops after **Release**: its hardware reports come from the tests of that very
candidate (steps 2 and 3 of [Steps](#steps)), and `sign.yml` refuses without `releases/vX.Y.Z` on `main`. Merge
the reports, then `gh workflow run sign.yml -f tag=vX.Y.Z`, install, and
`-f publish=true`, then the app (below) and the Store: `gh workflow run store.yml -f tag=vX.Y.Z`.
1.0.0 goes to production in Google Play, by the owner's decision, in one upload:
`gh workflow run play.yml -f track=production`, the owner's own dispatch. Play takes a version
code only once, so the track is chosen before the dispatch, not changed after it. Production also
reaches the open testers, because its version is higher than any in the open test.
`build.yml`, `release.yml` and `sign.yml` stay dispatchable on their own, which
is what steps 1 to 8 of [Steps](#steps) describe. A push of a `chore(release)` commit builds the production profile instead of alpha; that
Build is the candidate whenever the commit is released. If it failed, re-run its failed jobs
before Release all; if there is none, Release all dispatches it.

Running Release all:

- **One release at a time.** Runs of `release-all.yml` queue in one group and are never
  cancelled for a newer one. GitHub keeps only one *pending* run per group, though: while one run
  waits for the rollout approval, a third dispatch silently cancels the second, queued one.
  Dispatch the next release only after the run before it has finished.
- **Never cancel Release all because an app failed.** The desktop apps, the Android app and the
  Store hold back no speaker release. Cancelling the run is what strands a signed draft: it stays
  unpublished, and a later run for the same tag runs into it. Let the run go on through the
  rollout and the publish.
- **Repairing an app** of a release that is already out is not part of Release all. That route is
  settled separately later.

The first-install feed may name an alpha: new owners install it while no release is out. The
install scripts install the newest release, and the newest alpha only while there is none.

## Withdrawing a release

A published release that turns out bad is withdrawn, not deleted: its page, notes, checksum
and files stay, so it is clear what was out there and why it went.

Never withdraw or delete `os-v0.1.0-alpha.22`: speakers on 0.1.0-alpha.21 or older see only
`os-v` releases, on the first page of 100 releases, and reach the `v` releases through it alone.

1. **Mark it.** Edit the release notes on GitHub and add, at the top, a line that starts with
   `Withdrawn:` followed by the reason, for example
   `Withdrawn: the SoundTouch 20 loses Wi-Fi after a reboot; use 0.2.1`. The marker must
   start the line; the generated notes list their changes as `- ` items, and `notes.py` refuses a
   CHANGELOG section with a line that starts with it, so they never do.
   If it was GitHub's latest release, make the previous good one latest
   (`gh release edit vPREV --latest`).
2. **The update feeds.** A feed is an asset of its release, so marking the release is enough:
   the installers skip a release whose notes have a `Withdrawn:` line and send speakers to the
   feed of the newest release that is not withdrawn. Until its next release exists that is the
   previous good one. The files `updates/soundtouch` and `updates/soundtouch-preview` on `main`
   (the fallback, see [The first-install feed](#the-first-install-feed)) may still name the
   withdrawn release: the feed check refuses an index that does, so point them at the previous
   good release in a PR.
3. **Release the fix** as a new, higher version through the normal route.

What soundtapd does with it (`internal/update`): a release whose notes have a `Withdrawn:`
line is handled as if it were not there. It is never "latest", not offered as an
update, and the Updates page and Home Assistant's update entity do not show it. soundtapd
caches the release list for ten minutes, so a speaker can still offer it for that long. A
release that disappears entirely (deleted, or turned back into a draft) is treated the same
way; a prerelease is offered only to a speaker that runs an [alpha](#alphas), and can still be
installed by its tag, so it is not a withdrawal.

What withdrawing does not do:

- **Speakers that installed it stay on it.** Nothing moves a speaker back by itself: the
  latest release is never older than what runs. The way off is the fix release. An owner who
  wants the previous version back uploads it with its `.sig`, confirms the downgrade and
  presses once on the speaker: every upload waits for that press, signed or not (ADR 0048).
- **Its signature stays valid.** Anyone with the `.stu` or app and its `.sig` can still
  upload it, but only with the press on the speaker. Without a press, the speaker installs
  only what it fetches from the releases itself, and a withdrawn release is no longer among
  them. Only a key rotation makes the signature invalid
  ([Release keys](#release-keys)), and then for every release signed with the retired key,
  within the limits of [what revocation does](#what-revocation-does-and-does-not-do). Short
  of that, the fix release's higher version is what keeps speakers from being offered it.

## Security fixes

Ship a security fix as the next release. The automatic update installs only a newer signed
release; withdraw affected releases when appropriate.

## The first-install feed

A speaker still on Bose's software installs from an index, a feed, that names the package.
Bose's updater checks only the length and CRC32 the index states (ADR 0048), not our signature.
Whoever controls that index chooses the software every speaker started from the installers
gets, so the feed is the one input that reaches a speaker without our signature.

**The feed belongs to its release.** Every release carries two assets next to its package:
`soundtouch` (the supported models and the untested ones, [ADR
0146](docs/decisions/0146-untested-models-in-the-ordinary-package.md)) and `soundtouch-preview` (the preview models, which the
installers send a speaker to only after its owner confirmed the preview, [ADR
0133](docs/decisions/0133-more-soundtouch-models-from-stock.md)). `sign-release.sh --publish`
writes them from the signed bytes of the release, checks them with
`tools/release/feed_check.py` against those bytes and their `.sig`, and uploads them while the
release is still a draft, so they go public with it and nothing is committed to `main` (a token
that could commit there would let any workflow with `contents: write` rewrite the feed). The
feed check holds each index to one release: every supported and untested model gets the same image, its URL is
`https://github.com/stein155/soundtap/releases/download/vX.Y.Z/SoundTap-X.Y.Z.stu`
(`X.Y.Z` may be an alpha's `X.Y.Z-alpha.N`, a published prerelease), its length and CRC are that
asset's, and the asset's `.sig` states production `kind=core` `X.Y.Z` over its SHA-256 and verifies
with a key compiled into soundtapd. The preview feed gets the same check with `--preview`: the
preview models only, and the release's `SoundTap-X.Y.Z-preview.stu` with its own `.sig`.
Neither feed may list a model of the other.

**Who reads it.** `install.sh` and `install.ps1` page through GitHub's release list (app and OS
releases mixed, newest first) until they meet a stable `v*` release and take that release's
feeds. A stable release beats any alpha, even an older one: alphas count only while no stable OS
release exists at all, and then only one that has the feeds. Versions go by number (alpha.10 is
newer than alpha.9), and a draft or a release whose notes have a `Withdrawn:` line never counts.
The SoundTap app on a speaker never reads a feed; it updates through signed releases.

**The untested models.** Packages up to 0.1.0-alpha.46 refuse the SoundTouch 20 Series III and
the SoundTouch 30 before they open NAND, and those releases list the three devices in their
preview feed. `feed_check.py` holds a feed to the split of the release it names: up to
`LAST_WITHOUT_UNTESTED` the three are previews, after it they belong in `soundtouch`. The two
fallback files keep naming an old release and stay valid as they are; do not move the devices
in them by hand.

A speaker of these models that got SoundTap from a preview package needs nothing: soundtapd has
always updated from the ordinary package, whose installer module it does not run (ADR 0133). After
that update it asks its owner the same question, and without an answer it goes back to the release
it ran before.

**The fallback.** `updates/soundtouch` and `updates/soundtouch-preview` on `main` are what an
installer falls back to when the release list cannot be read, or when no release carries the feed
assets yet (a release made before they existed has none). They are no longer part of a release:
nothing updates them, they keep naming the release they were last pointed at, and **Update
feed** (`feed.yml`) still checks them on every PR or push that touches them. Delete them, with
`feed.yml`, once every installer in use reads the release feeds (the release after the first with
assets) and the CODEOWNERS entry for `/updates/` goes with them.
Keep the original asset filenames in both fallback feeds for compatibility with old `os-v`
releases. Keep comments out of the XML because Bose firmware reads these files directly.

Protection that remains:

- **Code owners.** `.github/CODEOWNERS` makes the maintainer the owner of `updates/`, the
  installers in `docs/installer/`, the release keys and the updater's repository
  (`app/internal/release/`, `app/internal/update/`), `tools/release/` and the workflows that
  build, check, sign and publish (`build.yml`, `release-all.yml`, `release.yml`, `sign.yml`,
  `feed.yml`). It only asks for a review; it blocks nothing until `main` is protected: require a
  pull request, require review from code owners, require the **Update feed** check to pass, and
  do not allow bypassing these settings, administrators included. (Maintainer, once.)
- **Immutable releases.** Turn on *Settings → General → Releases → Enable release immutability*.
  A published release then keeps its assets and its tag: nobody can replace a published
  `soundtouch` with another index, and a feed attached after publishing is refused, which is why
  Step 7 attaches it before. The release notes stay editable, so the `Withdrawn:` line still
  works. Without it, any workflow with `contents: write` can replace an asset of a published
  release. (Maintainer, once.)
- **The release environment.** The feeds are written inside `sign.yml`, in the `release`
  environment, from `main`, together with the signature check ([The release
  environment](#the-release-environment)); a required reviewer there gates every publish.

What is not protected: anyone who can run a workflow with `contents: write` can still create a
new release, and its feed would be the newest. Such a release carries no valid `.sig` from our
key, so a speaker on SoundTap refuses it, but Bose's updater would accept its feed. The installers
do not check the `.sig`; keep write access to the repository to people you trust, and keep the
required reviewer on `release`.

## Repository settings

The workflows run on GitHub-hosted runners only and declare every permission they use; the
public repository needs these settings once, by the maintainer:

- **Name.** Code, docs and installers name the repository `stein155/soundtap` and the site
  `https://stein155.github.io/soundtap/`. GitHub's own URLs ignore the case of the name; the
  path of a Pages project site follows it. Keep the repository's name lowercase, or change
  every URL with it (`git grep -n stein155`).
- **Pages.** Settings → Pages → Source: *GitHub Actions*. `docs.yml` builds the site with the
  install scripts at `/installer/` and deploys it through the `github-pages` environment, which
  Pages creates; leave its deployment branches at `main`.
- **Actions.** Allow actions created by GitHub (every workflow uses only `actions/*`, pinned by
  commit SHA) and require full-length SHA pins. Workflow permissions: read repository contents
  only; leave "Allow GitHub Actions to create and approve pull requests" off. Fork pull
  requests from first-time contributors wait for approval.
- **Secrets.** No repository secret is required. `NVD_API_KEY` (an NVD API key) is optional:
  Build's CVE check runs without it at NVD's slower keyless rate. The release key is an
  environment secret, never a repository one ([The release environment](#the-release-environment)).
- **Features.** Discussions on (the issue form links them), private vulnerability reporting on
  ([SECURITY.md](SECURITY.md)), Dependabot alerts and security updates on.
- **Branch protection** of `main`, as [The first-install feed](#the-first-install-feed) says,
  with CI's checks required.

## No CI storage

CI keeps no storage release (ADR 0011). Candidates and rescue bundles are artifacts of the run
that built them: fetch one with `gh run download <run> -n <name>`, and rebuild it once it has
expired. A release's rescue bundle is the exception: it is a release asset (see [Assets](#assets)).

## Assets

A release (and an alpha) carries:

| Asset | Made by | Checked by |
| --- | --- | --- |
| `SoundTap-X.Y.Z.stu`, `SoundTap-X.Y.Z-preview.stu`, each with `.sha256` and, once signed, `.sig` | Build (`candidate`) | `draft.sh`, `sign-release.sh`, `dry-run.sh` |
| `SoundTap-X.Y.Z-sources.tar`, `SoundTap-X.Y.Z.cdx.json` | Build (`make legal-info`) | `draft.sh` |
| `SoundTap-X.Y.Z-recovery-linux-x64.tar`, `SoundTap-X.Y.Z-recovery-linux-arm64.tar` | Release (`recovery-bundle.yml`, then `recovery_bundle.py assemble`) | `recovery_bundle.py check` in `draft.sh`, `sign-release.sh` (sign and publish) and `dry-run.sh` |
| `SoundTap-X.Y.Z-recovery-sources.tar`, `SoundTap-X.Y.Z-recovery.cdx.json`, `SoundTap-X.Y.Z-recovery.SHA256SUMS` | Release (`recovery_bundle.py assemble`) | the same |
| `soundtouch`, `soundtouch-preview` | Sign with publish | `feed_check.py` |
| the desktop apps and `SoundTap-X.Y.Z-desktop.SHA256SUMS` | `desktop.yml` | `desktop-upload.sh` |

The rescue bundle is `soundtap-recovery` with its RAM SPLs and U-Boots, for a Linux PC and for a
64-bit ARM Linux computer; macOS owners build its loader from the recovery sources. The recovery sources hold
the repository's `recovery/` and `os/bootloader/` at the release commit, the licence texts and
the U-Boot release archive `os/bootloader/build-uboot.sh` pins (taken from the Build's
legal-info), the GPL's source for the U-Boot images. The two tars carry `NOTICE`, the licence
texts and `SOURCE`, which names the commit, the build run and the libusb, OpenSSL and glibc the
loader was built against; `recovery_bundle.py` refuses a loader that needs a glibc newer than
Debian 12's (2.36). Their provenance is attested
(`gh attestation verify SoundTap-X.Y.Z-recovery-linux-arm64.tar -R stein155/soundtap --signer-workflow
stein155/soundtap/.github/workflows/release.yml`); the release key signs no statement over them,
because no speaker installs them. `sign-release.sh` verifies that attestation for both tars
(signer `release.yml`, source digest the tag's commit) before it signs and before it publishes,
so a tar replaced on the draft stops the release; `sign.yml` has `attestations: read` for it.
`sign.yml` checks the bundle with `main`'s `recovery_bundle.py`
and runs none of the bundle's own code next to the release key (only `assemble`, in the release
job, lets the bundled tool check itself). A draft made before releases carried the bundle cannot
be signed or published: make the draft again.

## Offline gates

```sh
# From the repository root on Linux/GNU host tools. Tests do not build a release candidate.
tools/ci/run-ci.sh    # make lint, make test and make vuln, side by side
# After the cold production build, select the one intended artifact explicitly.
python3 os/support/stu_check.py accept dist/SoundTap-X.Y.Z.stu
python3 os/support/rootfs_check.py --security-only --profile production output/os/target
```

## Production security gate

Alpha images deliberately allow passwordless root SSH. A release is a production image, which
has no SSH and nothing in its place ([ADR 0119](docs/decisions/0119-no-ssh-in-production.md)):
`make SOUNDTAP_PROFILE=production os` drops Dropbear and root login, and
`rootfs_check.py --profile production` rejects any SSH server, client, key tool, host key,
`authorized_keys`, init that sets one up, a blank root password and a filter rule for port 22.
It also reads Buildroot's `.config` next to the rootfs and rejects any enabled package
whose recipe says `REDISTRIBUTE = NO`: that setting only keeps the source out of legal-info,
the binary would still ship.
Confirm on the installed candidate that nothing listens on port 22.

## Signing

Each installable STU or app binary gets `<asset>.sig` (ADR 0048). The signing script
selects the one asset with a companion `.sha256`; it does not create separate signatures
for the source archive, the SBOM or the rescue bundle (whose `.SHA256SUMS` name keeps it out). `release.yml` never holds the key: it only makes a draft.
**Sign** (`sign.yml`) signs it, in the [release environment](#the-release-environment), from
`main` only: it writes the secret `SOUNDTAP_RELEASE_KEY` to a file only the runner's user can
read under `$RUNNER_TEMP`, and runs `tools/release/sign-release.sh` with
`SOUNDTAP_RELEASE_KEY_FILE` naming that file and `SOUNDTAP_RELEASE_KEY_PASSIN=env:SOUNDTAP_RELEASE_KEY_PASSPHRASE`,
so openssl reads the passphrase from the environment, never from its arguments. A step that
always runs, failure or not, removes the file. `tools/release/sign.sh` refuses a key whose
public half is not `release.PublicKey`. The release key is kept under a passphrase: for a
production signature, which is what `sign-release.sh` makes, `sign.sh` refuses a key that
opens without one. To put a passphrase on a key: `openssl pkey -in <key> -aes256 -out <new key>`.
An alpha (bench) signature may use a key without one; openssl asks for a passphrase, or reads
it as `SOUNDTAP_RELEASE_KEY_PASSIN` says (openssl's `-passin` form, such as `env:VAR`).
A running speaker installs a fetched STU or app only with a release's `.sig`. An upload installs
with its `.sig`, or without one after the press on the speaker, on any image
([installing your own builds](#installing-your-own-builds)).

### The release environment

The release key reaches one job: `sign.yml`'s, in the GitHub Actions environment `release`.
The maintainer sets it up once, and again with new secrets after a rotation:

1. Create the environment and limit its deployment branches to `main` (Settings →
   Environments → *New environment* `release` → *Deployment branches and tags*: *Selected
   branches and tags*, add `main`), or:

   ```sh
   echo '{"deployment_branch_policy": {"protected_branches": false, "custom_branch_policies": true}}' |
     gh api -X PUT repos/stein155/soundtap/environments/release --input -
   gh api -X POST repos/stein155/soundtap/environments/release/deployment-branch-policies \
     -f name=main -f type=branch
   ```

2. Optionally, add yourself as a required reviewer: each signing run then waits for your
   approval, so pushing to `main` alone cannot sign. Without one, anyone who can run a workflow
   on `main` can sign. In the settings page, *Required reviewers*; or, together with the branch
   rule above:

   ```sh
   printf '{"reviewers": [{"type": "User", "id": %s}], "deployment_branch_policy": {"protected_branches": false, "custom_branch_policies": true}}' \
     "$(gh api user -q .id)" | gh api -X PUT repos/stein155/soundtap/environments/release --input -
   ```

3. Set the two secrets in the environment, never in the repository. The key is the PEM
   encrypted under its passphrase (`sign.sh` refuses one without); `gh` asks for the passphrase
   without echoing it, so it stays out of the shell history:

   ```sh
   gh secret set SOUNDTAP_RELEASE_KEY --env release < ~/.soundtap-release-key.pem
   gh secret set SOUNDTAP_RELEASE_KEY_PASSPHRASE --env release
   ```

`gh secret list --env release` shows both names, never their values. Nothing else reads them:
`release.yml` has no secret, and the environment refuses any other branch, pull requests and
forks. GitHub masks the secrets in logs; `sign.yml` never prints them or turns on shell
tracing, and a test checks that it does not.

### The rollout environment

`release-all.yml` publishes only after the maintainer approved the staged rollout, and that
approval is a required reviewer on the GitHub Actions environment `rollout`. The maintainer sets
it up once:

```sh
printf '{"reviewers": [{"type": "User", "id": %s}]}' "$(gh api user -q .id)" |
  gh api -X PUT repos/stein155/soundtap/environments/rollout --input -
```

The gate is for `main` only, like the `release` environment. Limit its deployment branches the
same way, in the same call or after it:

```sh
printf '{"reviewers": [{"type": "User", "id": %s}], "deployment_branch_policy": {"protected_branches": false, "custom_branch_policies": true}}' \
  "$(gh api user -q .id)" | gh api -X PUT repos/stein155/soundtap/environments/rollout --input -
gh api -X POST repos/stein155/soundtap/environments/rollout/deployment-branch-policies \
  -f name=main -f type=branch
```

Leave *Prevent self-review* off: the maintainer is the only reviewer and starts the run, so
turning it on would leave nobody who can approve.

A workflow that names an environment that does not exist creates it empty, with no reviewer, and
would then publish without waiting. So the preflight of `release-all.yml` reads the environment's
protection rules and deployment branches and refuses to start an alpha unless a required reviewer
is there and `main` is the only branch allowed. The environment holds no secret; the release key
stays in `release` ([The release environment](#the-release-environment)), and `sign.yml` still
signs only from `main`.

### The microsoft-store environment

`store.yml` submits the Windows MSIX to the Microsoft Store with Microsoft's
[msstore CLI](https://learn.microsoft.com/en-us/windows/apps/publish/msstore-dev-cli/overview)
(its release build, pinned by checksum: this repository takes only GitHub's own actions). The
CLI, like the Store's submission API under it, can only add a submission to an app that already
has one, and only for a free app. So the owner does once:

1. **The first submission by hand.** In Partner Center, the reserved app "SoundTap for
   SoundTouch": upload the `.msix` of a release (Packages), and fill in Pricing (free), Properties
   (category, privacy policy URL, support contact), Age ratings (the questionnaire), the Store
   listing (description, at least one screenshot, the logo) and Submission options, then submit.
   The package's identity is the one Partner Center shows under Product identity
   (`app/desktop/msix/AppxManifest.xml`); its version is `app/desktop/scripts/msix-version.sh`'s,
   which rises with every release (0.1.0-alpha.36 is 1.1.36.0).
2. **An Entra app for the CLI.** Partner Center, Account settings, Tenants: associate an Entra
   tenant (or create one, free). Then User management, Microsoft Entra applications: create an
   application, give it the **Manager** role, and add a key. The key lasts at most 24 months: put
   its end in your calendar.
3. **The environment**, `main` only like the others:

```sh
gh api -X PUT repos/stein155/soundtap/environments/microsoft-store \
  --input - <<<'{"deployment_branch_policy": {"protected_branches": false, "custom_branch_policies": true}}'
gh api -X POST repos/stein155/soundtap/environments/microsoft-store/deployment-branch-policies \
  -f name=main -f type=branch
gh secret set MS_STORE_TENANT_ID -e microsoft-store       # Entra tenant ID
gh secret set MS_STORE_CLIENT_ID -e microsoft-store       # the app's client ID
gh secret set MS_STORE_CLIENT_SECRET -e microsoft-store   # the key
gh secret set MS_STORE_SELLER_ID -e microsoft-store       # Partner Center, Account settings, Legal info: Seller ID
gh variable set MS_STORE_PRODUCT_ID -e microsoft-store -b 9N...   # the Store ID (Product identity)
```

The Store certifies each submission and publishes it when it passes; a submission the API made
can stop being the API's if it is changed in Partner Center while open.

### Installing your own builds

An owner who builds SoundTap themselves needs no key. This is not a release: nothing is
published or signed.

1. Build: `make os stu` gives `dist/Update-soundtap-buildroot.stu`.
2. Upload: on the speaker's Updates page, *Other ways* → *Upload a file*, pick the `.stu` alone.
   The speaker checks it and says it is not signed.
3. Press: choose *Install firmware*, then hold a button on the speaker (not volume) for two
   seconds. Every upload waits for that press, signed or not, and it is what lets an unsigned
   package in (ADR 0048); nothing automatic and nothing from the network alone installs one.
4. Restart: choose *Reboot into the new firmware* and press once more on the speaker. Only a
   release the speaker fetches itself (*Update* on the Updates page) restarts into the new
   slot on its own.

This works on alpha and production images alike. A USB stick at power-on takes the same `.stu`
renamed `Update.stu`, also without a signature ([ADR 0130](docs/decisions/0130-usb-stick-recovery.md)).
`sign.sh` signs with the release key only.

## Release keys

There are two ed25519 release keys, and soundtapd carries the public half of both
(`app/internal/release/release.go`):

- **The active key**, `release.PublicKey`. Every release is signed with it; `sign.sh`
  refuses any other key.
- **The reserve key**, `release.ReservePublicKey`. Nothing is signed with it while the
  active key is in service. It exists so that a speaker in the field already trusts a
  second key on the day the active one is lost or leaked: a speaker checks an upload against
  the keys in the software it runs, so a key it does not know yet can reach it only inside a
  release signed with one it does.

`release.Verify` accepts a statement signed by either key and skips an empty one.
`os/bootloader/uboot/soundtap-keys.h` holds the same keys for the C statement verifier
(`soundtap-sig.c`) that soundtapd's tests share, generated from `release.go`: after a change to
either key, run `UPDATE_UBOOT_KEYS=1 go test -run TestUbootKeys ./internal/release` in `app/`
and commit the header in the same PR (`TestUbootKeysAreTheReleaseKeys` fails until then). The
U-Boot build copies the header into its tree and hashes it into its provenance, but compiles
nothing from it: the USB stick checks no signature (ADR 0130), so a new key list does not change
`u-boot.img`.

Each private half has its own offline copy under its own passphrase, on separate media in
separate places, so that one loss or theft does not take both. The active key, still under its
passphrase, is also the secret of the [release environment](#the-release-environment), where
`sign.yml` signs with it; the reserve is in no secret until it becomes the active key. Neither is
ever a repository secret, on a build host or in the repository.

### Before the first public release: the reserve key

`release.ReservePublicKey` was an empty placeholder until the maintainer filled it in for 1.0.0.
It had to hold the reserve's public half before the first public release, because a speaker only
trusts the keys of the software it was installed with. `dry-run.sh` reports an empty reserve
as an incomplete step, and `sign.yml` (`sign-release.sh`) refuses to sign or publish a release
that is not an alpha while the reserve is empty in the commit of its draft. On an offline machine:

```sh
openssl genpkey -algorithm ed25519 -out soundtap-reserve-key.pem
openssl pkey -in soundtap-reserve-key.pem -pubout -outform DER | tail -c 32 | base64
```

Put the printed value into `ReservePublicKey` in a PR, regenerate U-Boot's key header as
above, and move `soundtap-reserve-key.pem` to its own offline medium. `TestCompiledKeys`
fails on a value that is not an ed25519 key or that equals the active key.

### Rotation: the reserve becomes the active key

The same procedure covers a planned change, a leaked key and a lost key; only the urgency
differs. None of it has been exercised yet.

1. Generate a new reserve key as above.
2. In a PR, move the old reserve's public half into `PublicKey` and put the new reserve's
   into `ReservePublicKey`, and regenerate U-Boot's key header. The retired active key is
   no longer in the list.
3. Set the [release environment](#the-release-environment)'s two secrets to the old reserve,
   now the active key, and its passphrase. Release SoundTap from that commit as usual.
   `sign.sh` checks the key against the `PublicKey` of the checkout it runs from, so `sign.yml`
   on `main` from that commit on signs with the old reserve. Speakers in the field accept it
   because they already trust the reserve.
4. A speaker that installs this release trusts the new pair from then on. A speaker that
   skips it still trusts its old pair, which includes the new active key, so it can take
   any later release until the next rotation. A speaker two rotations behind trusts neither
   key and can no longer update through its update page.

A **leaked** key is rotated at once, and its secrets are deleted from the release
environment first (`gh secret delete SOUNDTAP_RELEASE_KEY --env release`), so nothing signs
with it in the meantime. A **lost** active key is
rotated the same way; nothing is lost but the key. If **both** keys are lost, no release can
be signed for speakers in the field: their update page is closed for good. What remains is
the power-on USB stick, which needs no signature
([ADR 0130](docs/decisions/0130-usb-stick-recovery.md)), and the way back through Bose's
software on the Updates page, and from Bose's software
a first install of a release signed with the new keys ([`docs/owners/install.md`](docs/owners/install.md)).
That this works on a production speaker is not proven on every model.

### What revocation does and does not do

Dropping a key from `release.go` revokes it only in the software that is replaced. On a
speaker the key list lives in several places, and each keeps the old list until it is
rewritten:

- **Both slots.** A release writes only the inactive slot. The other slot keeps the
  old soundtapd until the next install overwrites it, and a boot fallback to it brings
  the old list back.
- **Not U-Boot.** The USB stick at power-on checks no signature (ADR 0130), so U-Boot holds no
  key list and a revoked key changes nothing there: whoever holds the speaker's keys at
  power-on can install from a stick, with or without a key.

So a revoked key stays usable against a speaker until it has installed two releases
carrying the new list (one per slot); until then someone holding the key and with the
speaker on their network or in their hands can still give it software.

## Hardware approval

`sign-release.sh` refuses a release, an [alpha](#alphas) excepted, unless
`tools/release/release_approval.py` accepts the reports directory, which `sign.yml` takes from
`releases/vX.Y.Z/` on `main`: one report per model (`hardware-st10.json`, `hardware-st20.json`,
`hardware-wla.json`, `hardware-st300.json`), each schema 2, naming the exact asset and its SHA-256, the device
(ST10 `rhino`/`sm2`, ST20 `spotty`/`scm`, WLA `binky`/`sm2`, ST300 `ginger`/`sm2`), every check of that model as
`pass` or as accepted with a known limit (below), and evidence files whose hashes still match. The ST10, ST20 and ST300 pass the USB
stick at power-on (`usb-recovery`, [ADR 0130](docs/decisions/0130-usb-stick-recovery.md)); the
WLA has no stick route and goes back with `soundtap-recovery` over ROM USB. Every model passes the
rollback after unconfirmed boots (`bootcount-rollback`, `tools/hil/rollback-check.sh` over
HTTP, [ADR 0010](docs/decisions/0010-ab-slots-boot-confirm-rollback.md)). The WLA report must
also carry its RF configuration evidence (`rf_config`) and pass `rf-config`; the ST20 report
the BCO checks (`bco-network`, `bco-stock-payloads`); the ST300 report the soundbar processor
link (`soundbar-link`), the TV input (`tv-input`) and the bass module (`bass-module`). A report
records what was tested; it never authorises a hardware action.

`release_approval.py` also reads the [release checklist](docs/hardware/hardware-test.md#release-checklist-per-model)
of the checkout it runs in, the `main` that `sign.yml` signs from, for every release that is not
an alpha. It takes a cell only as `n/a`, as a pass that starts with its build and date
(`1.0.0 sha256:1a2b3c4d 2026-12-30`), or as a row not tested in this form:
`not tested for 1.0.0, accepted 2026-12-29: <reason>. Risk: <risk>`, which names the release or
its line (`1.0` for every 1.0.x); the soak's memory row instead gives its figures, as a pass or,
for 1.0.0 only, accepted ([Route to public](#route-to-public), step 2).
For 1.0.0 only, two rows may hold a cell accepted with a known limit, the soak's memory row and
the group on the FLAC stream (D.6): `accepted for 1.0.0, <date>: <reason>. Risk: <risk>`. The
memory row's reason gives the build and the three figures; the D.6 row's reason gives the build
with the date of the run (`1.0.0 sha256:1a2b3c4d 2027-01-02`), not after the acceptance, and the
losses measured (`lost 0.1 to 3.3 s about every 48 s`), and one bullet of the known limits of the
release's CHANGELOG section, which are the release notes', names the model (`A group led by a
Wireless Link ... can drop out`). Such a
cell is never a pass: the approval lists it as `ACCEPTED`, and [what we tested](docs/hardware/tested.md)
gives it no tick. Any other accepted cell is open. Any other cell, `open`
included, and a not-tested cell without the release, the date, the reason or the risk refuse the release. A not-tested cell is
no pass: the approval prints the checks as passed except those cells, each listed as
`NOT TESTED` with its reason and risk, and a report's check covers only what was run. For 1.0.0
no row is accepted untested.

A report's check that ran and showed a known limit the release accepted is no pass either. It
reads `accepted for 1.0.0, 2026-12-31: <reason>. Risk: <risk>`, naming the release or its line:
`1.0` covers every 1.0.x and their alphas, `1.0.0` covers 1.0.0 only and not 1.0.0-alpha.N. The
date is not after the day the approval runs, and the reason and the risk each hold a word on one
line, without `Risk:` in them. The approval lists it as `ACCEPTED` with its reason and risk, apart from the checks that
passed. These checks are never accepted, only passed: `read-only-preflight`,
`inactive-slot-install`, `boot-contract`, `persistent-storage`, `kernel-log`, `cold-boots-3`,
`warm-reboots-3`, `slot-persistence`, `bootcount-rollback`, `usb-recovery`, `security`,
`memory-short` and `soak-12h` (`NEVER_ACCEPTED` in `release_approval.py`). 1.0.0's reports carry
`soak-12h` where later reports carry `memory-short`; `release_approval.py` expects each by the
version the report was made for. `soak-12h` covers the restarts, the failed
checks, the number of memory readings and the 36 MiB; the other two memory figures are the
checklist's memory row, one of the two rows whose cell may be accepted, for 1.0.0 only
([Route to public](#route-to-public), step 2).

1.0.0 is the one exception for `soak-12h`. Its 12-hour soak ran on the candidate before it, and the
build released differs from that candidate only in named parts of the speaker program: the group
fixes, in `app/cmd/soundtapd`, `app/internal/audio`, `app/internal/nowplaying`,
`app/internal/outputs` and `app/internal/safehttp`; outside the image, the CVE scan's ignore list
`os/ignore-cves.mk` changed too. The maintainer accepted that on 2027-01-02. So each 1.0.0 report
carries `soak-12h` as accepted, never as a pass. Its reason names the 12 hours on that candidate,
sha256:a6bebe1a, with the date of the run and no restart or failed check (`12.0 hours on 1.0.0
sha256:a6bebe1a 2027-01-01 ... without a restart or a failed check`), and ends with the parts
changed since then (`changed since only in app/internal/audio, ... and os/ignore-cves.mk`).
`release_approval.py` refuses such a soak for any other release or candidate, a soak with a
restart or a failed check, and a list with any other path. The checklist rows of the changed parts
run again on the build released. No soak ran on the build released, so 1.0.0's soak memory row kept
the figures it measured on 1.0.0 sha256:a6bebe1a and named that build. From 1.0.1 on the checklist
has the memory row of the short tests in its place, and those figures stay in 1.0.0's reports.

The overview with a tick per speaker, [what we tested](docs/hardware/tested.md), is generated from the
checklist: after a cell changes, run `python3 tools/release/tested_page.py` and commit the page with it.

An untested model ([ADR 0146](docs/decisions/0146-untested-models-in-the-ordinary-package.md)) and a preview have no
report, and `release_approval.py` knows no such model: a release goes out without one, and its
notes say that these models were not tested. An owner's approval on the speaker is not a report.

A candidate is a production image without SSH ([ADR 0119](docs/decisions/0119-no-ssh-in-production.md)),
tested in closed speakers: nobody captures a serial console. Each report's serial log
(`serial_log`) is the candidate's own previous-boot kernel console, as the kernel kept it in
ramoops and the support archive carries it (`last-boot/console-ramoops-0`), from an archive
taken after a warm reboot of the candidate. Whoever does have a console may give its capture
instead, named by its source.

`releases/vX.Y.Z/` holds the four reports and their evidence files side by side, each
evidence file named `hardware-<model>-<what>` as its report names it. They are public. Redact
them before their hashes go into the report, as recorded hardware evidence is redacted
(`os/tests/fixtures/`): no credentials or account identifiers, serials as `SERIAL0000000000A`,
MACs as `02:00:00:xx:xx:xx`, addresses as `192.0.2.x`; `os/tests/docs/test_public_tree.py`
fails on the maintainer's own. No Bose bytes: no firmware, dump or codec script
([ADR 0049](docs/decisions/0049-no-stock-bytes.md)). Once a release is signed against them,
they do not change.

On each model, keep the support archive, the serial log, `dmesg`, `/tmp/soundtap.log` and the
SHA-256 of the tested package. Cover at least:

- three cold boots and three warm reboots;
- Wi-Fi setup, a wrong password and reconnect;
- persistence across both A/B slots;
- every source (TuneIn, AirPlay, Spotify, Bluetooth where present, AUX) and switching between them;
- every button and LED state;
- going back to stock firmware.

A green QEMU job on its own does not approve a release.

### Writing the reports

`tools/release/hardware_report.py` writes one model's report and its evidence files, and checks
them as `release_approval.py` does before anything lands in `releases/vX.Y.Z/`. Per model:

1. Install the exact candidate (step 2 of [Steps](#steps)) and make a results file for it, kept
   outside the repository until it is done:

   ```sh
   tools/release/hardware_report.py template --model st10 --stu SoundTap-X.Y.Z.stu -o ~/hw/results-st10.json
   ```

   It lists every check of that model, empty, each with a hint at its section of
   [`docs/hardware/hardware-test.md`](docs/hardware/hardware-test.md), and records the
   candidate's name and SHA-256.
2. Run the hardware test and fill in each check: `result` (`pass` or `fail`), `date` (the day it
   passed, `YYYY-MM-DD`) and `note` (what was seen). A check left empty counts as not run. A
   check that ran with a known limit the release accepted gets `result` `accepted`, `date` (the
   day it was accepted) and three more fields, each written out on one line: `release` (`1.0.0`,
   or `1.0` for its line), `reason` and `risk`. The report keeps it as accepted, never as a pass;
   a `pass` that carries any of those three is refused, so a limit written down without its
   verdict never passes. No date may be after today.
3. After the last test, reboot the speaker warm (`POST /api/reboot` with `{"confirm":true}`,
   one press), wait until it is back and has confirmed its boot (`GET /api/health`,
   `boot.confirmed`), then save its support archive and hold a key on the speaker within 60
   seconds (on the ST300 a key of the remote):

   ```sh
   curl -o ~/hw/bundle-st10.zip 'http://<speaker>/api/debug?download=1'
   ```

   It carries the kernel log (with the flash's mount on `/mnt/nv`, the mounts evidence together
   with health's disk), soundtapd's log, the interfaces and addresses, the previous boot's
   kernel console that ramoops kept (the serial log) and, on the WLA, the WiLink's board
   configuration, already without credentials, network names or public addresses.
4. Write the report:

   ```sh
   tools/release/hardware_report.py build --model st10 --stu SoundTap-X.Y.Z.stu \
     --results ~/hw/results-st10.json --bundle ~/hw/bundle-st10.zip \
     --serial-log-from-bundle \
     --out releases/vX.Y.Z --redact "<the speaker's name>" \
     --commit "<the candidate's commit>"
   ```

   With a console capture of a boot of the candidate, give `--serial-log <file>
   --serial-log-source "<what it is>"` instead of `--serial-log-from-bundle`.
   It refuses while a check has not passed (and names it), when an accepted check lacks its
   release, date, reason or risk, names another release or is one that may never be accepted,
   when the results were filled for other
   bytes, when the archive comes from another model or another SoundTap version than the directory's
   or holds no previous-boot console, when the archive's speaker runs another build than the
   `--commit` given (7 to 40 lower-case hex digits), when `/mnt/nv` is not `ubi1:persistent_volume`
   or the volume went read-only after its mount, and on the WLA when a board configuration is
   not the pinned one ([ADR 0047](docs/decisions/0047-wilink8-firmware-and-conf.md)). Before it
   hashes anything it replaces MACs with `02:00:00:00:00:NN`, serials with `SERIAL0000000000A`,
   private and link-local addresses with `192.0.2.N` and `fe80::N`, and each `--redact` value
   with `<redacted>`; read the files before committing them. It writes `hardware-<model>.json`,
   its evidence files and `hardware-<model>-results.json`, the filled results with their notes.
5. `tools/release/hardware_report.py check --stu SoundTap-X.Y.Z.stu --reports releases/vX.Y.Z`
   names each model still missing or failing and lists each check accepted; once it passes, commit `releases/vX.Y.Z/` in the
   reports PR of step 3.
