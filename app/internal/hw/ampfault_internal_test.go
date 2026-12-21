// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package hw

import (
	"context"
	"log/slog"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stein155/soundtap/app/internal/hw/model"
)

// ampFaultHarness points a monitor at a temp sysfs tree and starts it, returning it and
// the gpio value path a test drives edges on. Stops the monitor on cleanup.
//
// The mute decision itself is covered by TestShouldMute in soundtapd rather than by
// inspecting the GPIO file.
func ampFaultHarness(t *testing.T, initial string) (*AmpFault, string) {
	t.Helper()
	dir := t.TempDir()

	gpioDir := filepath.Join(dir, "gpio56")

	err := os.MkdirAll(gpioDir, 0o755)
	if err != nil {
		t.Fatal(err)
	}

	valuePath := filepath.Join(gpioDir, "value")

	err = os.WriteFile(valuePath, []byte(initial), 0o644)
	if err != nil {
		t.Fatal(err)
	}

	origRoot := gpioRoot
	gpioRoot = dir
	monitor := testFault(56)

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})

	t.Cleanup(func() {
		cancel()
		// Wait for the monitor to exit before restoring the globals it reads,
		// otherwise the restore races its next poll.
		<-done

		gpioRoot = origRoot
	})

	go func() { defer close(done); monitor.Run(ctx, model.ST20, func() {}, func() {}, slog.Default()) }()

	return monitor, valuePath
}

// waitFault polls until f.Active matches want, or fails the test.
//
//nolint:revive // flag-parameter: want is the latch state waited for
func waitFault(t *testing.T, monitor *AmpFault, want bool) {
	t.Helper()

	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if monitor.Active() == want {
			return
		}

		time.Sleep(time.Millisecond)
	}

	t.Fatalf("Active() = %v, want %v", monitor.Active(), want)
}

//nolint:paralleltest // ampFaultHarness points the package-wide gpioRoot at a fake sysfs tree
func TestAmpFaultDetect(t *testing.T) {
	f, _ := ampFaultHarness(t, "0\n") // asserted (low) from the start
	waitFault(t, f, true)
}

//nolint:paralleltest // ampFaultHarness points the package-wide gpioRoot at a fake sysfs tree
func TestAmpFaultStaysClearWhenDeasserted(t *testing.T) {
	f, _ := ampFaultHarness(t, "1\n") // a healthy amp holds the line high
	// Give the monitor several polls; the latch must never set.
	time.Sleep(20 * time.Millisecond)

	if f.Active() {
		t.Error("want no amp fault, but the latch was set")
	}
}

// TestAmpFaultEdges is the behaviour trackOwnership depends on: the line going low
// mutes the amp immediately and sets the latch, and going high again clears the latch
// so a recovered amp is not left muted forever. Active low: a healthy amp reads 1.
//
//nolint:paralleltest // ampFaultHarness points the package-wide gpioRoot at a fake sysfs tree
func TestAmpFaultEdges(t *testing.T) {
	fault, valuePath := ampFaultHarness(t, "1\n")

	err := os.WriteFile(valuePath, []byte("0\n"), 0o644)
	if err != nil {
		t.Fatal(err)
	}

	waitFault(t, fault, true)

	err = os.WriteFile(valuePath, []byte("1\n"), 0o644)
	if err != nil {
		t.Fatal(err)
	}

	waitFault(t, fault, false)
}

// A line that flickers healthy for fewer than ampFaultClearReads polls must keep the amp
// muted; each unmute of a still-faulting amp is an audible pop.
func TestAmpFaultLatchNeedsSustainedClear(t *testing.T) {
	t.Parallel()

	latched, healthy := ampFaultLatch(false, true, 0)
	for i := 1; i < ampFaultClearReads; i++ {
		latched, healthy = ampFaultLatch(latched, false, healthy)
		if !latched {
			t.Fatalf("released after %d healthy reads, want %d", i, ampFaultClearReads)
		}
	}

	if latched, _ = ampFaultLatch(latched, true, healthy); !latched {
		t.Fatal("fault during the hold must keep the latch")
	}

	latched, healthy = true, 0
	for range ampFaultClearReads {
		latched, healthy = ampFaultLatch(latched, false, healthy)
	}

	if latched {
		t.Fatalf("still latched after %d healthy reads", ampFaultClearReads)
	}
}

