// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

var errTrialFake = errors.New("fake failure")

// trialBench is a bcoTrialGuard over fakes: the lock busy for its first busy asks, every
// wait over at once and recorded, and a reboot that only counts.
type trialBench struct {
	trial    bool
	trialErr error
	ownApp   bool
	busy     int
	reboot   error

	asked    int // onTrial calls
	waits    []time.Duration
	held     bool
	unlocks  int
	reboots  int
	heldThen bool // the lock was held when the reboot ran
}

// newTrialBench is a bench on trial or not, with the BCO link down, the lock free, and a
// reboot that succeeds.
func newTrialBench(trial bool) *trialBench {
	return &trialBench{
		trial: trial, trialErr: nil, ownApp: false, busy: 0, reboot: nil,
		asked: 0, waits: nil, held: false, unlocks: 0, reboots: 0, heldThen: false,
	}
}

func (b *trialBench) guard() bcoTrialGuard {
	return bcoTrialGuard{
		onTrial: func() (bool, error) {
			b.asked++

			return b.trial, b.trialErr
		},
		ownApp: func() bool { return b.ownApp },
		lock: func() (func(), bool) {
			if b.busy > 0 {
				b.busy--

				return nil, false
			}

			b.held = true

			return func() { b.held = false; b.unlocks++ }, true
		},
		wait: func(_ context.Context, d time.Duration) bool {
			b.waits = append(b.waits, d)

			return true
		},
		reboot: func(context.Context) error {
			b.reboots++
			b.heldThen = b.held

			return b.reboot
		},
		log: quietLog(),
	}
}

// tempBootFiles points ubootCountFile and bootTrace into a temporary directory, with no
// count kept: U-Boot did not count this boot. It returns the trace's path.
func tempBootFiles(t *testing.T) string {
	t.Helper()

	dir := t.TempDir()
	oldCount, oldTrace := ubootCountFile, bootTrace
	ubootCountFile, bootTrace = filepath.Join(dir, "uboot-boot-count"), filepath.Join(dir, "soundtap-boot.log")

	t.Cleanup(func() { ubootCountFile, bootTrace = oldCount, oldTrace })

	return bootTrace
}

// countedBoot is tempBootFiles with init's count kept: U-Boot counted this boot.
func countedBoot(t *testing.T) string {
	t.Helper()

	trace := tempBootFiles(t)

	err := os.WriteFile(ubootCountFile, []byte("2\n"), 0o600)
	if err != nil {
		t.Fatal(err)
	}

	return trace
}

// A trial boot that U-Boot counts and whose BCO app never brought up bcolink0 reboots
// once bcoTrialLimit is over, with the operations lock held, and says so in the boot
// trace, which survives the reboot.
//
//nolint:paralleltest // swaps ubootCountFile and bootTrace
func TestBCOTrialGuardRebootsATrialWithoutItsLink(t *testing.T) {
	trace := countedBoot(t)
	bench := newTrialBench(true)

	if !bench.guard().run(t.Context()) {
		t.Fatal("the guard did not reboot")
	}

	if bench.reboots != 1 || !bench.heldThen || bench.unlocks != 0 {
		t.Errorf("reboots %d, lock held then %v, unlocks %d; want one reboot under the lock",
			bench.reboots, bench.heldThen, bench.unlocks)
	}

	if len(bench.waits) != 1 || bench.waits[0] != bcoTrialLimit {
		t.Errorf("waited %v, want bcoTrialLimit alone", bench.waits)
	}

	got, err := os.ReadFile(trace)
	if err != nil || !strings.Contains(string(got), "rebooting towards rollback") {
		t.Errorf("boot trace %q, err %v", got, err)
	}
}

// The limit is two flash attempts' bound, and longer than the first attempt can take with
// the settle delay and the read of stock's Wi-Fi before it.
func TestBCOTrialLimitCoversTheFirstAttempt(t *testing.T) {
	t.Parallel()

	if first := bcoInstallDelay + stockBCOImportLimit + bcoFlashLimit; bcoTrialLimit <= first {
		t.Errorf("bcoTrialLimit %v does not outlast the first attempt's %v", bcoTrialLimit, first)
	}
}

