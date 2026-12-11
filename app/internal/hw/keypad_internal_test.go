// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package hw

import (
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stein155/soundtap/app/internal/hw/model"
)

// In standby the keypad slows down; out of it it runs as before, and retick moves a
// running ticker back to the fast period on the first look after waking.
func TestStandbyRatesAndReturnToFast(t *testing.T) {
	t.Parallel()

	if keypadSweepEvery(false) != 30*time.Millisecond || keypadSweepEvery(true) != 60*time.Millisecond {
		t.Fatalf("keypad sweep = %v awake, %v in standby", keypadSweepEvery(false), keypadSweepEvery(true))
	}

	every := keypadSweepStep

	ticker := time.NewTicker(every)
	defer ticker.Stop()

	retick(ticker, &every, keypadSweepEvery(true))

	if every != keypadStandbySweep {
		t.Fatalf("standby: ticker at %v", every)
	}

	retick(ticker, &every, keypadSweepEvery(false))

	if every != keypadSweepStep {
		t.Fatalf("after waking: ticker at %v, want %v", every, keypadSweepStep)
	}
}

// fakePanel is a simulated ST10 front panel: three strobe lines, four switch-ins, and a
// set of keys held down. Switch-ins are active low and only pulled down when the strobe
// their key sits on is asserted, which is what the real matrix does.
type fakePanel struct {
	strobes  [3]int
	asserted [3]bool
	// down is keyed by scancode, the same strobe*4+switchin space the stock driver uses.
	down map[int]bool
	// ops counts the reads and writes of every line: a syscall each on sysfs.
	ops int
}

func newFakePanel() *fakePanel {
	return &fakePanel{strobes: [3]int{}, asserted: [3]bool{}, down: map[int]bool{}, ops: 0}
}

type fakeStrobe struct {
	p *fakePanel
	i int
}

func (*fakeStrobe) Close() error { return nil }
func (f *fakeStrobe) num() int   { return 100 + f.i }
func (f *fakeStrobe) write(v int) error {
	f.p.ops++
	f.p.strobes[f.i] = v
	f.p.asserted[f.i] = v == 1

	return nil
}
func (f *fakeStrobe) read() (int, error) { return f.p.strobes[f.i], nil }
func (f *fakeStrobe) direction(v string) error {
	f.p.ops++

	switch v {
	case "in":
		f.p.asserted[f.i] = false
	case "low":
		f.p.strobes[f.i], f.p.asserted[f.i] = 0, true
	case "high":
		f.p.strobes[f.i], f.p.asserted[f.i] = 1, true
	default:
		// Not a direction sysfs takes: the line is left as it was.
	}

	return nil
}

type fakeSwitchin struct {
	p *fakePanel
	j int
}

func (*fakeSwitchin) Close() error           { return nil }
func (f *fakeSwitchin) num() int             { return 200 + f.j }
func (*fakeSwitchin) write(int) error        { return nil }
func (*fakeSwitchin) direction(string) error { return nil }

func (f *fakeSwitchin) read() (int, error) {
	f.p.ops++

	if f.j == 3 { // directly wired key: no strobe involved
		if f.p.down[keypadDirectIndex] {
			return 0, nil
		}

		return 1, nil
	}

	for i, asserted := range f.p.asserted {
		if asserted && f.p.down[i*4+f.j] {
			return 0, nil
		}
	}

	return 1, nil
}

func (p *fakePanel) matrix() *keypadMatrix {
	matrix := &keypadMatrix{strobes: nil, switchins: nil, activeLevel: 1, releaseToIn: false, parked: false}
	for i := range 3 {
		matrix.strobes = append(matrix.strobes, &fakeStrobe{p: p, i: i})
	}

	for j := range 4 {
		matrix.switchins = append(matrix.switchins, &fakeSwitchin{p: p, j: j})
	}

	return matrix
}

func (p *fakePanel) st20Matrix() *keypadMatrix {
	m := p.matrix()
	m.activeLevel = 0
	m.releaseToIn = true

	return m
}

// testScanner returns a scanner that has already seen the panel idle, which is what
// every test below is interested in. TestMatrixStaysQuietUntilThePanelReadsIdle covers
// the settling itself.
func testScanner(p *fakePanel) (*keypadScanner, *recordKeys) {
	keys := newRecordKeys()

	scanner := newKeypadScanner(p.matrix(), keys, defaultKeymap(), slog.New(slog.DiscardHandler))
	for range 3 {
		err := scanner.tick()
		if err != nil {
			panic(err)
		}
	}

	return scanner, keys
}

