// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/stein155/soundtap/app/internal/counters"
)

// bootConfirmAfter is how long a boot has to stay up before it can count as good.
const bootConfirmAfter = time.Minute

// bootConfirmPoll is how often a boot that is not good yet is looked at again.
const bootConfirmPoll = 10 * time.Second

// bootConfirmTries is how often the confirmation, which writes the U-Boot environment, is
// tried: a passing failure (the flash busy, an environment write that did not read back)
// must not leave a good boot unconfirmed for its whole uptime, and a lasting one must not
// write NAND without end.
const bootConfirmTries = 3

// bootConfirmBackoff is the wait before the second try; it doubles before each next one.
const bootConfirmBackoff = 10 * time.Second

// bootProbeTimeout bounds one look at the API's answer.
const bootProbeTimeout = 5 * time.Second

// errBootProbeStatus is an API that answered, but not with 200 OK.
var errBootProbeStatus = errors.New("the API did not answer OK")

// bootCheck is one thing a boot must show before it is confirmed. It returns "" when the
// boot shows it, or what it still waits for. None of them is the network: a speaker on a
// broken LAN, or without a router at all, still confirms a good image (ADR 0010).
type bootCheck func(ctx context.Context) string

// bootGate carries what the boot confirmation waits for besides the API, and tells the
// rest of soundtapd when it has made its attempt.
type bootGate struct {
	// bco is closed once this boot's BCO install step is over (wireBCOFlash): the OS's
	// image installed, not needed, or given up on while our own app still runs. nil on
	// every model but the ST20.
	bco     chan struct{}
	bcoOnce sync.Once
	// owner is closed once the owner of an untested model approved SoundTap, or this boot is
	// not on trial there (ownerTrial, ADR 0144); nil on every other model.
	owner <-chan struct{}
	// attempted is closed once confirmBoot has confirmed the boot or given up its tries.
	attempted     chan struct{}
	attemptedOnce sync.Once
	// netDir is where the kernel lists network devices; a test points it elsewhere.
	netDir string
	// after, poll and backoff are bootConfirmAfter, bootConfirmPoll and bootConfirmBackoff;
	// tests shorten them.
	after, poll, backoff time.Duration
}

func newBootGate() *bootGate {
	return &bootGate{
		attempted: make(chan struct{}),
		netDir:    netSysDir,
		after:     bootConfirmAfter,
		poll:      bootConfirmPoll,
		backoff:   bootConfirmBackoff,
	}
}

// waitForBCO makes the confirmation wait for the BCO install step and its link (the ST20).
func (g *bootGate) waitForBCO() { g.bco = make(chan struct{}) }

// bcoDone marks this boot's BCO install step as over.
func (g *bootGate) bcoDone() {
	if g.bco != nil {
		g.bcoOnce.Do(func() { close(g.bco) })
	}
}

// awaitAttempt waits up to d for confirmBoot's outcome, and says whether it came.
func (g *bootGate) awaitAttempt(ctx context.Context, d time.Duration) bool {
	timer := time.NewTimer(d)
	defer timer.Stop()

	select {
	case <-g.attempted:
		return true
	case <-ctx.Done():
	case <-timer.C:
	}

	return false
}

// awaitStart waits until the boot has been up for after and, on an untested model, until its
// owner lets it confirm; false when ctx ended first.
func (g *bootGate) awaitStart(ctx context.Context) bool {
	if !sleepCtx(ctx, g.after) {
		return false
	}

	if g.owner == nil {
		return true
	}

	select {
	case <-g.owner:
		return true
	case <-ctx.Done():
		return false
	}
}

// checks are the conditions confirmBoot waits for, the API's answer on probe first.
func (g *bootGate) checks(probe string) []bootCheck {
	const st20Checks = 3 // the API, the BCO install and its link

	checks := make([]bootCheck, 0, st20Checks)

	checks = append(checks, func(ctx context.Context) string {
		err := answers(ctx, probe)
		if err != nil {
			return "the API to answer on loopback: " + err.Error()
		}

		return ""
	})
	if g.bco == nil {
		return checks
	}
	// The ST20 has no network but through the BCO, and only our own BCO app gives it one
	// (ADR 0031). A slot whose BCO image does not come up has to roll back, so that the
	// other slot puts its own image back; the link is bcolink0, which exists without any
	// network behind it.
	return append(checks,
		func(context.Context) string {
			select {
			case <-g.bco:
				return ""
			default:
				return "the BCO image install"
			}
		},
		func(context.Context) string {
			_, err := os.Stat(filepath.Join(g.netDir, "bcolink0"))
			if err != nil {
				return "the BCO link (bcolink0)"
			}

			return ""
		})
}

// confirmBoot tells the bootloader this boot worked (ADR 0010): bootConfirmAfter up, on an
// untested model the owner's approval, and every check met. Until then the boot stays
// unconfirmed, and U-Boot counts it towards a rollback to the other slot. A boot that does not
// show it yet is looked at again every bootConfirmPoll for as long as soundtapd runs, so a slow
// start, a busy moment or a BCO flash only delays the confirmation. The confirmation itself,
// which writes the environment, is tried up to bootConfirmTries times, bootConfirmBackoff apart
// and doubling.
func confirmBoot(
	ctx context.Context, srv interface{ ConfirmBoot() error }, gate *bootGate, checks []bootCheck, log *slog.Logger,
) {
	if !gate.awaitStart(ctx) {
		return
	}

	waiting := ""

	for {
		why := pendingCheck(ctx, checks)
		if why == "" {
			break
		}

		counters.BootConfirmRetries.Add(1) // /api/health (ADR 0127)

		if why != waiting {
			// Once per change, not every poll: a speaker whose BCO never comes up would
			// otherwise fill the log for its whole uptime.
			log.Warn("boot not confirmed yet", "waiting for", why)
			waiting = why
		}

		select {
		case <-ctx.Done():
			return
		case <-time.After(gate.poll):
		}
	}

	defer gate.attemptedOnce.Do(func() { close(gate.attempted) })

	backoff := gate.backoff

	for try := 1; ; try++ {
		err := srv.ConfirmBoot()
		if err == nil {
			log.Info("boot confirmed")

			return
		}

		if try >= bootConfirmTries {
			log.Error("boot not confirmed: giving up for this boot", "err", err, "tries", try)

			return
		}

		log.Warn("boot confirm failed, trying again", "err", err, "try", try, "in", backoff)

		select {
		case <-ctx.Done():
			return
		case <-time.After(backoff):
		}

		backoff *= 2
	}
}

// pendingCheck returns what the first unmet check waits for, or "" when all are met.
func pendingCheck(ctx context.Context, checks []bootCheck) string {
	for _, check := range checks {
		if why := check(ctx); why != "" {
			return why
		}
	}

	return ""
}

func answers(ctx context.Context, url string) error {
	ctx, cancel := context.WithTimeout(ctx, bootProbeTimeout)
	defer cancel()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, http.NoBody)
	if err != nil {
		return fmt.Errorf("probe %s: %w", url, err)
	}
	// Probes our own loopback listener, which SafeTransport refuses.
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return fmt.Errorf("probe %s: %w", url, err)
	}

	_ = resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("%w: %s answered %s", errBootProbeStatus, url, resp.Status)
	}

	return nil
}
