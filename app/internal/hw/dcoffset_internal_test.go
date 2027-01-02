// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package hw

import (
	"context"
	"log/slog"
	"os"
	"path/filepath"
	"strconv"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stein155/soundtap/app/internal/hw/model"
)

// dcMid is a channel at rest: mid-scale of the 12-bit ADC.
const dcMid = 2048

// testDCOffset is an enabled watch of the IIO tree at root that polls every millisecond.
func testDCOffset(root string) *DCOffset {
	monitor := NewDCOffset(true)
	monitor.root, monitor.every = root, time.Millisecond

	return monitor
}

// foldAll feeds pairs of readings to a fresh watch and returns the index of the pair that
// tripped it, or -1.
func foldAll(t *testing.T, pairs [][2]int) int {
	t.Helper()

	monitor := testDCOffset("")
	for i, p := range pairs {
		if _, _, over := monitor.fold(p[0], p[1]); over {
			return i
		}
	}

	return -1
}

// A healthy amplifier: both channels at rest with a little noise, for a minute of polls.
func TestDCOffsetHealthyNeverTrips(t *testing.T) {
	t.Parallel()

	pairs := make([][2]int, 600)
	for i := range pairs {
		noise := (i*37)%41 - 20 // ±20 counts
		pairs[i] = [2]int{dcMid + noise, dcMid - noise}
	}

	if i := foldAll(t, pairs); i >= 0 {
		t.Fatalf("tripped at read %d on a healthy amplifier", i)
	}
}

// Both channels drifting together (temperature, supply) and their difference creeping up
// to just under the limit is no DC fault.
func TestDCOffsetSlowDriftNeverTrips(t *testing.T) {
	t.Parallel()

	const reads = 2000

	pairs := make([][2]int, reads)
	for i := range pairs {
		common := dcMid - 500 + i*1000/reads
		apart := i * (dcOffsetLimit - 10) / reads
		pairs[i] = [2]int{common + apart, common}
	}

	if i := foldAll(t, pairs); i >= 0 {
		t.Fatalf("tripped at read %d on a slow drift", i)
	}
}

// One full-scale sample on one channel, and one at zero on the other later, are noise the
// filter must ignore.
func TestDCOffsetSpikeIgnored(t *testing.T) {
	t.Parallel()

	pairs := make([][2]int, 200)
	for i := range pairs {
		pairs[i] = [2]int{dcMid, dcMid}
	}

	pairs[50][0] = 4095
	pairs[120][1] = 0

	if i := foldAll(t, pairs); i >= 0 {
		t.Fatalf("tripped at read %d on a single spike", i)
	}
}

// A real offset, one output held 400 counts off, trips once the filter has seen enough of
// it, and not before the window has filled.
func TestDCOffsetRealOffsetTrips(t *testing.T) {
	t.Parallel()

	pairs := make([][2]int, 200)
	for i := range pairs {
		pairs[i] = [2]int{dcMid, dcMid}
		if i >= 100 {
			pairs[i][0] = dcMid + 400
		}
	}

	tripAt := foldAll(t, pairs)
	if tripAt < 100 || tripAt >= 100+dcOffsetTaps {
		t.Fatalf("tripped at read %d, want within %d reads of the offset at 100", tripAt, dcOffsetTaps)
	}

	// From the first read on, the unfilled window must not judge.
	for i := range pairs {
		pairs[i] = [2]int{dcMid + 400, dcMid}
	}

	if tripAt = foldAll(t, pairs); tripAt != dcOffsetTaps-1 {
		t.Fatalf("tripped at read %d, want %d (the window full)", tripAt, dcOffsetTaps-1)
	}
}

// fakeIIO makes an IIO tree with an unrelated device and the ADC, the ADC's channels 600
// counts apart, and returns the tree and the ADC's directory.
func fakeIIO(t *testing.T) (string, string) {
	t.Helper()

	root := t.TempDir()
	devices := map[string]string{"iio:device0": "some-other-sensor\n", "iio:device1": "TI-am335x-adc.0.auto\n"}

	for dev, name := range devices {
		writeFile(t, filepath.Join(root, dev, "name"), name)
	}

	adc := filepath.Join(root, "iio:device1")
	writeFile(t, filepath.Join(adc, paOffset1Raw), strconv.Itoa(dcMid+600)+"\n")
	writeFile(t, filepath.Join(adc, paOffset2Raw), strconv.Itoa(dcMid)+"\n")

	return root, adc
}

func writeFile(t *testing.T, path, text string) {
	t.Helper()

	err := os.MkdirAll(filepath.Dir(path), 0o755)
	if err == nil {
		err = os.WriteFile(path, []byte(text), 0o644)
	}

	if err != nil {
		t.Fatal(err)
	}
}

