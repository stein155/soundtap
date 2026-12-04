# Tools

Host tooling. Nothing here goes into the image or the STU
([ADR 0040](../docs/decisions/0040-repository-layout.md)). Build-time checkers and the U-Boot
environment code the installer must match live in `os/support/`, not here.

## `ci/`: what CI runs

| Tool | What it does |
| --- | --- |
| `run-ci.sh` | The checks of every pull request, by step: `make lint`, `make test`, `make vuln`. |
| `run-build.sh` | Builds Core, packages the STU and runs the install gate (`os stu run gate`). |
| `buildroot-reuse.sh` | Decides how much of a previous Buildroot tree a build may keep. |
| `fake_speaker.py` | A fake speaker that the `hil/` scripts are tested against. |
| `go_licenses.py`, `npm_licenses.py`, `license_hashes.py` | Licence checks for Go modules, npm packages and local packages ([ADR 0124](../docs/decisions/0124-third-party-code.md)). |
| `image_pins.py` | Every container image is pinned by digest. |
| `shell_scripts.py` | Lists the tracked shell scripts for `make lint-shell`. |

## `dev/`: the developer loop

| Tool | What it does |
| --- | --- |
| `dev.sh` | `make dev`: soundtapd on the simulated speaker with the Vite dev server. |
| `swap-soundtapd.sh` | Builds this tree's soundtapd and swaps it on a bench speaker in seconds with a paired client's token, or rolls it back. |

## `hil/`: a speaker on the bench, by hand

Through the HTTP API, with the speaker's owner at the speaker for every press
([install gate, layer 3](../docs/contributors/testing/install-gate.md#layer-3-hardware-in-the-loop-by-hand)).
No automated job runs these ([ADR 0117](../docs/decisions/0117-no-automated-speaker-install.md)).

| Tool | What it does |
| --- | --- |
| `install-candidate.sh` | Installs a signed STU and proves the speaker came up. |
| `install-app.sh` | Replaces only soundtapd, without a Core install or a reboot. |
| `rollback-check.sh` | Proves the boot-count rollback ([ADR 0010](../docs/decisions/0010-ab-slots-boot-confirm-rollback.md)). |
| `boot-soak.sh` | Repeated installs and boots, without sound. |
| `lib.sh` | What the scripts share. |

## `release/`: making a release

The order is in [`RELEASING.md`](../RELEASING.md).

| Tool | What it does |
| --- | --- |
| `dry-run.sh` | Every pre-publish check on one machine, stopping before anything is published. |
| `changelog.py`, `notes.py`, `screenshots.py` | The changelog section, the release notes and the README screenshots. |
| `os_cves.py` | Known CVEs of the packages in Core, from the SBOM. |
| `release_approval.py`, `hardware_evidence.py`, `release_gate.py` | Refuse to sign without passing hardware reports for every model against the exact asset. |
| `hardware_report.py` | Write one model's hardware report and its redacted evidence from the tester's results, the candidate and the speaker's support archive, checked as `release_approval.py` checks it. |
| `sign-release.sh`, `sign.sh` | Signs a draft and publishes it; `sign.yml` runs them in the `release` environment, the one place the release key is ([RELEASING.md](../RELEASING.md#the-release-environment)). |
| `feed_check.py`, `mock_update_server.py` | The first-install feeds (the supported models, and the preview models with `--preview`), and a stand-in for Bose's updater in tests. |

The developer recovery tools (NAND backup, the ROM-USB loader and restore) have their own component, [`recovery/`](../recovery/README.md).

