# SoundTap app

`soundtapd` is the speaker application: JSON API, embedded React UI, TuneIn player,
speaker state, presets, buttons, LEDs, display and source control. It runs without BoseApp.

## Test

From `app/`:

```sh
go vet ./...
go test ./...
cd frontend
npm ci
npm run typecheck
npm test
npm run build
```

From the repository root, `tools/ci/run-ci.sh go web` runs the same in pinned containers. Go
modules must be pure Go (soundtapd builds with `CGO_ENABLED=0`) and follow the dependency rules
in [CONTRIBUTING.md](../CONTRIBUTING.md#ground-rules); `make lint-go-licenses` checks their
licences.

## Runtime rules

- State belongs under the configured home (`/mnt/nv/soundtap` on hardware).
- Persistent writes must be atomic and must not mutate memory before disk success.
- Network handlers need bounded reads, timeouts and trust-boundary validation.
- User input is data, never shell syntax.
- The model's primary HTTP listener must bind; secondary listeners are optional.
- Hardware goroutines must remain cancellable and report unavailable devices.
- Frontend output is generated into `internal/web/dist` and embedded by Go.

The rules for touching hardware are in [the contract](../CONTRIBUTING.md#the-contract). The
hardware facts the code must respect are in the per-model hardware contracts it links
([ST10](../docs/hardware/st10/hardware-contract.md), [ST20](../docs/hardware/st20/hardware-contract.md)).
What runs where is in the [technical design](../docs/contributors/design.md).
