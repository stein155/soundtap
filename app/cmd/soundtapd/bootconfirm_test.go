// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package main

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stein155/soundtap/app/internal/bco"
	"github.com/stein155/soundtap/app/internal/counters"
)

type confirmRecorder struct{ n atomic.Int32 }

func (c *confirmRecorder) ConfirmBoot() error {
	c.n.Add(1)

	return nil
}

func quickConfirm(t *testing.T) {
	t.Helper()

	after, poll, backoff := bootConfirmAfter, bootConfirmPoll, bootConfirmBackoff
	bootConfirmAfter, bootConfirmPoll, bootConfirmBackoff = time.Millisecond, time.Millisecond, time.Millisecond

	t.Cleanup(func() { bootConfirmAfter, bootConfirmPoll, bootConfirmBackoff = after, poll, backoff })
}

// flakyConfirm fails its first fails confirmations, then confirms.
type flakyConfirm struct {
	fails int32
	n     atomic.Int32
}

var errFakeEnvWrite = errors.New("fw_setenv: environment did not read back")

func (f *flakyConfirm) ConfirmBoot() error {
	if f.n.Add(1) <= f.fails {
		return errFakeEnvWrite
	}

	return nil
}

// A confirmation whose environment write fails once is tried again, and the boot is
// confirmed; one that keeps failing is given up after bootConfirmTries, without writing the
// environment for the rest of the uptime.
//
//nolint:paralleltest // swaps package variables other tests read: bootConfirmAfter, bootConfirmPoll
func TestConfirmBootRetriesTheWriteBounded(t *testing.T) {
	quickConfirm(t)

	met := []bootCheck{func(context.Context) string { return "" }}

	once := &flakyConfirm{fails: 1, n: atomic.Int32{}}
	gate := newBootGate()
	confirmBoot(t.Context(), once, gate, met, quietLog())

	if n := once.n.Load(); n != 2 {
		t.Fatalf("a failed write then a good one: %d tries, want 2", n)
	}

	if !gate.awaitAttempt(t.Context(), time.Second) {
		t.Fatal("the outcome was not reported")
	}

	always := &flakyConfirm{fails: 1 << 30, n: atomic.Int32{}}
	gate = newBootGate()

	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()

	confirmBoot(ctx, always, gate, met, quietLog())

	if n := always.n.Load(); n != bootConfirmTries {
		t.Fatalf("a write that keeps failing: %d tries, want %d", n, bootConfirmTries)
	}

	if !gate.awaitAttempt(t.Context(), time.Second) {
		t.Fatal("giving up was not reported")
	}
}

// runConfirm runs confirmBoot until it returns or d passed, and says how often it confirmed.
func runConfirm(t *testing.T, gate *bootGate, checks []bootCheck, d time.Duration) int32 {
	t.Helper()

	ctx, cancel := context.WithTimeout(context.Background(), d)
	defer cancel()

	var rec confirmRecorder
	confirmBoot(ctx, &rec, gate, checks, quietLog())

	return rec.n.Load()
}

//nolint:paralleltest // swaps package variables other tests read: bootConfirmAfter, bootConfirmPoll
func TestConfirmBootOnlyWhenTheAPIAnswers(t *testing.T) {
	quickConfirm(t)

	up := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	defer up.Close()

	gate := newBootGate()
	if n := runConfirm(t, gate, gate.checks(up.URL), 5*time.Second); n != 1 {
		t.Fatalf("answering API: confirmed %d times", n)
	}

	down := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	defer down.Close()

	gate = newBootGate()
	if n := runConfirm(t, gate, gate.checks(down.URL), 200*time.Millisecond); n != 0 {
		t.Fatalf("failing API: confirmed %d times", n)
	}
}

// One slow answer used to leave a good boot unconfirmed for its whole uptime, and the next
// reboots counted towards a rollback. The API is asked again until it answers.
//
//nolint:paralleltest // swaps package variables other tests read: bootConfirmAfter, bootConfirmPoll
func TestConfirmBootAsksTheAPIAgain(t *testing.T) {
	quickConfirm(t)

	var asked atomic.Int32

	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if asked.Add(1) < 3 {
			w.WriteHeader(http.StatusServiceUnavailable)
		}
	}))
	defer api.Close()

	gate := newBootGate()

	counters.Reset()
	t.Cleanup(counters.Reset)

	if n := runConfirm(t, gate, gate.checks(api.URL), 5*time.Second); n != 1 || asked.Load() != 3 {
		t.Fatalf("confirmed %d times after %d probes, want once after 3", n, asked.Load())
	}
	// /api/health counts the two looks that found the boot not good yet (ADR 0127).
	if n := counters.BootConfirmRetries.Load(); n != 2 {
		t.Errorf("%d boot confirm retries, want 2", n)
	}
}