func TestAmpFaultExportsMissingGPIO(t *testing.T) {
	dir := t.TempDir()

	exportPath := filepath.Join(dir, "export")

	err := os.WriteFile(exportPath, nil, 0o644)
	if err != nil {
		t.Fatal(err)
	}

	t.Setenv("AUDIO_NOINIT", "1")

	origRoot := gpioRoot
	gpioRoot = dir

	t.Cleanup(func() { gpioRoot = origRoot })

	monitor := testFault(56)

	// gpio56 does not exist, so the monitor exports it, then finds no value file. It
	// must give up after ampFaultReadFailLimit reads instead of warning forever.
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()

	done := make(chan struct{})
	go func() { defer close(done); monitor.Run(ctx, model.ST20, func() {}, func() {}, slog.Default()) }()

	select {
	case <-done:
	case <-ctx.Done():
		t.Fatal("Run kept polling a missing GPIO instead of giving up")
	}

	exported, err := os.ReadFile(exportPath)
	if err != nil {
		t.Fatalf("read export: %v", err)
	}

	if string(exported) != "56" {
		t.Errorf("export file = %q, want %q", string(exported), "56")
	}
}

// TestAmpFaultDisabledWithoutEvidence covers a model with no fault GPIO (the adapter):
// the monitor must return at once rather than poll a guessed pin. A wrong pin reading high
// would latch a permanent mute.
func TestAmpFaultDisabledWithoutEvidence(t *testing.T) {
	t.Parallel()

	monitor := testFault(0)

	done := make(chan struct{})
	go func() {
		defer close(done)

		monitor.Run(context.Background(), model.ST10, func() {}, func() {}, slog.Default())
	}()

	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("Run polled despite no fault GPIO for the model")
	}

	if monitor.Active() {
		t.Error("latch set with the monitor disabled")
	}
}

// TestModelAmpFaultGPIO pins the per-model numbers against the recorded evidence, so
// a future model cannot silently inherit the ST20's pin the way BTUart once did.
func TestModelAmpFaultGPIO(t *testing.T) {
	t.Parallel()

	if got := model.Named(model.ST10).AmpFaultGPIO; got != 88 {
		t.Errorf("st10 AmpFaultGPIO = %d, want 88 (stock rhino_sm2 gpiodev ampfault)", got)
	}

	if got := model.Named(model.ST20).AmpFaultGPIO; got != 56 {
		t.Errorf("st20 AmpFaultGPIO = %d, want 56 (hardware-facts.md)", got)
	}
}

// Mainline numbers GPIO banks dynamically, so the init script hands over the resolved
// line; the flat stock number is only the fallback. The init script sets it per board, so
// a model without a fault line ignores it.
func TestAmpFaultGPIOFromEnvironment(t *testing.T) {
	t.Setenv("AMP_FAULT_GPIO", "536")

	if got := NewAmpFault(56).gpio; got != 536 {
		t.Fatalf("NewAmpFault(56) watches %d, want 536", got)
	}

	if got := NewAmpFault(0).gpio; got != 0 {
		t.Fatalf("NewAmpFault(0) watches %d, want 0 (off)", got)
	}
}

// foldReads feeds readings to a monitor's fold, as Run does, and returns how many it took
// to give up, or 0 if it never did.
func foldReads(monitor *AmpFault, reads []string) int {
	for i, r := range reads {
		if monitor.fold([]byte(r), func() {}, slog.Default()) {
			return i + 1
		}
	}

	return 0
}

// A fault that stays gives up after the first faulted read and ampFaultGiveUp more, as
// stock's scmmond after 40 tries; one fewer must not.
func TestAmpFaultGivesUpAfterRetries(t *testing.T) {
	t.Parallel()

	stuck := make([]string, ampFaultGiveUp+1)
	for i := range stuck {
		stuck[i] = "0\n"
	}

	if got := foldReads(testFault(0), stuck[:ampFaultGiveUp]); got != 0 {
		t.Fatalf("gave up after %d reads, want not before %d", got, ampFaultGiveUp+1)
	}

	if got := foldReads(testFault(0), stuck); got != ampFaultGiveUp+1 {
		t.Fatalf("gave up after %d reads, want %d", got, ampFaultGiveUp+1)
	}

	// A line that flickers healthy for less than a release keeps counting.
	flicker := make([]string, 1, 1+2*ampFaultGiveUp)
	flicker[0] = "0\n"

	for range ampFaultGiveUp {
		flicker = append(flicker, "1\n", "0\n")
	}

	if got := foldReads(testFault(0), flicker); got == 0 {
		t.Fatal("a flickering fault never gave up")
	}

	// A fault that clears starts the count again on the next one.
	cleared := append([]string{}, stuck[:ampFaultGiveUp]...)
	for range ampFaultClearReads {
		cleared = append(cleared, "1\n")
	}

	cleared = append(cleared, stuck[:ampFaultGiveUp]...)
	if got := foldReads(testFault(0), cleared); got != 0 {
		t.Fatalf("gave up at read %d although the fault cleared in between", got)
	}
}