// A BCO attempt holding the operations lock is never cut short: the guard asks again every
// bcoTrialRetry until the lock is free.
//
//nolint:paralleltest // swaps ubootCountFile and bootTrace
func TestBCOTrialGuardWaitsOutAnAttempt(t *testing.T) {
	countedBoot(t)

	bench := newTrialBench(true)
	bench.busy = 2

	if !bench.guard().run(t.Context()) {
		t.Fatal("the guard did not reboot once the lock was free")
	}

	want := []time.Duration{bcoTrialLimit, bcoTrialRetry, bcoTrialRetry}
	if strings.Join(durations(bench.waits), ",") != strings.Join(durations(want), ",") {
		t.Errorf("waited %v, want %v", bench.waits, want)
	}
}

// Nothing reboots a confirmed boot, a boot with its link, one U-Boot does not count, or one
// whose trial cannot be read; each lets go of the lock again.
//
//nolint:paralleltest // swaps ubootCountFile and bootTrace
func TestBCOTrialGuardLeavesOtherBootsAlone(t *testing.T) {
	for _, test := range []struct {
		name    string
		bench   func() *trialBench
		counted bool
	}{
		{"confirmed: the forbidden network watchdog", func() *trialBench { return newTrialBench(false) }, true},
		{"the BCO link is up", func() *trialBench {
			b := newTrialBench(true)
			b.ownApp = true

			return b
		}, true},
		{"U-Boot does not count this boot", func() *trialBench { return newTrialBench(true) }, false},
		{"the environment cannot be read", func() *trialBench {
			b := newTrialBench(true)
			b.trialErr = errTrialFake

			return b
		}, true},
	} {
		t.Run(test.name, func(t *testing.T) {
			trace := tempBootFiles(t)
			if test.counted {
				trace = countedBoot(t)
			}

			bench := test.bench()

			if bench.guard().run(t.Context()) || bench.reboots != 0 {
				t.Fatalf("rebooted %d times", bench.reboots)
			}

			if bench.held || bench.unlocks != 1 {
				t.Errorf("lock held %v after %d unlocks; want it given back once", bench.held, bench.unlocks)
			}

			_, err := os.Stat(trace)
			if !errors.Is(err, os.ErrNotExist) {
				t.Errorf("boot trace written without a reboot: %v", err)
			}
		})
	}

	countedBoot(t)

	bench := newTrialBench(true)
	bench.ownApp = true
	bench.guard().run(t.Context())

	if bench.asked != 0 {
		t.Error("asked for the environment with the BCO link up")
	}
}

// A reboot that fails gives the lock back, so installs and BCO attempts go on.
//
//nolint:paralleltest // swaps ubootCountFile and bootTrace
func TestBCOTrialGuardFailedRebootUnlocks(t *testing.T) {
	countedBoot(t)

	bench := newTrialBench(true)
	bench.reboot = errTrialFake

	if bench.guard().run(t.Context()) || bench.reboots != 1 || bench.held {
		t.Errorf("rebooted %d, held %v after a failed reboot", bench.reboots, bench.held)
	}
}

// soundtapd stopping during the wait ends the guard without a look.
//
//nolint:paralleltest // swaps ubootCountFile and bootTrace
func TestBCOTrialGuardStopsWithTheDaemon(t *testing.T) {
	countedBoot(t)

	bench := newTrialBench(true)
	guard := bench.guard()
	guard.wait = sleepCtx

	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	if guard.run(ctx) || bench.reboots != 0 || bench.asked != 0 {
		t.Errorf("a stopped daemon rebooted %d times, asked %d", bench.reboots, bench.asked)
	}
}

func durations(ds []time.Duration) []string {
	out := make([]string, 0, len(ds))
	for _, d := range ds {
		out = append(out, d.String())
	}

	return out
}