//nolint:paralleltest // swaps package variables other tests read: bootConfirmAfter
func TestConfirmBootWaitsTheMinute(t *testing.T) {
	after := bootConfirmAfter
	bootConfirmAfter = time.Hour

	t.Cleanup(func() { bootConfirmAfter = after })

	met := func(context.Context) string { return "" }
	if n := runConfirm(t, newBootGate(), []bootCheck{met}, 50*time.Millisecond); n != 0 {
		t.Fatalf("confirmed %d times before bootConfirmAfter", n)
	}
}

// Every model but the ST20 waits for the API alone: no network, no audio. A speaker with no
// router, or with its audio broken, still keeps a good image.
func TestConfirmBootChecksNoNetwork(t *testing.T) {
	t.Parallel()

	gate := newBootGate()
	if n := len(gate.checks("http://127.0.0.1:1/api/version")); n != 1 {
		t.Fatalf("%d checks, want the API probe alone", n)
	}
}

// The ST20 confirms only once its BCO install step is over and our BCO app's link is up: a
// slot whose BCO image does not come up rolls back, and the other slot puts its own back.
//
//nolint:paralleltest // swaps package variables other tests read: bootConfirmAfter, bootConfirmPoll
func TestConfirmBootOnTheST20WaitsForTheBCO(t *testing.T) {
	quickConfirm(t)

	api := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	defer api.Close()

	netDir := t.TempDir()
	newST20 := func() *bootGate {
		gate := newBootGate()
		gate.netDir = netDir
		gate.waitForBCO()

		return gate
	}
	link := filepath.Join(netDir, "bcolink0")

	// Flash still running, link up (the old app): not yet.
	err := os.WriteFile(link, nil, 0o644)
	if err != nil {
		t.Fatal(err)
	}

	gate := newST20()
	if n := runConfirm(t, gate, gate.checks(api.URL), 100*time.Millisecond); n != 0 {
		t.Fatalf("confirmed %d times during the BCO install", n)
	}
	// Install over, no link: our app does not run, so not either.
	err = os.Remove(link)
	if err != nil {
		t.Fatal(err)
	}

	gate = newST20()
	gate.bcoDone()

	if n := runConfirm(t, gate, gate.checks(api.URL), 100*time.Millisecond); n != 0 {
		t.Fatalf("confirmed %d times without bcolink0", n)
	}
	// The install ends and the link comes up while confirmBoot waits: confirmed then.
	gate = newST20()

	go func() {
		time.Sleep(20 * time.Millisecond)
		gate.bcoDone()

		_ = os.WriteFile(link, nil, 0o644)
	}()

	if n := runConfirm(t, gate, gate.checks(api.URL), 5*time.Second); n != 1 {
		t.Fatalf("BCO installed and linked: confirmed %d times", n)
	}

	if !gate.awaitAttempt(context.Background(), time.Second) {
		t.Fatal("the attempt was not reported to the BCO reboot")
	}
}

// The reboot after a first install of our BCO app waits for the confirmation, bounded.
func TestAwaitAttemptIsBounded(t *testing.T) {
	t.Parallel()

	gate := newBootGate()
	start := time.Now()

	if gate.awaitAttempt(context.Background(), 20*time.Millisecond) {
		t.Fatal("an attempt that never came was reported")
	}

	if time.Since(start) > time.Second {
		t.Fatal("awaitAttempt did not keep to its bound")
	}

	gate.bcoDone() // no BCO step on this model: a no-op
}

// Errors the fake BCO install step fails with.
var (
	errFakeCutOff = errors.New("cut off")
	errFakeTFTP   = errors.New("tftp")
)

// fakeBCO is the BCO install step's world for keepBCOInstalled.
type fakeBCO struct {
	own     bool
	guarded bool    // a trial guard answers for an image whose app does not come up
	results []error // one per attempt; past the end, success
	busy    int     // how many lock attempts find it busy
	tries   int
	waits   []time.Duration
}

func (f *fakeBCO) lock() (func(), bool) {
	if f.busy > 0 {
		f.busy--

		return nil, false
	}

	return func() {}, true
}

func (f *fakeBCO) attempt(context.Context) (bool, error) {
	f.tries++
	if f.tries <= len(f.results) && f.results[f.tries-1] != nil {
		return false, f.results[f.tries-1]
	}

	f.own = true

	return true, nil
}

