// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package supervise

import (
	"context"
	"crypto/rand"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/stein155/soundtap/app/internal/counters"
	"github.com/stein155/soundtap/app/internal/testexec"
)

var errExit1 = errors.New("exit status 1")

func TestSourceProcessesWaitForStop(t *testing.T) {
	t.Parallel()

	procs := NewProcesses()
	release := make(chan struct{})

	procs.Register("SPOTIFY", func() { <-release }, nil)

	done := make(chan struct{})

	go func() {
		procs.Preempt("SPOTIFY", "")
		close(done)
	}()

	select {
	case <-done:
		t.Fatal("preempt returned before process stopped")
	case <-time.After(10 * time.Millisecond):
	}

	close(release)

	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("preempt did not return after process stopped")
	}
}

func TestSourceProcessesPreemptAndKeepOwner(t *testing.T) {
	t.Parallel()

	procs := NewProcesses()

	var stopped []string

	procs.Register("AIRPLAY", func() { stopped = append(stopped, "AIRPLAY") }, nil)
	procs.Register("SPOTIFY", func() { stopped = append(stopped, "SPOTIFY") }, nil)

	procs.Preempt("AIRPLAY", "SPOTIFY")
	procs.Preempt("SPOTIFY", "SPOTIFY")

	if !slices.Equal(stopped, []string{"AIRPLAY"}) {
		t.Fatalf("stopped = %v, want only AIRPLAY", stopped)
	}
}

func TestSourceProcessesYieldBeforeStop(t *testing.T) {
	t.Parallel()

	procs := NewProcesses()
	stopped := 0

	procs.Register("SPOTIFY", func() { stopped++ }, nil)

	yields := true

	procs.SetYield("SPOTIFY", func() bool { return yields })
	procs.Preempt("SPOTIFY", "TUNEIN")

	if stopped != 0 {
		t.Fatal("librespot stopped although it paused")
	}

	yields = false

	procs.Preempt("SPOTIFY", "TUNEIN")

	if stopped != 1 {
		t.Fatal("librespot kept running although pausing failed")
	}
}

// A preempt that lands while a receiver's start keeps failing must not end its
// supervisor: that unregistered the receiver for the rest of the daemon's life.
func TestSuperviseSurvivesPreemptDuringStartRetry(t *testing.T) {
	t.Parallel()

	bin := filepath.Join(t.TempDir(), "receiver")

	writeBin(t, bin, []byte("not an executable format"))

	ctx := t.Context()

	procs := NewProcesses()

	done := make(chan struct{})
	go func() {
		defer close(done)

		Run(ctx, slog.New(slog.DiscardHandler), procs, "AIRPLAY", testSpec("receiver", bin))
	}()

	registered := func() bool {
		procs.mu.Lock()
		defer procs.mu.Unlock()

		return procs.stops["AIRPLAY"] != nil
	}
	for deadline := time.Now().Add(2 * time.Second); !registered(); time.Sleep(10 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("supervisor never registered")
		}
	}

	procs.Restart("AIRPLAY") // lands in the 3 s retry wait after the failed start
	time.Sleep(50 * time.Millisecond)

	select {
	case <-done:
		t.Fatal("supervisor exited after a preempt during its start retry")
	default:
	}

	if !registered() {
		t.Fatal("receiver unregistered after a preempt during its start retry")
	}
}

// A follow change restarts snapclient on purpose: the new run must not wait out the
// crash backoff, or joining a group lags by seconds.
func TestSuperviseRestartsAtOnceAfterDeliberateStop(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	starts := filepath.Join(dir, "starts")

	bin := filepath.Join(dir, "daemon")

	writeBin(t, bin, []byte("#!/bin/sh\necho start >>"+starts+"\nexec sleep 30\n"))

	ctx, cancel := context.WithCancel(context.Background())
	procs := NewProcesses()

	done := make(chan struct{})
	go func() {
		defer close(done)

		Run(ctx, slog.New(slog.DiscardHandler), procs, "daemon", testSpec("daemon", bin))
	}()

	defer func() { cancel(); <-done }()

	waitStarts := func(want int, within time.Duration) {
		t.Helper()

		for deadline := time.Now().Add(within); ; time.Sleep(10 * time.Millisecond) {
			b, _ := os.ReadFile(starts)
			if strings.Count(string(b), "start") >= want {
				return
			}

			if time.Now().After(deadline) {
				t.Fatalf("%d starts not seen within %v", want, within)
			}
		}
	}
	waitStarts(1, 2*time.Second)
	procs.Restart("daemon")
	waitStarts(2, supervisorBackoff/3)
}

