// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package main

import (
	"context"
	"errors"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stein155/soundtap/app/internal/audio"
	"github.com/stein155/soundtap/app/internal/speaker"
	"github.com/stein155/soundtap/app/internal/web"
	"github.com/stein155/soundtap/app/internal/web/firmware"
)

var errOwnerFake = errors.New("fw_setenv: did not read back")

// ownerBench is an ownerTrial over fakes, with waits of a millisecond.
type ownerBench struct {
	trial     *ownerTrial
	attempted chan struct{}
	confirmed atomic.Bool
	online    atomic.Bool
	up        atomic.Int64 // the uptime, a time.Duration
	reads     atomic.Int32
	readFails int32 // the first reads of the environment that fail

	mu     sync.Mutex
	backs  int
	errs   []error // what each way back answers in turn; nil once they ran out
	failed func()  // the last way back's failed
}

// newOwnerBench is a bench on trial, online, just started, whose U-Boot counts boots.
func newOwnerBench(t *testing.T) *ownerBench {
	t.Helper()

	bench := &ownerBench{attempted: make(chan struct{})}
	bench.online.Store(true)

	dir := t.TempDir()
	bench.trial = newOwnerTrial(&ownerTrialDeps{
		approval: filepath.Join(dir, trialApprovedName), address: filepath.Join(dir, "trial-address"),
		onTrial: func() (bool, error) {
			if bench.reads.Add(1) <= bench.readFails {
				return false, errOwnerFake
			}

			return true, nil
		},
		goBack: func(failed func()) error {
			bench.mu.Lock()
			defer bench.mu.Unlock()

			bench.backs++
			bench.failed = failed

			if len(bench.errs) == 0 {
				return nil
			}

			err := bench.errs[0]
			bench.errs = bench.errs[1:]

			return err
		},
		confirmed: bench.confirmed.Load, attempted: bench.attempted, online: bench.online.Load,
		uptime: func() time.Duration { return time.Duration(bench.up.Load()) },
		boot:   countedBoot(t),
		poll:   time.Millisecond, retry: time.Millisecond, approvalWait: 10 * time.Millisecond,
		log: quietLog(),
	})

	return bench
}

func (b *ownerBench) wentBack() int {
	b.mu.Lock()
	defer b.mu.Unlock()

	return b.backs
}

// start runs the trial until it is over or the test ends, and returns once it waits for its
// owner.
func (b *ownerBench) start(t *testing.T) <-chan struct{} {
	t.Helper()

	over := make(chan struct{})

	go func() {
		defer close(over)

		b.trial.run(t.Context())
	}()

	eventually(t, "the trial to wait for its owner", func() bool {
		active, _ := b.trial.State()

		return active
	})

	return over
}

func eventually(t *testing.T, what string, met func() bool) {
	t.Helper()

	for deadline := time.Now().Add(5 * time.Second); !met(); time.Sleep(time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("waited in vain for %s", what)
		}
	}
}

// ends waits for the trial's run to end.
func ends(t *testing.T, over <-chan struct{}) {
	t.Helper()

	select {
	case <-over:
	case <-time.After(5 * time.Second):
		t.Fatal("the trial still runs")
	}
}

// The boot confirms only after the owner approved; the approval is on the speaker then, and
// nothing goes back any more, however long the boot lasts.
func TestOwnerTrialApproved(t *testing.T) {
	t.Parallel()

	bench := newOwnerBench(t)
	over := bench.start(t)
	gate := quickGate()
	gate.owner = bench.trial.settled

	if n := runConfirm(t, gate, nil, 50*time.Millisecond); n != 0 {
		t.Fatalf("confirmed %d times without the owner", n)
	}

	var rec confirmRecorder

	gate = quickGate()
	gate.owner = bench.trial.settled
	bench.trial.attempted = gate.attempted

	go confirmBoot(t.Context(), confirmFunc(func() error {
		bench.confirmed.Store(true)

		return rec.ConfirmBoot()
	}), gate, nil, quietLog())

	err := bench.trial.Approve(t.Context())
	if err != nil {
		t.Fatal(err)
	}

	eventually(t, "the confirmation", func() bool { return rec.n.Load() == 1 })
	ends(t, over)
	bench.up.Store(int64(2 * ownerTrialLimit))

	if active, _ := bench.trial.State(); active || bench.trial.overdue() != "" {
		t.Error("still on trial after the approval")
	}

	if got, readErr := os.ReadFile(bench.trial.approval); string(got) != "approved\n" {
		t.Errorf("stored approval %q, %v", got, readErr)
	}

	for what, err := range map[string]error{
		"a second approval": bench.trial.Approve(t.Context()), "going back": bench.trial.GoBack(),
		"the test sound": bench.trial.Sound(t.Context()),
	} {
		if !errors.Is(err, web.ErrNoTrial) {
			t.Errorf("%s after the approval: %v, want ErrNoTrial", what, err)
		}
	}

	if bench.wentBack() != 0 {
		t.Error("went back after the approval")
	}
}

