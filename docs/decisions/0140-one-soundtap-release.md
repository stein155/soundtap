# 0140. One SoundTap release, versioned in the repo, built cold, signed in a protected environment

Status: accepted — 2026-12-09, revised 2026-12-21

## Context

One repository builds everything that runs on a speaker: the Buildroot image, the kernel
patches, the bootloaders, the BCO app, soundtapd and the UI. Changes regularly cut across those
layers: a BCO change can touch the BCO firmware, the `soundtap_bco` kernel driver and soundtapd
together, and only makes sense reviewed, tested and shipped as one.

A speaker accepts an update only when its signature verifies against the key compiled into
soundtapd ([ADR 0048](0048-signed-updates.md)), so whoever can use the release key can sign
firmware every speaker accepts. A key that CI can read can be read by anything that runs on the
runner while the job that holds it runs, and a plain repository secret is open to every workflow
on every branch.

`build.yml`, which makes the release candidate, runs no tests; CI (`build-stu.yml`) does. An
owner has to be able to tell which version a speaker runs.

## Decision

### One release

SoundTap ships one version, recorded in `os/VERSION`, as a GitHub release titled
`SoundTap X.Y.Z` with tag `vX.Y.Z`. The release carries the production STU
`SoundTap-X.Y.Z.stu` ([ADR 0008](0008-one-universal-stu.md)), with `-sources.tar`, `.cdx.json`
and `.sha256` beside it, and the preview STU `SoundTap-X.Y.Z-preview.stu` with its own
`.sha256` and `.sig`, the only package the preview models install from
([ADR 0133](0133-more-soundtouch-models-from-stock.md)). Both are signed `kind=core`. soundtapd
ships only inside the image: a release updates the whole system and reboots into the other
slot; a manual firmware upload remains available with a physical press. The Home Assistant
update entity ([ADR 0110](0110-mqtt-bridge.md)) reports and installs the release.
The API promise in [ADR 0108](0108-http-api-compatibility-for-1-0.md) begins with 1.0.0.

0.1.0-alpha.22 is the last `os-v` release and reads both tag forms; it is never withdrawn,
since older speakers read only the first page of 100 releases and reach later ones through it.

"SoundTap" alone is the product; "soundtapd" is not shown to users.

### The version lives in the repository

A release is cut by raising `os/VERSION` in a PR; `release.yml` reads it, takes no version
input, and refuses a tag that already exists. Every build says what it is: the image writes the
version to `/etc/soundtap/os-version` and `/etc/os-release` and stamps soundtapd with it; a plain
`go build` says `dev`. Release notes come from `tools/release/notes.py`.

Each image also ships `/etc/soundtap/os-api`, one integer from the same file soundtapd embeds,
and soundtapd refuses to start on an image whose level is lower than the one it was built for.
soundtapd and its image come from the same commit, so this matters only for a soundtapd built
from another commit on a development image.

### What a release may publish