// The stats line's largest difference counts only full windows: a filling window after
// boot or a power edge weighs its first reads heavily and would inflate the calibration.
func TestDCOffsetStatsSkipFillingWindow(t *testing.T) {
	t.Parallel()

	monitor := testDCOffset("")
	state := dcWatch{powered: false, reads: 0, settle: 0, edgeMax: 0, periodMax: 0, warned: false}
	hooks := DCOffsetHooks{Powered: steady, Trip: func() {}, Warn: func(string) {}}
	quiet := slog.New(slog.DiscardHandler)

	// One read 3200 apart, then quiet: 3200 while filling, 100 once the window is full.
	monitor.judge(&state, dcMid+3200, dcMid, hooks, quiet)

	for range dcOffsetTaps - 1 {
		monitor.judge(&state, dcMid, dcMid, hooks, quiet)
	}

	if want := 3200 / dcOffsetTaps; state.periodMax != want {
		t.Fatalf("stats max = %d, want %d (the full window only)", state.periodMax, want)
	}
}

// dcRun is what one run of the watch did.
type dcRun struct {
	trips    int32
	warnings []string
	stopped  bool // Run returned before the deadline
}

// runDC runs monitor with powered as the amplifier's power line, for up to wait, and
// reports what it did.
func runDC(t *testing.T, monitor *DCOffset, powered func() bool, wait time.Duration) dcRun {
	t.Helper()

	var run dcRun

	// On a fake clock: on a loaded runner the 300 ms a log-only run gets held fewer reads than
	// the filter needs, and it had not warned yet.
	synctest.Test(t, func(t *testing.T) {
		var (
			trips atomic.Int32
			mu    sync.Mutex
		)

		ctx, cancel := context.WithTimeout(context.Background(), wait)
		defer cancel()

		done := make(chan struct{})
		go func() {
			defer close(done)

			monitor.Run(ctx, DCOffsetHooks{
				Powered: powered,
				Trip:    func() { trips.Add(1) },
				Warn: func(text string) {
					mu.Lock()
					defer mu.Unlock()

					run.warnings = append(run.warnings, text)
				},
			}, slog.New(slog.DiscardHandler))
		}()

		select {
		case <-done:
			run.stopped = ctx.Err() == nil
		case <-time.After(wait + 5*time.Second):
			t.Fatal("Run did not return")
		}

		<-done

		run.trips = trips.Load()
	})

	return run
}

func steady() bool { return false }

// Enforcing, the watch finds the ADC by name among the IIO devices, trips on a real
// offset, calls trip once, stays tripped and stops reading: a healthy reading afterwards
// does not clear it.
func TestDCOffsetRunTripsAndLatches(t *testing.T) {
	t.Parallel()

	root, adc := fakeIIO(t)
	monitor := testDCOffset(root)
	monitor.enforce = true

	if run := runDC(t, monitor, steady, 5*time.Second); run.trips != 1 || !monitor.Tripped() || !run.stopped {
		t.Fatalf("%+v, tripped %v; want 1 trip, tripped, stopped", run, monitor.Tripped())
	}

	writeFile(t, filepath.Join(adc, paOffset1Raw), strconv.Itoa(dcMid)+"\n")
	time.Sleep(20 * time.Millisecond)

	if !monitor.Tripped() {
		t.Fatal("the latch cleared without a reboot")
	}
}

// Until the limit is calibrated the watch ships log-only: an offset warns once, never
// trips, and the watch keeps reading.
func TestDCOffsetLogOnlyWarnsAndKeepsWatching(t *testing.T) {
	t.Parallel()

	if dcOffsetEnforce {
		t.Fatal("the DC offset trip enforces an uncalibrated limit")
	}

	root, _ := fakeIIO(t)
	monitor := testDCOffset(root)

	run := runDC(t, monitor, steady, 300*time.Millisecond)
	if run.trips != 0 || monitor.Tripped() || run.stopped || len(run.warnings) != 1 {
		t.Fatalf("%+v; want no trip, one warning, still watching", run)
	}
}