type confirmFunc func() error

func (f confirmFunc) ConfirmBoot() error { return f() }

// An approval that cannot be stored approves nothing: the trial goes on.
func TestOwnerTrialApprovalNotStored(t *testing.T) {
	t.Parallel()

	bench := newOwnerBench(t)
	bench.trial.approval = filepath.Join(t.TempDir(), "gone", trialApprovedName)
	bench.start(t)

	if bench.trial.Approve(t.Context()) == nil {
		t.Fatal("approved without storing it")
	}

	if active, _ := bench.trial.State(); !active {
		t.Error("the trial ended")
	}

	select {
	case <-bench.trial.settled:
		t.Error("the boot may confirm")
	default:
	}
}

// A confirmation that failed for good is told; one still on its way is not a failure.
func TestOwnerTrialApprovalAndTheConfirmation(t *testing.T) {
	t.Parallel()

	bench := newOwnerBench(t)
	bench.start(t)

	err := bench.trial.Approve(t.Context())
	if err != nil {
		t.Errorf("an approval in the first minute: %v", err)
	}

	bench = newOwnerBench(t)
	bench.start(t)
	close(bench.attempted) // confirmBoot gave its tries up

	err = bench.trial.Approve(t.Context())
	if !errors.Is(err, web.ErrApprovedUnconfirmed) || !exists(bench.trial.approval) {
		t.Errorf("a failed confirmation: %v, approval kept %v", err, exists(bench.trial.approval))
	}
}

// Without a trial the boot confirms by itself: the speaker was approved before, the slot is
// not on trial, or the environment cannot be read, which holds no trial U-Boot could count.
func TestOwnerTrialNone(t *testing.T) {
	t.Parallel()

	for name, set := range map[string]func(*ownerBench){
		"approved before": func(b *ownerBench) {
			must(t, writeTrialApproval(b.trial.approval))
			b.up.Store(int64(2 * ownerTrialLimit))
		},
		"not on trial": func(b *ownerBench) { b.trial.onTrial = func() (bool, error) { return false, nil } },
		"never read":   func(b *ownerBench) { b.readFails = ownerTrialTries },
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			bench := newOwnerBench(t)
			set(bench)
			bench.trial.run(t.Context())

			gate := quickGate()
			gate.owner = bench.trial.settled

			if n := runConfirm(t, gate, nil, 5*time.Second); n != 1 {
				t.Errorf("confirmed %d times, want 1", n)
			}

			if active, left := bench.trial.State(); active || left != 0 || bench.wentBack() != 0 {
				t.Errorf("active %v, %v left, went back %d times", active, left, bench.wentBack())
			}
		})
	}
}

// One failed read of the environment does not confirm a boot its owner has not seen.
func TestOwnerTrialReadsTheEnvironmentAgain(t *testing.T) {
	t.Parallel()

	bench := newOwnerBench(t)
	bench.readFails = ownerTrialTries - 1
	bench.start(t)

	if n := bench.reads.Load(); n != ownerTrialTries {
		t.Errorf("read %d times, want %d", n, ownerTrialTries)
	}
}