// The follower's snapclient died while its group was in standby, so its supervisor waits
// out a crash backoff. A re-follow (restart) or the switch back to MULTIROOM (wake) must
// start it at once, not when the backoff ends. A wake leaves a running one alone.
func TestSuperviseStartsAtOnceFromBackoff(t *testing.T) {
	t.Parallel()

	for _, kick := range []string{"restart", "wake"} {
		t.Run(kick, func(t *testing.T) {
			t.Parallel()

			dir := t.TempDir()
			starts := filepath.Join(dir, "starts")
			bin := filepath.Join(dir, "daemon")
			// The first run dies at once; later runs keep running.
			script := "#!/bin/sh\necho start >>" + starts +
				"\n[ $(wc -l <" + starts + ") -gt 1 ] || exit 1\nexec sleep 30\n"

			writeBin(t, bin, []byte(script))

			ctx, cancel := context.WithCancel(context.Background())
			procs := NewProcesses()

			done := make(chan struct{})
			go func() {
				defer close(done)

				Run(ctx, slog.New(slog.DiscardHandler), procs, "daemon", testSpec("daemon", bin))
			}()
			// Let the supervisor end before the next test starts one.
			defer func() { cancel(); <-done }()

			count := func() int {
				b, _ := os.ReadFile(starts)

				return strings.Count(string(b), "start")
			}
			waitStarts := func(want int, within time.Duration) {
				t.Helper()

				for deadline := time.Now().Add(within); count() < want; time.Sleep(10 * time.Millisecond) {
					if time.Now().After(deadline) {
						t.Fatalf("%d starts not seen within %v", want, within)
					}
				}
			}
			waitStarts(1, 2*time.Second)
			time.Sleep(500 * time.Millisecond) // the first run has died; the supervisor waits 6 s

			if kick == "restart" {
				procs.Restart("daemon")
			} else {
				procs.Wake("daemon")
			}

			waitStarts(2, supervisorBackoff/3)
			procs.Wake("daemon")
			time.Sleep(200 * time.Millisecond)

			if n := count(); n != 2 {
				t.Fatalf("a wake restarted a running process: %d starts", n)
			}
		})
	}
}

func TestRestartPolicyBacksOffResetsAndGivesUp(t *testing.T) {
	t.Parallel()

	policy := freshRestarts()
	for range 10 {
		policy.next(time.Second)
	}

	if policy.wait != supervisorBackoffMax {
		t.Fatalf("rapid exits: backoff %v, want cap %v", policy.wait, supervisorBackoffMax)
	}

	if w, ok := policy.next(supervisorStableRun); w != supervisorBackoff || !ok || policy.rapid != 0 {
		t.Fatalf("after a stable run: wait %v ok %v rapid %d, want %v true 0", w, ok, policy.rapid, supervisorBackoff)
	}

	var total time.Duration

	for i := 1; i < supervisorMaxRapid; i++ {
		w, ok := policy.next(0)
		if !ok {
			t.Fatalf("short run %d: resting already", i)
		}

		total += w
	}
	// Bounded, yet long enough for a cause that clears after boot.
	if total < 10*time.Minute || total > 20*time.Minute {
		t.Fatalf("19 short runs span %v", total)
	}
	// The 20th rests, it does not stop for good: an internet outage ends, and librespot
	// exits within seconds of every start until it does.
	if w, ok := policy.next(0); ok || w != supervisorRest {
		t.Fatalf("20th short run: wait %v ok %v, want the %v rest", w, ok, supervisorRest)
	}

	if w, ok := policy.next(0); !ok || w != supervisorBackoff*2 {
		t.Fatalf("after the rest: wait %v ok %v, want a fresh ladder", w, ok)
	}
}