// The reads after an amplifier power edge stay out of the filter: a line that switches
// on every read never trips, and after one edge the filter judges only once the edge's
// window and a full window of fresh reads have passed.
func TestDCOffsetSkipsPowerEdges(t *testing.T) {
	t.Parallel()

	root, _ := fakeIIO(t)

	var reads atomic.Int32

	toggling := func() bool { return reads.Add(1)%2 == 0 }

	monitor := testDCOffset(root)
	monitor.enforce = true

	if run := runDC(t, monitor, toggling, 300*time.Millisecond); run.trips != 0 {
		t.Fatalf("tripped through power edges: %+v", run)
	}

	var calls atomic.Int32

	switchedOn := func() bool { return calls.Add(1) > 1 }

	monitor = testDCOffset(root)
	monitor.enforce = true

	run := runDC(t, monitor, switchedOn, 5*time.Second)
	if run.trips != 1 || calls.Load() < 1+dcOffsetEdgeReads+dcOffsetTaps {
		t.Fatalf("%+v after %d reads; want a trip after %d", run, calls.Load()-1, dcOffsetEdgeReads+dcOffsetTaps)
	}
}

// A model stock does not watch returns at once and quietly; a board whose kernel shows no
// ADC with both channels, or whose ADC cannot be read, stops with a health warning.
func TestDCOffsetStopsVisibly(t *testing.T) {
	t.Parallel()

	root, adc := fakeIIO(t)

	off := testDCOffset(root)
	off.enabled = false

	if run := runDC(t, off, steady, 5*time.Second); run.trips != 0 || len(run.warnings) != 0 || !run.stopped {
		t.Fatalf("a model without the check: %+v", run)
	}

	writeFile(t, filepath.Join(adc, paOffset2Raw), "garbage\n")

	if run := runDC(t, testDCOffset(root), steady, 5*time.Second); len(run.warnings) != 1 || !run.stopped {
		t.Fatalf("an unreadable ADC: %+v; want one warning and a stop", run)
	}

	err := os.Remove(filepath.Join(adc, paOffset2Raw))
	if err != nil {
		t.Fatal(err)
	}

	if run := runDC(t, testDCOffset(root), steady, 5*time.Second); len(run.warnings) != 1 || !run.stopped {
		t.Fatalf("a board without paoffset2: %+v; want one warning and a stop", run)
	}
}

// The watch runs where stock's Shepherd passes scmmond --dc-offset, and nowhere else.
func TestModelDCOffsetFollowsStock(t *testing.T) {
	t.Parallel()

	want := map[string]bool{
		"spotty": true, "mojo": true, "taigan": true, "spotty3": true, "mojo3": true,
		"rhino": false, "burns": false, "lisa": false, "lisa2": false,
		"binky": false, "ginger": false, "bardeen": false,
	}

	for variant, enabled := range want {
		profile, err := model.ForVariant(variant)
		if err != nil {
			t.Fatalf("%s: %v", variant, err)
		}

		if profile.DCOffset != enabled {
			t.Errorf("%s DCOffset = %v, want %v", variant, profile.DCOffset, enabled)
		}
	}
}

// A channel that cannot be opened for a few polls, fewer than the limit, does not end the
// watch: each poll opens it again, as each read did when it opened its own file.
func TestDCOffsetOpensAgainAfterAFailedOpen(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		root, adc := fakeIIO(t)
		monitor := testDCOffset(root)
		path := filepath.Join(adc, paOffset1Raw)

		err := os.Remove(path)
		if err != nil {
			t.Fatal(err)
		}

		ctx, cancel := context.WithTimeout(t.Context(), (dcOffsetReadFailLimit+5)*monitor.every)
		defer cancel()

		go func() {
			time.Sleep((dcOffsetReadFailLimit-1)*monitor.every - monitor.every/2)
			writeFile(t, path, strconv.Itoa(dcMid)+"\n")
		}()

		hooks := DCOffsetHooks{Powered: steady, Trip: func() {}, Warn: func(string) {}}

		err = monitor.poll(ctx, &dcWatch{powered: false}, adc, hooks, slog.New(slog.DiscardHandler))
		if err != nil {
			t.Fatalf("the watch ended after %d failed opens: %v", dcOffsetReadFailLimit-2, err)
		}
	})
}

// A channel stays open between reads and each read sees the value the driver shows now, as a
// sysfs attribute read at offset 0 does.
func TestRawFileReadsTheValueNow(t *testing.T) {
	t.Parallel()

	path := filepath.Join(t.TempDir(), paOffset1Raw)
	writeFile(t, path, "2048\n")

	channel, err := openRaw(path)
	if err != nil {
		t.Fatal(err)
	}

	defer channel.close()

	for _, value := range []string{"2048", "4095", "7"} {
		writeFile(t, path, value+"\n")

		got, readErr := channel.read()
		if readErr != nil || strconv.Itoa(got) != value {
			t.Fatalf("read %d, %v; want %s", got, readErr, value)
		}
	}

	writeFile(t, path, "garbage\n")

	_, err = channel.read()
	if err == nil {
		t.Fatal("garbage read as a value")
	}
}
