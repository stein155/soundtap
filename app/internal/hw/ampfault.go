// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package hw

import (
	"cmp"
	"context"
	"log/slog"
	"os"
	"path/filepath"
	"strconv"
	"sync/atomic"
	"time"
)

// AmpFault watches the amplifier's fault input and latches a fault.
type AmpFault struct {
	gpio   int           // sysfs number of the fault input; 0 disables the monitor
	every  time.Duration // poll interval; tests reduce it
	active atomic.Bool
	parked atomic.Bool
	// healthy and retries belong to Run's goroutine: healthy reads in a row toward a
	// release, and faulted reads since the latch was set.
	healthy, retries int
	// gpioRoot is the sysfs GPIO tree: "" on the speaker (the package's gpioRoot), a fake
	// one in a test.
	gpioRoot string
}

// NewAmpFault watches fault input gpio (model.Model.AmpFaultGPIO), or the line the init
// script resolved into AMP_FAULT_GPIO. A model without a fault line (0) stays off even when
// AMP_FAULT_GPIO is set: the init script sets it per board, not per variant, and the
// SoundTouch adapter shares the ST20's board without stock ever watching that line.
func NewAmpFault(gpio int) *AmpFault {
	resolved, err := strconv.Atoi(os.Getenv("AMP_FAULT_GPIO"))
	if err == nil && gpio > 0 {
		gpio = resolved
	}

	return &AmpFault{
		gpio: gpio, every: ampFaultPoll, active: atomic.Bool{}, parked: atomic.Bool{}, healthy: 0, retries: 0,
		gpioRoot: "",
	}
}

// ampFaultPoll is how often the fault input is read.
const ampFaultPoll = 500 * time.Millisecond

// ampFaultSettle is how long a line exported just now is given to grow its attributes.
const ampFaultSettle = 50 * time.Millisecond

// ampFaultReadFailLimit is how many consecutive read failures are tolerated before
// the monitor gives up. Without a limit, a model that does not wire this GPIO logs a
// warning on every tick forever into a RAM-backed log — the same failure mode
// Amp's mute cache exists to prevent on the mute GPIO.
const ampFaultReadFailLimit = 5

// ampFaultClearReads is how many healthy reads in a row it takes to release the latch:
// 2 s at the production poll. A fault line that flickers would otherwise mute and unmute
// the amp every poll, and each release is a pop.
const ampFaultClearReads = 4

// ampFaultGiveUp is how many faulted reads after the first, while latched, it takes to
// give up on the amplifier and park it in standby until reboot. Stock scmmond gives up
// after 40 tries ("AMPFAULT won't clear, going to ship mode"); its try is an unmute, 30 ms
// and a re-read, which here would be a pop each time, so a try is one poll: 20 s.
const ampFaultGiveUp = 40

// ampFaultLatch asserts on the first faulted read and releases only after
// ampFaultClearReads healthy reads in a row. healthy is the running healthy count.
//
//nolint:revive // flag-parameter: fault is the line's reading, the data the latch folds in
func ampFaultLatch(was, fault bool, healthy int) (bool, int) {
	if fault {
		return true, 0
	}

	if !was {
		return false, 0
	}

	healthy++
	if healthy >= ampFaultClearReads {
		return false, 0
	}

	return true, healthy
}

// Active reports whether the amp fault GPIO is currently asserted. Read by
// trackOwnership on every mute decision and surfaced in the web health status.
func (f *AmpFault) Active() bool { return f.active.Load() }

// Parked reports whether the monitor gave up on a fault that would not clear and parked
// the amplifier; the fault then stays latched until reboot.
func (f *AmpFault) Parked() bool { return f.parked.Load() }

// Run polls the amp fault GPIO (active low = fault) until ctx ends. On a rising edge it
// calls mute immediately rather than waiting for trackOwnership's next tick, and after
// ampFaultClearReads healthy reads it clears the latch so trackOwnership can restore the
// normal source state. A fault still there after ampFaultGiveUp more reads calls park,
// leaves the latch set and stops polling: only a reboot retries. modelName is for the log.
// Call in a goroutine.
func (f *AmpFault) Run(ctx context.Context, modelName string, mute, park func(), log *slog.Logger) {
	if f.gpio <= 0 {
		log.Info("ampfault: no fault GPIO for this model; monitor disabled", "model", modelName)

		return
	}

	gpioDir, err := exportGPIO(cmp.Or(f.gpioRoot, gpioRoot), f.gpio)
	if err != nil {
		log.Warn("ampfault: export gpio", "gpio", f.gpio, "err", err)

		return
	}
	// Allow udev a moment to create the attributes of a line exported just now.
	select {
	case <-ctx.Done():
		return
	case <-time.After(ampFaultSettle):
	}

	valuePath := filepath.Join(gpioDir, "value")

	err = pollEvery(ctx, f.every, ampFaultReadFailLimit, func() (bool, error) {
		raw, readErr := os.ReadFile(valuePath)
		if readErr != nil {
			return false, readErr //nolint:wrapcheck // the log lines name the read and its path
		}

		if !f.fold(raw, mute, log) {
			return false, nil
		}

		f.parked.Store(true)
		log.Error("amp fault won't clear: parking the amplifier until reboot", "retries", f.retries)
		park()

		return true, nil
	}, func(err error) { log.Warn("ampfault: read gpio", "path", valuePath, "err", err) })
	if err != nil {
		log.Warn("ampfault: giving up after repeated read failures",
			"path", valuePath, "attempts", ampFaultReadFailLimit, "err", err)
	}
}

// fold folds one reading of the fault line into the latch and acts on its edges. It
// reports whether the fault has outlasted ampFaultGiveUp retries.
func (f *AmpFault) fold(raw []byte, mute func(), log *slog.Logger) bool {
	// Active low: a healthy amplifier holds the line high, as stock's idle ST20 shows.
	was := f.active.Load()
	fault := len(raw) > 0 && raw[0] == '0'

	var latched bool

	latched, f.healthy = ampFaultLatch(was, fault, f.healthy)
	f.active.Store(latched)

	switch {
	case latched && !was:
		// Mute now for latency; trackOwnership keeps it muted while the latch is set.
		log.Error("amp fault asserted: muting output")

		f.retries = 0

		mute()
	case !latched && was:
		// Leave the unmute to trackOwnership, which knows whether a source is
		// playing and whether PCM is actually flowing.
		log.Warn("amp fault cleared")
	case latched && fault:
		// Still faulted while latched: one more failed try. A flickering line keeps
		// counting, as its healthy reads never add up to a release.
		f.retries++
	default:
		// No edge: the latch holds its state.
	}

	return f.retries >= ampFaultGiveUp
}