// The limits count from power-on: 24 hours for an answer, one hour for a first address, which
// is enough once seen, also for a restarted soundtapd.
func TestOwnerTrialLimits(t *testing.T) {
	t.Parallel()

	for _, test := range []struct {
		name          string
		online, there bool // an address now; one earlier in this boot
		up            time.Duration
		left          time.Duration
	}{
		{"just started", true, false, time.Minute, ownerTrialLimit - time.Minute},
		{"a second before the day is over", true, false, ownerTrialLimit - time.Second, time.Second},
		{"a day without an answer", true, false, ownerTrialLimit, 0},
		{"no address yet", false, false, time.Minute, ownerTrialOffline - time.Minute},
		{"an hour without an address", false, false, ownerTrialOffline, 0},
		{"an address after 59 minutes", true, false, 59 * time.Minute, ownerTrialLimit - 59*time.Minute},
		{"it had an address and lost it", false, true, 3 * time.Hour, ownerTrialLimit - 3*time.Hour},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			bench := newOwnerBench(t)
			bench.online.Store(test.online)
			bench.up.Store(int64(test.up))

			if test.there {
				must(t, os.WriteFile(bench.trial.address, nil, 0o600))
				bench.trial = newOwnerTrial(&bench.trial.ownerTrialDeps) // soundtapd restarted
			}

			bench.trial.state = ownerTrialWaiting

			if active, left := bench.trial.State(); !active || left != test.left {
				t.Errorf("active %v with %v left, want %v", active, left, test.left)
			}

			if over := bench.trial.overdue() != ""; over != (test.left == 0) {
				t.Errorf("goes back: %v with %v left", over, test.left)
			}

			if exists(bench.trial.address) != (test.online || test.there) {
				t.Error("the address marker does not say whether this boot had an address")
			}
		})
	}
}

// Past its limit the speaker goes back once, says why where a restart keeps it, and the trial
// takes no other answer while the restart is on its way.
func TestOwnerTrialGoesBackByItself(t *testing.T) {
	t.Parallel()

	for why, set := range map[string]func(*ownerBench){
		"no answer in 24h": func(b *ownerBench) { b.up.Store(int64(ownerTrialLimit)) },
		"no network address in 1h": func(b *ownerBench) {
			b.online.Store(false)
			b.up.Store(int64(ownerTrialOffline))
		},
	} {
		t.Run(why, func(t *testing.T) {
			t.Parallel()

			bench := newOwnerBench(t)
			set(bench)

			go bench.trial.run(t.Context())

			eventually(t, "the note of the way back", func() bool {
				trace, _ := os.ReadFile(bench.trial.boot.trace)

				return strings.Contains(string(trace), why)
			})
			time.Sleep(20 * time.Millisecond) // some polls more

			if n := bench.wentBack(); n != 1 {
				t.Errorf("went back %d times, want once", n)
			}

			err := bench.trial.Approve(t.Context())
			if !errors.Is(err, web.ErrNoTrial) || exists(bench.trial.approval) {
				t.Errorf("approved while going back: %v", err)
			}
		})
	}
}

// Writes to the environment that keep failing are given up after ownerTrialTries, and so are
// restarts that do not work; an operation that holds the lock is only waited for.
func TestOwnerTrialGoingBackIsBounded(t *testing.T) {
	t.Parallel()

	bench := newOwnerBench(t)
	bench.up.Store(int64(ownerTrialLimit))
	bench.errs = []error{
		firmware.ErrInstallBusy, firmware.ErrInstallBusy, firmware.ErrInstallBusy, firmware.ErrInstallBusy,
		errOwnerFake, errOwnerFake, errOwnerFake, errOwnerFake, errOwnerFake,
	}
	bench.trial.run(t.Context())

	if n := bench.wentBack(); n != 4+ownerTrialTries {
		t.Errorf("asked %d times, want the 4 busy ones and %d failures", n, ownerTrialTries)
	}

	if active, _ := bench.trial.State(); !active {
		t.Error("the owner can no longer answer")
	}

	// A restart that did not work gives the trial back to its owner.
	bench = newOwnerBench(t)
	bench.start(t)
	must(t, bench.trial.GoBack())

	if active, _ := bench.trial.State(); active {
		t.Error("still waits while the restart is on its way")
	}

	bench.failed()

	if active, _ := bench.trial.State(); !active {
		t.Error("does not wait after the restart failed")
	}
}

// Where U-Boot does not count starts a restart leads back here: nothing goes back, by itself
// or when asked, and the owner can still approve.
func TestOwnerTrialWithoutACountingUBoot(t *testing.T) {
	t.Parallel()

	bench := newOwnerBench(t)
	bench.trial.boot = tempBootFiles(t)
	bench.up.Store(int64(ownerTrialLimit))
	bench.trial.run(t.Context())

	err := bench.trial.GoBack()
	if !errors.Is(err, web.ErrNoWayBack) || bench.wentBack() != 0 {
		t.Errorf("GoBack = %v, went back %d times", err, bench.wentBack())
	}

	must(t, bench.trial.Approve(t.Context()))
}