// Giving up parks the amplifier once, leaves the fault latched and stops polling: a line
// that reads healthy afterwards does not release it.
//
//nolint:paralleltest // ampFaultHarness points the package-wide gpioRoot at a fake sysfs tree
func TestAmpFaultParksAndLatches(t *testing.T) {
	dir := t.TempDir()
	gpioDir := filepath.Join(dir, "gpio88")

	err := os.MkdirAll(gpioDir, 0o755)
	if err != nil {
		t.Fatal(err)
	}

	valuePath := filepath.Join(gpioDir, "value")

	err = os.WriteFile(valuePath, []byte("0\n"), 0o644)
	if err != nil {
		t.Fatal(err)
	}

	origRoot := gpioRoot
	gpioRoot = dir

	t.Cleanup(func() { gpioRoot = origRoot })

	monitor := testFault(88)

	var parks atomic.Int32

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	done := make(chan struct{})
	go func() {
		defer close(done)

		monitor.Run(ctx, model.ST10, func() {}, func() { parks.Add(1) }, slog.Default())
	}()

	select {
	case <-done:
	case <-ctx.Done():
		t.Fatal("Run kept polling a fault that would not clear")
	}

	err = os.WriteFile(valuePath, []byte("1\n"), 0o644)
	if err != nil {
		t.Fatal(err)
	}

	time.Sleep(20 * time.Millisecond)

	if parks.Load() != 1 || !monitor.Parked() || !monitor.Active() {
		t.Fatalf("parks %d, parked %v, active %v; want 1, true, true", parks.Load(), monitor.Parked(), monitor.Active())
	}
}

// testFault is a monitor of line gpio that polls every millisecond.
func testFault(gpio int) *AmpFault {
	return &AmpFault{
		gpio: gpio, every: time.Millisecond, active: atomic.Bool{}, parked: atomic.Bool{}, healthy: 0, retries: 0,
	}
}

// DriveStockLineLow finds stock's flat 75 (gpio2_11) on whatever base mainline gave gpio2
// and makes it an output at 0; a number outside the four banks is refused.
//
//nolint:paralleltest // it points the package-wide gpioRoot at a fake sysfs tree
func TestDriveStockLineLow(t *testing.T) {
	root := t.TempDir()
	old := gpioRoot

	gpioRoot = root
	defer func() { gpioRoot = old }()

	// gpio2 probed last: base 96, so flat 75 is sysfs 107.
	dev := filepath.Join(root, "devices", "481ac000.gpio")
	line := filepath.Join(root, "gpio107")

	for _, dir := range []string{dev, line} {
		err := os.MkdirAll(dir, 0o755)
		if err != nil {
			t.Fatal(err)
		}
	}

	err := os.Symlink(dev, filepath.Join(root, "gpiochip96"))
	if err != nil {
		t.Fatal(err)
	}

	for _, attr := range []string{"direction", "value"} {
		err = os.WriteFile(filepath.Join(line, attr), []byte("in\n"), 0o600)
		if err != nil {
			t.Fatal(err)
		}
	}

	err = DriveStockLineLow(75)
	if err != nil {
		t.Fatal(err)
	}

	got, _ := os.ReadFile(filepath.Join(line, "direction"))
	if string(got) != "low" {
		t.Fatalf("direction = %q, want low", got)
	}

	for _, flat := range []int{-1, 128} {
		if DriveStockLineLow(flat) == nil {
			t.Errorf("DriveStockLineLow(%d) accepted a line outside the banks", flat)
		}
	}
}