// sweep runs one full pass over all three strobes.
func sweep(t *testing.T, s *keypadScanner, n int) {
	t.Helper()

	for range n * 3 {
		err := s.tick()
		if err != nil {
			t.Fatalf("tick: %v", err)
		}
	}
}

// A held key reaches the speaker under the stock key map, and only after the strobe
// that key sits on has actually been driven.
func TestMatrixPressReachesTheMappedKey(t *testing.T) {
	t.Parallel()

	panel := newFakePanel()
	scanner, keys := testScanner(panel)

	// Scancode 2 is strobe 0 x switch-in 2 = POWER, an edge key: it acts on press.
	panel.down[2] = true

	sweep(t, scanner, keypadDebounce+1)

	if got := keys.presses("POWER"); got != 1 {
		t.Fatalf("POWER pressed %d times, want 1", got)
	}
}

// Every position in the stock map is reachable, and each reaches its own key. This is
// the test that would catch a transposed matrix — strobe*4+switchin the wrong way round
// silently swaps PRESET_3 with VOLUME_DOWN and PRESET_6 with POWER.
func TestMatrixGeometryMatchesTheStockKeymap(t *testing.T) {
	t.Parallel()

	for code, want := range defaultKeymap() {
		if want == "POWER" || want == "SOURCE_TOGGLE" {
			continue // handled by the dedicated tests below
		}

		t.Run(fmt.Sprintf("code%d", code), func(t *testing.T) {
			t.Parallel()

			panel := newFakePanel()
			scanner, keys := testScanner(panel)
			panel.down[code] = true

			sweep(t, scanner, keypadDebounce+1)

			panel.down[code] = false

			sweep(t, scanner, keypadDebounce+1)

			if got := strings.Join(keys.got(), " "); got != "+"+want+" -"+want {
				t.Fatalf("scancode %d produced %s, want +%s -%s", code, got, want, want)
			}
		})
	}
}

// The fourth switch-in is not on the matrix: its key must register with no strobe
// asserted, and must not be attributed to whichever strobe happened to be driven.
func TestDirectKeyIsReadUnstrobed(t *testing.T) {
	t.Parallel()

	panel := newFakePanel()
	scanner, keys := testScanner(panel)

	panel.down[keypadDirectIndex] = true

	sweep(t, scanner, keypadDebounce+1)

	if got := keys.presses("SOURCE_TOGGLE"); got != 1 {
		t.Fatalf("SOURCE_TOGGLE pressed %d times, want 1", got)
	}

	for i, level := range panel.strobes {
		if level != 0 {
			t.Fatalf("strobe %d left asserted after a sweep", i)
		}
	}
}

func TestST20MatrixAssertsLowAndReleasesToInput(t *testing.T) {
	t.Parallel()

	panel := newFakePanel()
	matrix := panel.st20Matrix()
	panel.down[2] = true

	reads, err := matrix.step(0, nil)
	if err != nil {
		t.Fatal(err)
	}

	if !reads[2].pressed {
		t.Fatal("active-low ST20 strobe did not expose pressed key")
	}

	for i, asserted := range panel.asserted {
		if asserted {
			t.Fatalf("strobe %d still drives panel after sample", i)
		}
	}
}

func TestST20GeometryMatchesStockDTB(t *testing.T) {
	t.Parallel()

	geom := keypadGeometryFor(model.ST20)
	if fmt.Sprint(geom.strobeOffsets) != "[28 20 17]" || fmt.Sprint(geom.switchOffsets) != "[22 23 26 29]" {
		t.Fatalf("ST20 geometry = %v/%v", geom.strobeOffsets, geom.switchOffsets)
	}

	if geom.strobeAddr != gpioBank0Addr || geom.switchAddr != gpioBank0Addr || geom.activeLevel != 0 ||
		!geom.releaseToIn {
		t.Fatalf("ST20 drive config = %+v", geom)
	}
}

// Contact bounce — a single sweep's worth of a key appearing down — must not produce a
// press. Without this the volume ramp starts on electrical noise.
func TestMatrixDebouncesASingleSweepGlitch(t *testing.T) {
	t.Parallel()

	panel := newFakePanel()
	scanner, keys := testScanner(panel)

	panel.down[2] = true

	sweep(t, scanner, 1)

	panel.down[2] = false

	sweep(t, scanner, keypadDebounce+2)

	if got := keys.got(); len(got) != 0 {
		t.Fatalf("glitch produced %v, want nothing", got)
	}
}