// Only a flashed speaker of an untested model gets a trial; the boot gate of every other
// board waits for nothing new.
//
//nolint:paralleltest // sets the environment and the process-wide board
func TestOwnerTrialOnlyOnUntestedModels(t *testing.T) {
	saved := board

	t.Cleanup(func() { board = saved })

	for _, test := range []struct {
		firmware          string
		untested, preview bool
	}{
		{"1", false, false}, {"1", false, true}, {"", true, false},
	} {
		t.Setenv("SOUNDTAP_FIRMWARE", test.firmware)

		board.Untested, board.Preview = test.untested, test.preview
		gate := newBootGate()

		if startOwnerTrial(t.Context(), nil, gate, t.TempDir(), quietLog()) != nil || gate.owner != nil {
			t.Errorf("%+v: a trial", test)
		}
	}
}

// The approval is about the speaker, not its owner's settings: a factory reset keeps it, or
// the next update would ask again and, unanswered, bring Bose's software back.
func TestFactoryResetKeepsTheTrialsApproval(t *testing.T) {
	t.Parallel()

	home := filepath.Join(t.TempDir(), "home")
	must(t, os.MkdirAll(home, 0o755))

	approval := filepath.Join(home, trialApprovedName)
	must(t, writeTrialApproval(approval))
	factoryReset(t.Context(), home, filepath.Join(t.TempDir(), "wifi.conf"), nil, quietLog(), func() {})

	if !exists(approval) {
		t.Error("the factory reset removed the approval")
	}
}

func TestHasLANAddress(t *testing.T) {
	t.Parallel()

	const live = net.FlagUp | net.FlagRunning

	for _, test := range []struct {
		name  string
		iface ifaceIPs
		want  bool
	}{
		{"Wi-Fi", ifaceIPs{"wlan0", live, []net.IP{net.ParseIP("192.168.1.20")}}, true},
		{"Ethernet", ifaceIPs{"eth0", live, []net.IP{net.ParseIP("10.0.0.5")}}, true},
		{"IPv6 alone", ifaceIPs{"wlan0", live, []net.IP{net.ParseIP("fd00::5")}}, true},
		{"link-local alone", ifaceIPs{"wlan0", live, []net.IP{net.ParseIP("169.254.3.4")}}, false},
		{"IPv6 link-local alone", ifaceIPs{"wlan0", live, []net.IP{net.ParseIP("fe80::1")}}, false},
		{"no cable", ifaceIPs{"eth0", net.FlagUp, []net.IP{net.ParseIP("10.0.0.5")}}, false},
		{"the setup network", ifaceIPs{"wlan1", live, []net.IP{net.ParseIP("192.168.4.1")}}, false},
		{"loopback", ifaceIPs{"lo", live, []net.IP{net.ParseIP("127.0.0.1")}}, false},
		{"USB gadget", ifaceIPs{"usb0", live, []net.IP{net.ParseIP("192.168.7.2")}}, false},
	} {
		if got := hasLANAddress([]ifaceIPs{test.iface}); got != test.want {
			t.Errorf("%s: %v, want %v", test.name, got, test.want)
		}
	}
}

// The test sound says "playing" only once its own samples reach the DAC.
func TestTrialSound(t *testing.T) {
	t.Parallel()

	for _, test := range []struct {
		name          string
		level         int
		starts, flows bool // the arbiter takes the clip; samples reach the DAC
		noArbiter     bool
		want          error
	}{
		{"heard", 20, true, true, false, nil},
		{"muted", 0, true, true, false, web.ErrTrialMuted},
		{"the amplifier never gets ready", 20, false, true, false, web.ErrTrialSilent},
		{"the DAC takes nothing", 20, true, false, false, web.ErrTrialSilent},
		{"no arbiter", 20, true, true, true, web.ErrTrialSilent},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			var (
				played []speaker.Notification
				blocks uint64
			)

			sound := &trialSound{
				url: "http://127.0.0.1/clip",
				play: func(_ context.Context, n speaker.Notification) error {
					played = append(played, n)

					return nil
				},
				level:      func() int { return test.level },
				announcing: func() bool { return test.starts && len(played) > 0 },
				health: func() audio.Health {
					if test.flows {
						blocks++
					}

					return audio.Health{SinkNonzeroBlocks: blocks}
				},
				wait: 200 * time.Millisecond,
			}
			if test.noArbiter {
				sound.announcing, sound.health = nil, nil
			}

			err := sound.run(t.Context())
			if !errors.Is(err, test.want) {
				t.Errorf("run = %v, want %v", err, test.want)
			}

			if test.want == nil && (len(played) != 1 || played[0].Volume != test.level) {
				t.Errorf("played %+v, want one clip at %d", played, test.level)
			}
		})
	}
}
