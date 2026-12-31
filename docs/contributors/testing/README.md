# Test map

What is tested, where the tests live, and how to run them. `make test` runs
`test-go`, `test-go-race`, `test-web`, `test-e2e`, `test-shell` and `test-bco`;
it needs no speaker or built image. The direct npm command below runs on the host;
other commands may use Docker.

```sh
make test
make test-go      # Go: the daemon soundtapd (app/); make test-go-race runs its tests under -race, make test-go-386 as 32-bit code
make test-web     # the web UI (app/frontend)
make test-e2e     # the web UI end to end: Playwright against the demo speaker (docs/tools)
make test-shell   # Python and shell tests in os/tests/<subject>/ and recovery/tests/ (make test-python, make test-firewall)
make test-bco     # C: the ST20 network chip: its app (bco/app/tests/), the WiLD core (bco/wild/fw/tests/), the first stage; the recovery loader (recovery/loader/)
make lint-rust    # the desktop app's Rust (app/desktop/src-tauri): rustfmt, clippy and cargo test
npm run typecheck:desktop  # in app/frontend: the desktop modules of the web UI; enforced by make test-web
npm run build:desktop      # in app/frontend: the desktop app's bundle (no Tauri); also run by make test-web
make vuln         # known vulnerabilities: govulncheck (Go) and npm audit (UI), against today's databases
tools/ci/run-ci.sh  # make test, make vuln and make lint, side by side, as CI runs them
```

CI calls the same entry points: each job of `build-stu.yml` runs one step of
`tools/ci/run-ci.sh` (`web`, `go`, `go-386`, `go-race`, `python`, `firewall`, `bco`, `vuln`; `lint` runs
as the three jobs `lint-quick`, `lint-c` and `lint-rust`, and `e2e` as four jobs, each with one
part of the tests in `E2E_PART`). Pull requests that change OS build inputs also run a separate
OS image, package and install gate. Without arguments the script runs every
step side by side, each into `output/ci/<step>.log` (the web build goes to a scratch directory,
not the Go embed directory), so a run takes as long as its slowest step, not the sum.
`make lint` is separate from `make test` and includes `cargo test` alongside formatting and static analysis.
`tools/ci/run-build.sh` builds the image and the package and runs the install gate and the [boot test](boot-test.md), in Build, in
the OS build of a pull request and on a build host ([ADR 0011](../../decisions/0011-one-buildroot-pipeline.md)).