// /api/health counts a run that ended on its own (ADR 0127), not a deliberate stop.
func TestSuperviseCountsCrashesNotDeliberateStops(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	starts := filepath.Join(dir, "starts")
	bin := filepath.Join(dir, "daemon")
	// The first run dies at once; later runs keep running.
	script := "#!/bin/sh\necho start >>" + starts + "\n[ $(wc -l <" + starts + ") -gt 1 ] || exit 1\nexec sleep 30\n"

	writeBin(t, bin, []byte(script))

	name := uniqueName("counted-daemon")
	ctx, cancel := context.WithCancel(context.Background())
	procs := NewProcesses()

	done := make(chan struct{})
	go func() {
		defer close(done)

		Run(ctx, slog.New(slog.DiscardHandler), procs, name, testSpec(name, bin))
	}()

	defer func() { cancel(); <-done }()

	count := func() int {
		b, _ := os.ReadFile(starts)

		return strings.Count(string(b), "start")
	}
	waitFor := func(what string, ok func() bool) {
		t.Helper()

		for deadline := time.Now().Add(2 * time.Second); !ok(); time.Sleep(10 * time.Millisecond) {
			if time.Now().After(deadline) {
				t.Fatal(what)
			}
		}
	}
	waitFor("the crash was not counted", func() bool { return counters.DaemonRestarts()[name] >= 1 })
	procs.Wake(name) // out of the backoff: the second run keeps running
	waitFor("no second start", func() bool { return count() >= 2 })
	procs.Restart(name)
	waitFor("no start after the deliberate stop", func() bool { return count() >= 3 })

	if n := counters.DaemonRestarts()[name]; n != 1 {
		t.Errorf("%d restarts counted, want the one crash", n)
	}

	if _, ok := counters.CrashLoops()[name]; ok {
		t.Error("one crash recorded as a crash loop")
	}
}

// The 20th short run in a row puts the daemon to rest and records a crash loop, which the
// crash report offers (ADR 0126).
func TestSuperviseRecordsCrashLoop(t *testing.T) {
	t.Parallel()

	name := uniqueName("looping-daemon")
	sup := &supervisor{
		log: slog.New(slog.DiscardHandler), spec: testSpec(name, ""), out: nil,
		stop: nil, wake: nil, restarts: freshRestarts(),
	}
	sup.restarted()

	if _, ok := counters.CrashLoops()[name]; ok {
		t.Fatal("a restart recorded as a crash loop")
	}

	sup.restarted()
	sup.crashLooped(errExit1)

	loop, ok := counters.CrashLoops()[name]
	if !ok || loop.Err != "exit status 1" || loop.Runs != supervisorMaxRapid || loop.Count != 1 {
		t.Errorf("crash loop %+v, %v", loop, ok)
	}

	if n := counters.DaemonRestarts()[name]; n != 2 {
		t.Errorf("%d restarts, want 2", n)
	}
}

// The counters are the process's: a daemon name of its own per run, so a second run
// (go test -count) starts from zero.
func uniqueName(base string) string { return base + "-" + rand.Text() }

// writeBin writes an executable the test then runs. No parallel test may fork meanwhile: the
// child would hold the file open for writing until its exec, and starting it would fail with
// "text file busy" (golang.org/issue/22315), putting the supervisor into its start retry.
func writeBin(t *testing.T, path string, content []byte) {
	t.Helper()

	err := testexec.WriteFile(path, content, 0o755)
	if err != nil {
		t.Fatal(err)
	}
}

// testSpec is a daemon run as root with no arguments and no extra environment.
func testSpec(name, bin string) Spec {
	return Spec{Name: name, Bin: bin, Args: func() []string { return nil }, Env: nil, User: "", Caps: nil, Out: nil}
}

