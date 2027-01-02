# Tools

Host tooling. Nothing here goes into the image or the STU
([ADR 0040](../docs/decisions/0040-repository-layout.md)). Build-time checkers and the U-Boot
environment code the installer must match live in `os/support/`, not here.

## `ci/`: what CI runs

| Tool | What it does |
| --- | --- |
| `run-ci.sh` | The checks of every pull request, by step: `make lint`, `make test`, `make vuln`. |
| `run-build.sh` | Builds the system and packages the STU (`os stu` by default); `run gate boot` adds the install gate and the [boot test](../docs/contributors/testing/boot-test.md). |
| `buildroot-reuse.sh` | Decides how much of a previous Buildroot tree a build may keep. |
| `fake_speaker.py` | A fake speaker that the `hil/` scripts are tested against. |
| `go_licenses.py`, `npm_licenses.py`, `license_hashes.py` | Licence checks for Go modules, npm packages and local packages ([ADR 0124](../docs/decisions/0124-third-party-code.md)). |
| `image_pins.py` | Every container image is pinned by digest. |
| `shell_scripts.py` | Lists the tracked shell scripts for `make lint-shell`. |
| `python_tests.py` | Runs the Python tests in `os/tests` and `recovery/tests`, one process per test class. |
| `todo_lint.py` | Our own code carries no open to-do marker. |
| `android-discovery.mjs` | Speaker discovery of the Android app across two simulated LANs, in an emulator (`android-discovery.yml`). |
| `apps-smoke-android.mjs`, `apps-smoke-desktop.mjs` | Smoke tests of the Android app (emulator phone and TV, with the home screen widgets) and of the desktop app (Linux, through `tauri-driver`) against the demo speaker (`apps-smoke-android.yml`, `apps-smoke-desktop.yml`). |

## `dev/`: the developer loop

| Tool | What it does |
| --- | --- |
| `dev.sh` | `make dev`: soundtapd on the simulated speaker with the Vite dev server. |
| `mrp-relay-stall/` | A Home tile relay client that stops answering does not stall AirPlay for other senders (shairport-sync patch 0009), in a container. |
| `nqptp-send-fail/` | A failed control message to NQPTP does not end shairport-sync (patch 0014), in a container. |
| `snapserver-stall/` | A stall of snapserver's pipe reader leaves no lasting backlog in the tap (snapserver patch 0001), in a container. |
| `snapserver-hello/` | Clients with a huge host name or a burst of made-up ids do not grow snapserver's status past what soundtapd reads (snapserver patch 0004), in a container. |
| `raop-receiver/` | The AirPlay sender for speakers of other makers plays into an unpatched shairport-sync, every sample unchanged, in containers: classic (`make raop-check`) and AirPlay 2 with its PTP clock daemon (`make raop-check-airplay2`). |
| `snapserver-backlog/` | A client that stops reading for 3 s gets at most 300 ms of audio too late to play after it, and its time reply ahead of the rest (snapserver patch 0007), in a container. |
| `snapclient-timesync/` | A time sync reply that comes 4 s late does not make snapclient reconnect, slow quick syncs stay out of its clock, and a clock that has none still takes a slow first reply (snapclient patch 0006), in a container. |
| `snapclient-resync/` | A follower's latency change does not click (snapclient patch 0003), and a 1 ms walk step does not hard sync, in a container. |

## `hil/`: a speaker on the bench, by hand

Through the HTTP API, with the speaker's owner at the speaker for every press
([install gate, layer 3](../docs/contributors/testing/install-gate.md#layer-3-hardware-in-the-loop-by-hand)).
No automated job runs these ([ADR 0117](../docs/decisions/0117-no-automated-speaker-install.md)).

| Tool | What it does |
| --- | --- |
| `install-candidate.sh` | Installs a signed STU and proves the speaker came up. |
| `rollback-check.sh` | Proves the boot-count rollback ([ADR 0010](../docs/decisions/0010-ab-slots-boot-confirm-rollback.md)). |
| `boot-soak.sh` | Repeated installs and boots, without sound. |
| `lib.sh` | What the scripts share. |

## `release/`: making a release

The order is in [`RELEASING.md`](../RELEASING.md).

| Tool | What it does |
| --- | --- |
| `dry-run.sh` | Every pre-publish check on one machine, stopping before anything is published. |
| `changelog.py`, `notes.py`, `screenshots.py` | The changelog section, the release notes and the README screenshots. |
| `os_cves.py` | Known CVEs of the packages in the system image, from the SBOM. |
| `draft.sh`, `build-wait.sh` | The bash of `release.yml`'s draft step and of `release-all.yml`'s wait for the production Build. |
| `release_guard.py` | Refuses a release that GitHub would refuse or that would meet a stranded draft. |
| `release_approval.py`, `hardware_evidence.py`, `release_gate.py` | Refuse to sign without a hardware report for every model against the exact asset, each check passed or accepted with a known limit (listed apart, never as a pass). |
| `hardware_report.py` | Write one model's hardware report and its redacted evidence from the tester's results, the candidate and the speaker's support archive, checked as `release_approval.py` checks it. |
| `sign-release.sh`, `sign.sh` | Signs a draft and publishes it; `sign.yml` runs them in the `release` environment, the one place the release key is ([RELEASING.md](../RELEASING.md#the-release-environment)). |
| `feed_check.py`, `mock_update_server.py` | The first-install feeds (the supported and untested models, and the preview models with `--preview`), and a stand-in for Bose's updater in tests. |

The developer recovery tools (NAND backup, the ROM-USB loader and restore) have their own component, [`recovery/`](../recovery/README.md).