func (f *fakeBCO) wait(_ context.Context, d time.Duration) bool {
	f.waits = append(f.waits, d)

	return true
}

func (f *fakeBCO) run() bool {
	return keepBCOInstalled(context.Background(), f.lock, f.attempt, func() bool { return f.own },
		func() bool { return f.guarded }, f.wait, quietLog())
}

//nolint:paralleltest // changes package-wide state other tests read: confirmPending
func TestKeepBCOInstalledRetriesWithoutOwnApp(t *testing.T) {
	cut := errFakeCutOff

	fake := &fakeBCO{guarded: false, own: false, results: []error{cut, cut, cut, cut}, busy: 0, tries: 0, waits: nil}
	if !fake.run() || fake.tries != 5 {
		t.Fatalf("flashed after %d tries, want the fifth", fake.tries)
	}

	want := []time.Duration{5 * time.Minute, 10 * time.Minute, 20 * time.Minute, 40 * time.Minute}
	if len(fake.waits) != len(want) {
		t.Fatalf("waits %v, want %v", fake.waits, want)
	}

	for i := range want {
		if fake.waits[i] != want[i] {
			t.Fatalf("waits %v, want %v", fake.waits, want)
		}
	}
}

//nolint:paralleltest // changes package-wide state other tests read: confirmPending
func TestKeepBCOInstalledLeavesOwnAppAlone(t *testing.T) {
	// A failed flash that left our own app running is not retried: the LAN runs through it.
	fake := &fakeBCO{guarded: false, own: true, results: []error{errFakeTFTP}, busy: 0, tries: 0, waits: nil}
	if fake.run() || fake.tries != 1 || len(fake.waits) != 0 {
		t.Fatalf("tries=%d waits=%v", fake.tries, fake.waits)
	}
	// Busy with our app on the BCO: next boot.
	fake = &fakeBCO{guarded: false, own: true, results: nil, busy: 1, tries: 0, waits: nil}
	if fake.run() || fake.tries != 0 {
		t.Fatalf("busy lock: tries=%d", fake.tries)
	}
	// Busy without it: waited out, then installed.
	fake = &fakeBCO{guarded: false, own: false, results: nil, busy: 2, tries: 0, waits: nil}
	if !fake.run() || fake.tries != 1 || len(fake.waits) != 2 {
		t.Fatalf("busy without own app: tries=%d waits=%v", fake.tries, fake.waits)
	}
}

//nolint:paralleltest // changes package-wide state other tests read: confirmPending
func TestKeepBCOInstalledStopsWithTheDaemon(t *testing.T) {
	fake := &fakeBCO{guarded: false, own: false, results: []error{errFakeCutOff}, busy: 0, tries: 0, waits: nil}

	stopped := func(context.Context, time.Duration) bool { return false }
	ownApp := func() bool { return fake.own }

	never := func() bool { return false }
	if keepBCOInstalled(context.Background(), fake.lock, fake.attempt, ownApp, never, stopped, quietLog()) ||
		fake.tries != 1 {
		t.Fatalf("tries=%d after the daemon stopped", fake.tries)
	}
}

// RC row 758: on a trial boot, an image that was written but whose app does not come up is
// not written again; the trial guard decides about the slot. Without the guard it is.
//
//nolint:paralleltest // changes package-wide state other tests read: confirmPending
func TestKeepBCOInstalledLeavesWrittenImageToTheGuard(t *testing.T) {
	notUp := fmt.Errorf("%w: hung", bco.ErrAppNotUp)

	fake := &fakeBCO{guarded: true, own: false, results: []error{notUp, notUp, notUp}, busy: 0, tries: 0, waits: nil}
	if fake.run() || fake.tries != 1 || len(fake.waits) != 0 {
		t.Fatalf("guarded: tries=%d waits=%v, want one try", fake.tries, fake.waits)
	}

	fake = &fakeBCO{guarded: false, own: false, results: []error{notUp, notUp}, busy: 0, tries: 0, waits: nil}
	if !fake.run() || fake.tries != 3 {
		t.Fatalf("unguarded: tries=%d, want the third", fake.tries)
	}
	// A failed flash is still retried on a guarded boot.
	fake = &fakeBCO{guarded: true, own: false, results: []error{errFakeTFTP}, busy: 0, tries: 0, waits: nil}
	if !fake.run() || fake.tries != 2 {
		t.Fatalf("failed flash, guarded: tries=%d, want the second", fake.tries)
	}
}