// A stop must not wait on a process that ignores SIGTERM, nor on a child it left behind
// holding its output pipe: librespot's pause hook sleeps 60 s in the background, and a
// Spotify switch-off took 59 s to apply (2026-12-12).
func TestStopIsBoundedByTheGrace(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	starts := filepath.Join(dir, "starts")
	bin := filepath.Join(dir, "daemon")

	writeBin(t, bin, []byte("#!/bin/sh\ntrap '' TERM\necho start >>"+starts+"\nsleep 60 &\nexec sleep 60\n"))

	ctx, cancel := context.WithCancel(context.Background())
	procs := NewProcesses()
	done := make(chan struct{})

	go func() {
		defer close(done)

		Run(ctx, slog.New(slog.DiscardHandler), procs, "daemon", testSpec("daemon", bin))
	}()

	started := func() bool {
		b, _ := os.ReadFile(starts)

		return len(b) > 0
	}
	for deadline := time.Now().Add(5 * time.Second); !started(); time.Sleep(10 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("daemon did not start")
		}
	}

	limit := 3*stopGrace + time.Second

	began := time.Now()

	procs.Restart("daemon")

	if took := time.Since(began); took > limit {
		t.Errorf("restart took %v, want under %v", took, limit)
	}

	began = time.Now()

	cancel()

	select {
	case <-done:
		if took := time.Since(began); took > limit {
			t.Errorf("stop took %v, want under %v", took, limit)
		}
	case <-time.After(30 * time.Second):
		t.Fatal("Run did not return after its context ended")
	}
}

// The rest after a crash loop is recorded while it lasts, and a wake ends it (ADR 0157): a
// Spotify preset wakes librespot, which then runs while the rest would still have gone on.
func TestRestIsRecordedWhileItLasts(t *testing.T) {
	t.Parallel()

	name := uniqueName("resting-daemon")
	sup := &supervisor{
		log: slog.New(slog.DiscardHandler), spec: testSpec(name, ""), out: nil,
		stop: nil, wake: make(chan struct{}), restarts: freshRestarts(),
	}
	resting := func() bool { return slices.Contains(counters.Resting(), name) }
	done := make(chan bool)

	go func() { done <- sup.rest(t.Context(), supervisorRest) }()

	for !resting() {
		time.Sleep(time.Millisecond)
	}

	sup.wake <- struct{}{}

	if !<-done {
		t.Fatal("rest ended the supervisor")
	}

	if resting() {
		t.Error("still resting after the wake")
	}

	// A backoff is no rest.
	go func() { done <- sup.rest(t.Context(), supervisorBackoff) }()

	time.Sleep(10 * time.Millisecond)

	if resting() {
		t.Error("a backoff recorded as a rest")
	}

	sup.wake <- struct{}{}

	<-done
}

// The self-test after an update reads whether each supervised daemon runs (ADR 0158): up
// while it runs, down while its supervisor waits to start it again, gone once nobody wants it.
func TestSuperviseRecordsWhetherTheDaemonRuns(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	bin := filepath.Join(dir, "daemon")
	gate := filepath.Join(dir, "run")

	// Runs while the gate file is there, and exits at once without it.
	writeBin(t, bin, []byte("#!/bin/sh\nwhile [ -e "+gate+" ]; do sleep 0.02; done\nexit 1\n"))
	writeBin(t, gate, nil)

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	name := "selftest-daemon"

	go func() {
		defer close(done)

		Run(ctx, slog.New(slog.DiscardHandler), NewProcesses(), "daemon", testSpec(name, bin))
	}()

	defer func() { cancel(); <-done }()

	wait := func(want string) {
		t.Helper()

		for deadline := time.Now().Add(2 * time.Second); ; time.Sleep(10 * time.Millisecond) {
			up, found := counters.DaemonsUp()[name]

			got := "gone"
			if found {
				got = map[bool]string{true: "up", false: "down"}[up]
			}

			if got == want {
				return
			}

			if time.Now().After(deadline) {
				t.Fatalf("daemon %s, want %s", got, want)
			}
		}
	}
	wait("up")

	err := os.Remove(gate)
	if err != nil {
		t.Fatal(err)
	}

	wait("down")
	cancel()
	<-done
	wait("gone")
}