`release.yml` starts with a `ci-passed` job: it looks for a successful `build-stu.yml` run on
`main` on the commit being released, and a commit CI has not passed on is not published. The
same job refuses a commit whose README screenshots were not made from the released UI
([RELEASING.md](../../RELEASING.md#steps)).

A release publishes a production candidate built by `build.yml` on a hosted runner from an
empty Buildroot output tree; only the download directory, the toolchain and the compiler cache
may carry over, governed by pinned source hashes and ccache's input keys
([ADR 0011](0011-one-buildroot-pipeline.md)). That is what "cold" means here: a fresh output
tree, not an empty compiler cache. `build.yml` records the commit and profile next to the
candidate, which is already named for the version it would be released as; `release.yml`
requires that commit to be the release commit, the profile to be `production`, and the
checksum, package structure, sources and SBOM to pass their gates.

### Signing happens in the `release` environment

`release.yml` publishes a **draft** with the assets and their `.sha256`; drafts are invisible
to speakers. `release.yml` never sees the release key. One workflow does: `sign.yml`, whose
single job runs in the GitHub Actions environment `release`. The release key, encrypted under
its passphrase, and the passphrase are that environment's secrets (`SOUNDTAP_RELEASE_KEY`,
`SOUNDTAP_RELEASE_KEY_PASSPHRASE`), and the environment's deployment branches are limited to
`main`, so a workflow on any other branch, a pull request or a fork gets neither. The job also
refuses any ref but `main` itself before it reads the key.

`sign.yml` is dispatched with the tag and `publish` (default false). It writes the key to a
private file under the runner's temporary directory, hands openssl the passphrase through the
environment (`-passin env:`), and runs `tools/release/sign-release.sh <tag>`: it downloads the
draft, checks the digest, signs it with `tools/release/sign.sh` and uploads `<asset>.sig`. The
key file is removed whether or not signing succeeded. The release stays a draft while the
maintainer installs the signed asset on their own speakers through the upload route an owner
uses; a second dispatch with `publish=true` signs again, which writes the same `.sig` (an
ed25519 signature is deterministic), and then runs `sign-release.sh --publish <tag>`, which
makes it public (a release as latest) only when the draft's `.sig` states that tag's kind,
version and digest. The tag is validated before use and every input reaches the shell through
the environment. `release.yml` calls `sign.yml` for an alpha right after the draft is made,
never with `publish`, and with `secrets: inherit`: GitHub hands a called workflow no secret
otherwise, its own environment's included, while `release.yml`'s own jobs still read none. A
release is signed by dispatching it.

A release `X.Y.Z` is signed only against its four hardware reports, committed with their
evidence files in `releases/vX.Y.Z/` on `main` (an alpha needs none). They land in a PR after
`release.yml` made the draft, so the release's own commit is unchanged.

A report is the candidate's own evidence, taken over the HTTP API: the candidate is a production
image without SSH ([ADR 0119](0119-no-ssh-in-production.md)), tested in closed speakers, so no
serial console is captured. The support archive (`GET /api/debug?download=1`, one press on the
speaker) gives the kernel log, soundtapd's log, the mounts, the network and the WLA's board
configuration; the serial log is the candidate's previous-boot kernel console as ramoops kept it
(`last-boot/console-ramoops-0`, from an archive taken after a warm reboot). A console capture
still serves where someone has one, named by its source. Every model's recovery and rollback
checks are the ones a closed speaker can run: the USB stick at power-on (`usb-recovery`,
[ADR 0130](0130-usb-stick-recovery.md)) and the boot-count rollback over HTTP
(`bootcount-rollback`, `tools/hil/rollback-check.sh`, [ADR 0010](0010-ab-slots-boot-confirm-rollback.md)).
`tools/release/hardware_report.py` writes each report from the tester's results and that
archive and checks it as `release_approval.py` does.

`sign.sh` refuses a key whose public half is not `release.PublicKey`, and for a production
signature a key that opens without a passphrase, so the key secret alone cannot sign a release;
an alpha (bench) signature may use a plain key. CI checks fail if `release.yml` mentions the
key, `sign.sh` or a secret other than that inheritance, or if `sign.yml` leaves its environment,
its `main`-only check, the removal of the key file or its pinned actions. The reserve release
key is not in GitHub: it stays offline until a rotation makes it the active key, and then
replaces the secret ([RELEASING.md](../../RELEASING.md#release-keys)).

A published release is withdrawn by a `Withdrawn: <reason>` line in its notes; soundtapd
handles it as if it were not there ([RELEASING.md](../../RELEASING.md#withdrawing-a-release)).

### Alphas: prereleases before the hardware approval

A version may carry one prerelease suffix, `X.Y.Z-alpha.N`, in `os/VERSION`: N is a positive
number of at most nine digits without a leading zero, and no other suffix is a version.
Versions order by semver precedence, an alpha before the release of its number:
`0.1.0-alpha.1 < 0.1.0-alpha.2 < 0.1.0 < 0.1.1-alpha.1`. soundtapd (`release.Version`), the
signed statement ([ADR 0048](0048-signed-updates.md)) and the release tooling read this one
grammar. An "alpha" is a kind of release; the alpha *profile* of
[ADR 0011](0011-one-buildroot-pipeline.md) is unrelated: an alpha is always a production
candidate, never an image with SSH.

An alpha goes the route of a release: CI on its commit, the production candidate `build.yml`
built from that commit with its checksum, package structure, sources and SBOM, its own
`CHANGELOG.md` section, the release key under profile `production`, and the maintainer's own
speakers before it is published. Two things differ:

- `release.yml` creates its draft as a GitHub **prerelease**, and `sign-release.sh --publish`
  publishes it as a prerelease, never as latest.
- `sign-release.sh` signs an alpha without the four per-model hardware reports, and says so
  when it signs; reports given for an alpha are still checked. A release `X.Y.Z` needs all
  four, unchanged.

What a speaker is offered: a release (no suffix, and not marked prerelease on GitHub) is
offered to every speaker; a prerelease (an alpha, or any release GitHub marks as a prerelease)
only to a speaker that runs an alpha. So a speaker on a release is never offered an alpha, by
the Updates page, Home Assistant or MQTT; a speaker on an alpha is offered the highest newer
alpha or release, and leaves the alpha line by itself once a release is out. Uploading a
package is unchanged: any package, alphas included, with the press on the speaker
([ADR 0048](0048-signed-updates.md)). The first-install feed and the installer page may name an
alpha while no release is out ([RELEASING.md](../../RELEASING.md#the-first-install-feed)).

Alternatives that lost:

- **A separate app release beside the system (two lanes)**: soundtapd with the UI was released
  on its own, installed into `/mnt/nv` with its own rollback, against a level contract with the
  image. One release gives every update one path and one version.
- **Separate repositories per layer (Home Assistant style)**: every cross-layer change would
  become several synchronised PRs, for a one-person project with no separate teams.
- **Running the tests again inside `release.yml`**: a second copy of the CI steps drifts from
  the first.
- **The version as a workflow input**: the candidate is built before the release, so the build
  cannot know a number typed in later.
- **`git describe` versions**: unreleased builds would carry names like `v0.1.0-12-gabc`, and
  the first build of a release would not know its own tag.
- **The key as a repository secret**: every workflow on every branch, a pull request's
  included, could read it. An environment limited to `main` gives it to the one job that signs.
- **Signing offline on the maintainer's machine**: the key never reached GitHub, but every
  signature waited on one machine and one person at it, and that machine held the key and its
  passphrase in the same place as everyday work. A protected environment keeps the key
  encrypted at rest, out of every other job, and leaves a logged run for each signature.
- **Alphas from the alpha profile, or signed with a bench key**: the alpha profile has root
  SSH, and a bench signature is not a release: no route that fetches a release takes it.
- **A prerelease switch in `release.yml` or on the speaker**: the version decides, so the tag,
  the draft, the signed statement and what a speaker is offered cannot disagree.

## Consequences

- Cross-layer changes stay one PR, reviewed, tested and shipped together.
- Every update is the STU and a reboot into the other slot.
- Speakers that used only Home Assistant had to install the first combined release from their
  Updates page, because their older software checked the old app release feed.
- A release needs a version bump first; forgetting it fails the release rather than reusing a
  number.
- The published bytes are the tested bytes under the same name, and release hardware tests
  apply to the exact production candidate, including its cache inputs. A cache-free comparison
  is separate evidence (the reproducibility check of [ADR 0011](0011-one-buildroot-pipeline.md)).
- A release waits for CI on `main` to finish for that commit; a commit without a successful push
  run (for example one whose run a newer push cancelled) has to be run again before it can be
  released.
- Every release needs manual steps by the maintainer (dispatch the signing, install on the bench
  speakers, dispatch the publishing); until they are taken nothing ships. The steps are in
  [RELEASING.md](../../RELEASING.md).
- The release key is in GitHub. Whoever can run a workflow on `main` in the `release`
  environment can sign: anyone who can push to `main` or change `sign.yml` there, and GitHub
  itself. Branch protection with code-owner review of the workflows and an optional required
  reviewer on the environment narrow that; a leak is answered by the rotation of
  [RELEASING.md](../../RELEASING.md#release-keys). The job's code runs with the key in reach:
  its actions are pinned by commit and it checks out the repository without a token.
- The hardware reports of every release are public, in `releases/`, as tested.
- Bench builds are signed with the release key under profile `alpha`. An upload takes such a
  statement as a signature on any image; no route that fetches a release takes it
  ([ADR 0048](0048-signed-updates.md)).
- An alpha has no hardware approval: an owner who installs one runs software whose hardware
  checklist has not passed on every model. Its notes say so, and no speaker on a release moves
  onto one by itself.
- Speakers find releases at `stein155/soundtap` (`update.Repo`) anonymously, so the repository
  must stay public for them to see any.

## Code

- `os/VERSION`, `tools/release/notes.py`; `os/board/image/post-build.sh`:
  `/etc/soundtap/os-version` and `os-release`; `os/package/soundtapd/soundtapd.mk`: the version
  stamp and the level file.
- `app/internal/osapi/osapi.go` and `app/cmd/soundtapd/main.go:checkOSAPI`: the level check.
- `app/internal/web/about.go:osBuild`: the version `/api/version` reports;
  `app/frontend/src/lib/version.ts`: the label the UI shows.
- `app/internal/release/version.go`: `release.Version`, the version grammar and its order;
  `app/internal/update/update.go`: `offered` (what a speaker is offered), `tagVersion` and
  `coreAsset` (both tag forms), `update.Repo`, `update.WithdrawnMarker`.
- `.github/workflows/release.yml`: the `ci-passed` gate, the candidate checks, the drafts and
  the call that signs an alpha; `tools/ci/run-build.sh`: the candidate named for its version,
  with its commit and profile.
- `.github/workflows/sign.yml`: signing and publishing in the `release` environment;
  `tools/release/sign-release.sh`, `tools/release/sign.sh`, `release.PublicKey`.
- `os/tests/build/test_release_workflows.py`: names from the VERSION file, the gate, no key in
  `release.yml`, and `sign.yml`'s steps run against a stub.