| Part of the product | What is tested | Where the tests live | Command |
| --- | --- | --- | --- |
| Web UI | Components, hooks and pages; lint, types, production build and its size budget; Chromium end to end against the demo speaker (launch screen, Wi-Fi setup, reconnect, update screen, now playing, PWA, touch) | `app/frontend/src/` (a `*.test.ts(x)` beside each component), `app/frontend/scripts/` (budget), `app/frontend/e2e/` (e.g. [`launch.spec.mjs`](../../../app/frontend/e2e/launch.spec.mjs), [`update.spec.mjs`](../../../app/frontend/e2e/update.spec.mjs)) | `make test-web`, `make test-e2e` |
| API | Every HTTP route of soundtapd: status codes, JSON shape, access rules, the confirm-on-speaker hold, the OpenAPI spec and the recorded stable contract | `app/internal/` (`web`, `web/firmware`, `web/apierror`, `osapi`, `safehttp`): [`openapi_test.go`](../../../app/internal/web/openapi_test.go), [`api_contract_test.go`](../../../app/internal/web/api_contract_test.go) | `make test-go` |
| Playback | Source lifecycle, decoder and preemption, standby, volume and mute order, multiroom ownership and sync, track boundaries, display and keypad timing | `app/internal/` (`speakerstate`, `audio`, `player`, `multiroom`, `snapcast`, `upnp`, `bluez`, `icy`, `hw`, `panel`, and others), `app/cmd/`, `app/oled/`, `screen/testdata/`, `os/tests/playback/` | `make test-go`, `make test-shell` |
| Settings | Atomic persistence, restart, stock import and reset of settings, presets, favourites and recents | `app/internal/` (`settings`, `store`, `favorites`, `recent`, `atomicjson`, `radiobrowser`), `app/cmd/`: [`load_test.go`](../../../app/internal/settings/load_test.go) | `make test-go` |
| State across updates | Every release's `/mnt/nv` fixtures load without loss and save again; after a rollback the older build leaves newer files alone ([state contract](../nv-state.md)) | `app/cmd/`: [`nvstate_test.go`](../../../app/cmd/soundtapd/nvstate_test.go); `app/internal/` (`web/nvstate_test.go`, `wifi`); `os/tests/boot/` | `make test-go`, `make test-shell` |
| Boot and init script | Init supervision, rollback, model detection, boot confirmation and boot count, the U-Boot environment formats, bootloader and recovery checks, the init script's functions run with stub commands | `os/tests/boot/` (e.g. [`test_lock_modules.py`](../../../os/tests/boot/test_lock_modules.py)); `app/cmd/`; `app/internal/` (`ubootenv`, `release`, `web`, `flash`): [`writers_test.go`](../../../app/internal/ubootenv/writers_test.go) | `make test-shell`, `make test-go` |
| Wi-Fi | The Wi-Fi manager against a fake wpa_supplicant socket: join, security per network type ([ADR 0136](../../decisions/0136-every-network-stock-joined-and-wpa3.md)), fallback, the setup AP, the LAN filter | `app/internal/` (`wifi`, `wpactrl`, `lanfilter`, `speakerstate`, `bco`): [`manager_internal_test.go`](../../../app/internal/wifi/manager_internal_test.go); `app/cmd/`; `os/tests/wifi/` | `make test-go`, `make test-shell` |
| soundtapd's user and the root helper | soundtap-root ([ADR 0066](../../decisions/0066-production-hardening.md)) over a real socket with fake hardware: what it runs, what it refuses, who may ask | `app/internal/` (`rootd`, `childproc`, `web/firmware`): [`server_internal_test.go`](../../../app/internal/rootd/server_internal_test.go); [`test_soundtapd_user.py`](../../../os/tests/boot/test_soundtapd_user.py) | `make test-go`, `make test-go-race`, `make test-shell` |
| ST20 network chip (BCO) | The chip's app ([ADR 0031](../../decisions/0031-bco-network-card.md)): WPA2 and PMF handshakes against known answers, management frames, join and management dispatch, the WiLD core; the Go side that flashes and drives it | `bco/app/tests/` (e.g. [`wpa_test.c`](../../../bco/app/tests/wpa_test.c), [`mgmt_test.c`](../../../bco/app/tests/mgmt_test.c)), `bco/wild/fw/tests/`, `os/tests/hardware/`, `app/internal/` (`bco`, `web`) | `make test-bco`, `make test-shell`, `make test-go` |
| Installer and STU | `install.sh` and `install.ps1` against fake speakers, the supported-model table, STU parsing, flashing and updating in Go | `os/tests/installer/` (e.g. [`test_installer_follow.py`](../../../os/tests/installer/test_installer_follow.py)); `app/internal/` (`stu`, `flash`, `install`, `update`, `release`, `web/firmware`, `modeltable`), `app/cmd/` | `make test-go`, `make test-shell`. With a built STU: the [install gate](install-gate.md) (`os/tests/installer/nandsim-install-test.sh`, `rootfs-run-test.sh`) |
| Build and rootfs | Workflow placement, CI entry points against a fake tree, package and image pins, the kernel size budget, rootfs and STU policy checks | `os/tests/build/` (e.g. [`test_ci_entry.py`](../../../os/tests/build/test_ci_entry.py), [`test_rootfs_check.py`](../../../os/tests/build/test_rootfs_check.py)); `make legal-info` checks `soundtap-inputs/` | `make test-shell`. After `make os`: `make image-check`, and with network `make sbom os-cves` (every Build); two full builds: `make repro-check` |
| Docs and licences | Links and anchors, ADR index and code references, licences and REUSE, and no maintainer identifiers in the public tree | `os/tests/docs/` (e.g. [`test_doc_links.py`](../../../os/tests/docs/test_doc_links.py)) | `make test-shell` |
| Hardware | Offline validation of hardware reports and evidence; the recovery tools against a fake board; the bench scripts against a fake speaker; per-model measurements by hand | [hardware test](../../hardware/hardware-test.md), `os/tests/hardware/` ([`test_hardware_report.py`](../../../os/tests/hardware/test_hardware_report.py)), `recovery/tests/` ([`test_soundtap_recovery.py`](../../../recovery/tests/test_soundtap_recovery.py)), `recovery/loader/` (C), `tools/hil/` ([layer 3](install-gate.md#layer-3-hardware-in-the-loop-by-hand)) | By hand; `make test-shell`; the loader's C tests in `make test-bco` |

Tests of the init script run its functions rather than search its text: `os/tests/boot/init_script.py`
sources it with `SOUNDTAP_INIT_LIB=1` (so it does not boot), puts stub commands first on `PATH`,
records their calls and points the script's state paths into a temp directory; the script's calls
to itself (`save-log`, `save-clock`) go to a stub through `INIT_SCRIPT`.

The script itself holds only its paths and `main`; each boot step lives in a module under
`os/overlay/opt/soundtap/init/` (`early.sh`, `watchdog.sh`, `storage.sh`, `audio.sh`,
`network.sh` and so on), which it sources from `/opt/soundtap/init` before `main` runs. A test
sources them from the tree: `SOUNDTAP_INIT_LIB_DIR` points there, and only counts beside
`SOUNDTAP_INIT_LIB=1`. `os/tests/boot/test_init_modules.py` holds the shape the boot relies on
(each module sourced once, defining only, every step of `main` a function), and
`test_init_<module>.py` runs a module's functions. A check that reads what the boot does
(`rootfs_check.py`, the tests that read the script as text) reads it through
`os/support/init_source.py`, which puts each module in place of the line that sources it;
`make lint-shell` runs shellcheck on that one text and names each finding by its module's own
file and line.

`tools/ci/run-ci.sh` and `tools/ci/run-build.sh` are the entry points CI and a build host call.
`os/support/` holds what the image build, `make stu` and `make image-check` call and the
tests exercise, but which are not tests themselves: the STU, rootfs, kernel-config and
bootloader checkers and the reproducibility check. `tools/ci/` holds the CI helpers besides
the two entry points: the repository lints (licences, image pins, the shell-script list),
`buildroot-reuse.sh` and the fake speaker
the bench-script tests use. `os/tests/fixtures/` holds recorded hardware evidence.
A new test file goes into one of the directories above; `os/tests/docs/test_test_map.py`
fails when a test file sits in a directory this table does not list.

## Contract tests and their limits

- API/UI deadlines and limits: `app/internal/web/ui_contract_internal_test.go`.
- JSON/OpenAPI and generated frontend types: `app/internal/web/openapi_schema_test.go`,
  `types_contract_test.go` and `npm run api-types` / `npm run typecheck`.
- Setup network constants: one definition in `app/internal/wifi` (`APAddress`, `APFallback`,
  `MaxSSIDBytes`), which `speakerstate` uses for what the API and the panel name.
- Goroutines: `app/internal/safego/lint_test.go` parses `app/internal` and fails on a bare
  `go` statement; every goroutine there starts through `safego.Go` (ADR 0052).
- Untrusted input: every parser of what arrives from outside has a Go fuzz test (`func FuzzX`
  in a `fuzz_test.go` or `*_fuzz_test.go` beside it): the STU (`stu`), the `.sig` statement
  (`release`), the U-Boot environment copies, fw_printenv text and the
  fw_setenv script (`ubootenv`), SSDP, the device description, Browse answers, DIDL-Lite and
  UPnP times (`upnp`), the ICY stream title (`icy`), Spotify's search answers
  and its show and episode answers (`spotify`), podcast feeds, picks and the household's
  podcast list (`podcasts`), the household's scenes (`scenes`), wpa_supplicant's answers
  (`wpactrl`), the ST20 network chip's shell answers and stock log (`bco`), the kernel, root
  filesystem and bootloaders of an uploaded package (`flash`, `install`), the ST300's LPM frames
  (`lpm`) and the environment script and host name soundtap-root takes from soundtapd
  (`rootd`). Each asserts a property (no panic, a round trip, a cap, a host or scheme it must
  keep), not only that it returns. `go test` runs the seed corpus, with any input a fuzzer once
  found under `testdata/fuzz/`; `make fuzz FUZZ="./internal/<pkg> FuzzX"` searches further for
  seven minutes and runs what it kept as 32-bit code too, as the speaker is. The recovery tool's
  `.stu` reader gets packages that are wrong behind right CRCs (`recovery/tests/test_stu_fuzz.py`;
  a few hundred in `make test-python`, `SOUNDTAP_FUZZ_SECONDS=N` for longer), and the installer's
  reader of stock's update stream has a libFuzzer harness (`os/tests/installer/fuzz/`). The Fuzz
  workflow (`fuzz.yml`, once a week on main at the weekend, and by hand) runs every one of them
  side by side.
- D-Bus: `app/internal/dbustest` is a message bus for tests. The fake BlueZ (`bluez`,
  `btctl`) and the fake avahi-daemon (`mdns`) are godbus connections on it, so both sides
  exchange real D-Bus messages; `sysbus` tests the handshake timeout and the signal queue.
- MQTT: `app/internal/mqtt` and `mqttbridge` run against brokers written from the
  specification in the tests, so they check the bytes Paho sends, the reconnect after a lost
  connection included.
- Licences: `os/tests/docs/test_go_licenses.py` runs the Go module check
  (`tools/ci/go_licenses.py`) against fake module caches and checks that every row of
  `NOTICE.md`'s Go module table is a module in `app/go.mod`. `make lint-go-licenses` reads
  the real modules' licence files from the module cache, as `make lint-npm-licenses` checks
  the frontend's bundle.
- Documentation: `os/tests/docs/test_doc_links.py` checks inline relative links, heading
  anchors, the `docs/*.md` pages named in code (Go, C, shell, Python, TypeScript, DTS) and
  evidence bookkeeping for Observed compatibility cells. It checks that a source
  or explicit gap is present, not whether the claimed physical behaviour is true.
  `os/tests/docs/test_hardware_open_counts.py` keeps each per-model heading of the hardware
  checklist's open list equal to its `open` rows, and `os/tests/docs/test_tested_page.py` keeps
  [what we tested](../../hardware/tested.md) equal to the release checklist; `os/tests/docs/test_adr_index.py` keeps
  the ADR index's titles equal to the files' own, and `os/tests/docs/test_adr_code_refs.py`
  checks that the code an ADR, a hardware page or a contributor page cites (paths,
  `pkg.Symbol`, `path/file.go:Symbol`, a symbol linked to its file) exists; its allow-list
  of older broken references only shrinks.
  `os/tests/docs/test_adr_numbers_in_code.py` fails on a tracked file that cites the number of
  an ADR that does not exist (a deleted one).
  `os/tests/docs/test_root_pages.py` runs the docs site's hook that brings the README,
  CHANGELOG, RUNBOOK and SECURITY pages onto the site, and holds the landing page to every web UI
  language, each with all of the English texts translated. `os/tests/docs/test_public_tree.py` keeps the
  maintainer's serials, MACs, home network and build host out of every tracked file (it
  holds them as SHA-256 digests only), and commit hashes, pull request numbers and pointers to
  the old history out of the Markdown and the text files the image ships (`os/overlay/`,
  `os/board/`, patches aside): the public repository starts from one commit.

A limit shared by two code paths needs a named constant on each side and a contract check.
Keep individual regressions and their history beside the tests; this map lists coverage and
entry points rather than every test name.

Some contracts inspect text (DTS/config values, build pins, shell interfaces and documentation).
They can detect drift but cannot prove execution or hardware behaviour, so each such test says in
its docstring why text is the right tool (a pin, an absence, a constant shared across languages,
a switch only a cross build runs). Prefer exercised code
with fake commands/partitions where possible; the init-script harness and offline C installer
are examples. The [install gate](install-gate.md) describes what each test layer can establish.

For speaker-side audio diagnostics, use the [hardware checklist](../../hardware/hardware-test.md#audio-start-order-on-a-speaker).

## Tests that need more than a checkout

- A built image (`make os`): `make image-check`, and the [install gate](install-gate.md)
  (`os/tests/installer/nandsim-install-test.sh`, `os/tests/installer/rootfs-run-test.sh`). The
  rootfs run executes in every Build and in a pull request's OS build; the simulation runs on
  all four models and three previews in every Build of `main`. See the gate for its limits.
- Two full builds: `make repro-check` builds the tree twice from an empty `output/os` and
  compares the images and the STU (`os/support/repro_compare.py`); `reproducible.yml` runs it
  weekly ([ADR 0011](../../decisions/0011-one-buildroot-pipeline.md)). Only that run proves the
  build reproducible; the unit tests prove the comparison.
- A speaker: the [hardware test](../../hardware/hardware-test.md), by hand, with explicit permission for that test.