// Releasing has to debounce too, and has to arrive: a preset that never sees its
// release edge would store itself after the hold timer instead of playing.
func TestMatrixReportsReleaseAfterPress(t *testing.T) {
	t.Parallel()

	panel := newFakePanel()
	scanner, keys := testScanner(panel)

	panel.down[6] = true // strobe 1 x switch-in 2 = PRESET_1

	sweep(t, scanner, keypadDebounce+1)

	if got := strings.Join(keys.got(), " "); got != "+PRESET_1" {
		t.Fatalf("press produced %s, want +PRESET_1", got)
	}

	panel.down[6] = false

	sweep(t, scanner, keypadDebounce+1)

	if got := strings.Join(keys.got(), " "); got != "+PRESET_1 -PRESET_1" {
		t.Fatalf("release produced %s, want +PRESET_1 -PRESET_1", got)
	}
}

// Two keys on different strobes must not bleed into each other; each strobe only ever
// reports the keys wired under it.
func TestMatrixKeepsStrobesIndependent(t *testing.T) {
	t.Parallel()

	panel := newFakePanel()
	scanner, keys := testScanner(panel)

	panel.down[0] = true // strobe 0 x switch-in 0 = VOLUME_UP

	sweep(t, scanner, keypadDebounce+1)

	panel.down[0] = false

	sweep(t, scanner, keypadDebounce+1)

	if got := keys.presses("VOLUME_DOWN"); got != 0 {
		t.Fatalf("VOLUME_DOWN fired %d times while VOLUME_UP was held", got)
	}

	if got := keys.presses("VOLUME_UP"); got == 0 {
		t.Fatal("VOLUME_UP never fired")
	}
}

// A panel that reads pressed from the first sweep is a wiring or polarity problem, not
// ten keys held at once. It must produce nothing at all — otherwise a mis-muxed pad
// toggles standby and ramps the volume the moment soundtapd starts — and it must start
// working the instant the reading becomes plausible.
func TestMatrixStaysQuietUntilThePanelReadsIdle(t *testing.T) {
	t.Parallel()

	panel := newFakePanel()
	keys := newRecordKeys()
	scanner := newKeypadScanner(panel.matrix(), keys, defaultKeymap(), slog.New(slog.DiscardHandler))

	for code := range defaultKeymap() {
		panel.down[code] = true
	}

	sweep(t, scanner, keypadSettleWarn+2)

	if got := keys.got(); len(got) != 0 {
		t.Fatalf("stuck panel produced %v, want nothing", got)
	}

	for code := range defaultKeymap() {
		panel.down[code] = false
	}

	sweep(t, scanner, 1) // one idle sweep is enough to trust it

	panel.down[2] = true

	sweep(t, scanner, keypadDebounce+1)

	if got := keys.presses("POWER"); got != 1 {
		t.Fatalf("POWER pressed %d times after settling, want 1", got)
	}
}

// Stock accepts volume-down + preset-1 held through power-on; the panel never reads idle
// then, yet the pair must reach the sink.
func TestMatrixAcceptsFactoryResetChordHeldFromStartup(t *testing.T) {
	t.Parallel()

	panel := newFakePanel()
	panel.down[4] = true // VOLUME_DOWN
	panel.down[6] = true // PRESET_1
	keys := newRecordKeys()
	scanner := newKeypadScanner(panel.matrix(), keys, defaultKeymap(), slog.New(slog.DiscardHandler))
	sweep(t, scanner, keypadDebounce)

	// Both keys reach the sink as held, so its factory-reset chord starts counting.
	if keys.presses("PRESET_1") != 1 || keys.presses("VOLUME_DOWN") != 1 || len(keys.got()) != 2 {
		t.Fatalf("factory-reset chord held from startup produced %v", keys.got())
	}
}

//nolint:paralleltest // it points the package-wide gpioRoot at a fake sysfs tree
func TestGPIOBankBaseResolvesByAddress(t *testing.T) {
	root := t.TempDir()
	old := gpioRoot

	gpioRoot = root
	defer func() { gpioRoot = old }()

	// Mainline hands out bases in probe order, so the layout below — gpio2 first —
	// is the case that a hard-coded 0/32/64/96 assumption gets wrong.
	for _, bank := range []struct {
		chip string
		dev  string
	}{
		{"gpiochip0", "481ac000.gpio"},
		{"gpiochip32", "44e07000.gpio"},
		{"gpiochip64", "4804c000.gpio"},
	} {
		dev := filepath.Join(root, "devices", bank.dev)

		err := os.MkdirAll(dev, 0o755)
		if err != nil {
			t.Fatal(err)
		}

		err = os.Symlink(dev, filepath.Join(root, bank.chip))
		if err != nil {
			t.Fatal(err)
		}
	}

	base, err := gpioBankBase(gpioBank0Addr)
	if err != nil || base != 32 {
		t.Fatalf("gpio0 base = %d, %v; want 32", base, err)
	}

	base, err = gpioBankBase(gpioBank1Addr)
	if err != nil || base != 64 {
		t.Fatalf("gpio1 base = %d, %v; want 64", base, err)
	}

	_, err = gpioBankBase("deadbeef")
	if err == nil {
		t.Fatal("resolved a bank that is not there")
	}
}

//nolint:paralleltest // it points the package-wide gpioRoot at a fake sysfs tree
func TestOpenGPIOLineReadsAndWritesValue(t *testing.T) {
	root := t.TempDir()
	old := gpioRoot

	gpioRoot = root
	defer func() { gpioRoot = old }()

	dir := filepath.Join(root, "gpio7")

	err := os.MkdirAll(dir, 0o755)
	if err != nil {
		t.Fatal(err)
	}

	for _, f := range []string{"direction", "value"} {
		err = os.WriteFile(filepath.Join(dir, f), []byte("0\n"), 0o644)
		if err != nil {
			t.Fatal(err)
		}
	}

	line, err := openGPIOLine(7, "low")
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer line.Close()

	if got, _ := os.ReadFile(filepath.Join(dir, "direction")); string(got) != "low" {
		t.Fatalf("direction = %q, want %q", got, "low")
	}

	level, err := line.read()
	if err != nil || level != 0 {
		t.Fatalf("read = %d, %v; want 0", level, err)
	}

	err = line.write(1)
	if err != nil {
		t.Fatalf("write: %v", err)
	}

	level, err = line.read()
	if err != nil || level != 1 {
		t.Fatalf("read after write = %d, %v; want 1", level, err)
	}
}

// The matrix must stay off on anything that is not a confirmed ST10 panel, and the
// override has to work in both directions so it can be turned off on hardware.
func TestKeypadMatrixSupportedHonoursTheOverride(t *testing.T) {
	root := t.TempDir()
	old := gpioRoot

	gpioRoot = root
	defer func() { gpioRoot = old }()

	t.Setenv("BUTTON_MATRIX", "")

	if KeypadMatrixSupported(model.ST10) {
		t.Fatal("claimed support with no gpiochips present")
	}

	t.Setenv("BUTTON_MATRIX", "1")

	if !KeypadMatrixSupported(model.ST10) {
		t.Fatal("override did not force the matrix on")
	}

	t.Setenv("BUTTON_MATRIX", "0")

	if KeypadMatrixSupported(model.ST10) {
		t.Fatal("override did not force the matrix off")
	}
}

// Direction changes go through the file opened once, not a reopen per strobe.
//
//nolint:paralleltest // it points the package-wide gpioRoot at a fake sysfs tree
func TestSysfsGPIODirectionUsesOpenFile(t *testing.T) {
	old := gpioRoot
	gpioRoot = t.TempDir()
	t.Cleanup(func() { gpioRoot = old })

	dir := filepath.Join(gpioRoot, "gpio7")

	err := os.MkdirAll(dir, 0o755)
	if err != nil {
		t.Fatal(err)
	}

	for _, name := range []string{"direction", "value"} {
		err = os.WriteFile(filepath.Join(dir, name), []byte("in"), 0o644)
		if err != nil {
			t.Fatal(err)
		}
	}

	line, err := openGPIOLine(7, "in")
	if err != nil {
		t.Fatal(err)
	}
	defer line.Close()
	// Swapping the file out from under the line proves no reopen by path happens.
	err = os.Rename(filepath.Join(dir, "direction"), filepath.Join(dir, "direction.open"))
	if err != nil {
		t.Fatal(err)
	}

	err = line.direction("low")
	if err != nil {
		t.Fatal(err)
	}

	got, err := os.ReadFile(filepath.Join(dir, "direction.open"))
	if err != nil || string(got) != "low" {
		t.Fatalf("direction = %q, %v; want low", got, err)
	}
}

// sweeps runs n looks at the panel the way scanKeypad does.
func sweeps(t *testing.T, s *keypadScanner, n int) {
	t.Helper()

	for range n {
		err := s.sweep()
		if err != nil {
			t.Fatalf("sweep: %v", err)
		}
	}
}

// An idle panel costs four reads a sweep once its strobes are parked, against sixteen
// syscalls for a full sweep, on both drive styles.
func TestIdleSweepReadsTheParkedPanel(t *testing.T) {
	t.Parallel()

	for name, st20 := range map[string]bool{"st10": false, "st20": true} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			panel := newFakePanel()

			matrix := panel.matrix()
			if st20 {
				matrix = panel.st20Matrix()
			}

			keys := newRecordKeys()
			scanner := newKeypadScanner(matrix, keys, defaultKeymap(), slog.New(slog.DiscardHandler))
			sweeps(t, scanner, 2) // settles, then parks

			panel.ops = 0

			sweeps(t, scanner, 10)

			if panel.ops != 10*len(matrix.switchins) {
				t.Fatalf("10 idle sweeps took %d line operations, want %d", panel.ops, 10*len(matrix.switchins))
			}

			for i, asserted := range panel.asserted {
				if !asserted {
					t.Fatalf("strobe %d not parked while idle", i)
				}
			}
		})
	}
}

// Through the parked panel every key is still reported after keypadDebounce sweeps, as
// the full sweep reported it, and released as fast.
func TestParkedPanelReportsEveryKeyAsBefore(t *testing.T) {
	t.Parallel()

	for code, want := range defaultKeymap() {
		for name, st20 := range map[string]bool{"st10": false, "st20": true} {
			t.Run(fmt.Sprintf("%s/code%d", name, code), func(t *testing.T) {
				t.Parallel()

				panel := newFakePanel()

				matrix := panel.matrix()
				if st20 {
					matrix = panel.st20Matrix()
				}

				keys := newRecordKeys()
				scanner := newKeypadScanner(matrix, keys, defaultKeymap(), slog.New(slog.DiscardHandler))
				sweeps(t, scanner, 3)

				panel.down[code] = true

				sweeps(t, scanner, keypadDebounce)

				panel.down[code] = false

				sweeps(t, scanner, keypadDebounce)

				if got := strings.Join(keys.got(), " "); got != "+"+want+" -"+want {
					t.Fatalf("scancode %d produced %q, want +%s -%s", code, got, want, want)
				}
			})
		}
	}
}

// A one-sweep glitch seen on the parked panel is still debounced away, and the panel
// parks again after it.
func TestParkedPanelDebouncesAGlitch(t *testing.T) {
	t.Parallel()

	panel := newFakePanel()
	keys := newRecordKeys()
	scanner := newKeypadScanner(panel.matrix(), keys, defaultKeymap(), slog.New(slog.DiscardHandler))
	sweeps(t, scanner, 3)

	panel.down[6] = true

	sweeps(t, scanner, 1)

	panel.down[6] = false

	sweeps(t, scanner, 3)

	if got := keys.got(); len(got) != 0 {
		t.Fatalf("glitch produced %v, want nothing", got)
	}

	if !scanner.m.parked {
		t.Fatal("panel not parked again after the glitch")
	}
}

// The recovery chords hold two keys for 10 s: through the parked panel both are pressed
// once and stay down, with no release, until they are let go.
func TestParkedPanelHoldsATenSecondChord(t *testing.T) {
	t.Parallel()

	panel := newFakePanel()
	keys := newRecordKeys()
	scanner := newKeypadScanner(panel.matrix(), keys, defaultKeymap(), slog.New(slog.DiscardHandler))
	sweeps(t, scanner, 3)

	panel.down[4], panel.down[10] = true, true // VOLUME_DOWN + PRESET_4

	sweeps(t, scanner, int(11*time.Second/keypadSweepStep))

	if got := strings.Join(keys.got(), " "); got != "+VOLUME_DOWN +PRESET_4" && got != "+PRESET_4 +VOLUME_DOWN" {
		t.Fatalf("held chord produced %q", got)
	}

	panel.down[4], panel.down[10] = false, false

	sweeps(t, scanner, keypadDebounce)

	if len(keys.got()) != 4 {
		t.Fatalf("chord release produced %v", keys.got())
	}
}
