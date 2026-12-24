// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/stein155/soundtap/app/internal/atomicjson"
	"github.com/stein155/soundtap/app/internal/web"
	"github.com/stein155/soundtap/app/internal/web/firmware"
)

// How long a trial boot waits for its owner (ADR 0144), counted from power-on so that a
// restarted soundtapd does not start over: ownerTrialLimit for an answer, and
// ownerTrialOffline for a first network address, without which nobody can answer.
const (
	ownerTrialLimit   = 24 * time.Hour
	ownerTrialOffline = time.Hour
)

const (
	// ownerTrialPoll is how often the trial looks at the network and its limits.
	ownerTrialPoll = 10 * time.Second
	// ownerTrialRetry is the wait before going back by itself is tried again, after a failure
	// or while another firmware operation holds the lock.
	ownerTrialRetry = time.Minute
	// ownerTrialTries bounds the reads of the environment at start, and the writes to it when
	// the speaker goes back by itself: a lasting failure must not wear the NAND.
	ownerTrialTries = 3
	// ownerApprovalWait is how long an approval waits for the confirmation it allows, so that
	// a failure is told to whoever approved. It ends before the web UI gives up.
	ownerApprovalWait = 5 * time.Second
)

// trialApprovedName is the owner's approval in soundtapd's home. It is about this speaker: no
// settings backup carries it, and a factory reset and a return to Bose leave it.
const trialApprovedName = "trial-approved"

// trialAddressPath says that this boot had a network address, for a restarted soundtapd.
const trialAddressPath = "/run/soundtap/trial-address"

// trialFileMode is the mode of both files: soundtapd alone reads them.
const trialFileMode = 0o600

// ownerTrialState is where the owner's trial of this boot stands.
type ownerTrialState int

const (
	ownerTrialUnread   ownerTrialState = iota // the environment has not been read yet
	ownerTrialNone                            // not on trial, or approved before this boot
	ownerTrialWaiting                         // waits for the owner
	ownerTrialApproved                        // approved in this boot
	ownerTrialLeaving                         // the restart into the other slot is on its way
)

// ownerTrialDeps is what the trial reads and acts through.
type ownerTrialDeps struct {
	// approval and address are trialApprovedName and trialAddressPath.
	approval, address string
	// onTrial reports whether the running slot is on trial (flash.OnTrial).
	onTrial func() (bool, error)
	// goBack counts the trial out and restarts; failed runs when the restart did not work.
	goBack func(failed func()) error
	// confirmed reports whether this boot is confirmed, attempted when confirmBoot is over.
	confirmed func() bool
	attempted <-chan struct{}
	// online reports whether the speaker has a network address now.
	online func() bool
	// uptime is the time since power-on.
	uptime func() time.Duration
	// boot says whether U-Boot counts this boot, and takes a note that survives the restart.
	boot bootRecords
	// poll, retry and approvalWait are ownerTrialPoll, ownerTrialRetry and ownerApprovalWait;
	// tests shorten them.
	poll, retry, approvalWait time.Duration
	log                       *slog.Logger
}

// ownerTrial keeps a boot of a model nobody has tested on trial until its owner says that
// sound and network work, and otherwise goes back to the slot that booted before (ADR 0144).
// nil on every other model, which confirms a boot by itself (confirmBoot).
type ownerTrial struct {
	ownerTrialDeps

	// sound plays the test sound; nil until the audio side is up.
	sound func(context.Context) error
	// settled is closed once the boot may confirm: approved, or not on trial.
	settled chan struct{}

	mu       sync.Mutex
	state    ownerTrialState
	wasThere bool // this boot had a network address
}

func newOwnerTrial(deps *ownerTrialDeps) *ownerTrial {
	return &ownerTrial{
		ownerTrialDeps: *deps, sound: nil, settled: make(chan struct{}),
		mu: sync.Mutex{}, state: ownerTrialUnread, wasThere: exists(deps.address),
	}
}

// startOwnerTrial starts the trial on a flashed speaker of an untested model, makes gate wait
// for it and hands it to the web server. It returns nil, and changes nothing, on every other
// model; a preview model has no trial.
func startOwnerTrial(
	ctx context.Context, webSrv *web.Server, gate *bootGate, home string, log *slog.Logger,
) *ownerTrial {
	if !onFirmware() || !board.Untested || board.Preview {
		return nil
	}

	started := time.Now()
	trial := newOwnerTrial(&ownerTrialDeps{
		approval: filepath.Join(home, trialApprovedName), address: trialAddressPath,
		onTrial: webSrv.RunningOnTrial, goBack: webSrv.GoBack,
		confirmed: webSrv.BootConfirmed, attempted: gate.attempted,
		online: func() bool { return hasLANAddress(interfaceIPs()) },
		uptime: func() time.Duration { return uptimeSince(started) },
		boot:   speakerBootRecords(),
		poll:   ownerTrialPoll, retry: ownerTrialRetry, approvalWait: ownerApprovalWait,
		log: log.With("comp", "trial"),
	})
	gate.owner = trial.settled

	webSrv.AttachTrial(trial)
	goSafe("ownerTrial", func() { trial.run(ctx) })

	return trial
}

// State implements web.OwnerTrial.
func (t *ownerTrial) State() (bool, time.Duration) {
	t.mu.Lock()
	defer t.mu.Unlock()

	if t.state != ownerTrialWaiting {
		return false, 0
	}

	left, _ := t.left()

	return true, max(left, 0)
}

// Approve implements web.OwnerTrial. The approval is on NAND before the boot may confirm; a
// confirmation that fails after it is tried again as on every model, and at the next start.
func (t *ownerTrial) Approve(ctx context.Context) error {
	err := t.keepApproval()
	if err != nil {
		return err
	}

	t.log.Info("the owner approved SoundTap on this speaker")

	timer := time.NewTimer(t.approvalWait)
	defer timer.Stop()

	select {
	case <-t.attempted:
		if !t.confirmed() {
			return web.ErrApprovedUnconfirmed
		}
	case <-timer.C: // within the first minute, or a check is not met yet: confirmBoot goes on
	case <-ctx.Done():
	}

	return nil
}

// writeTrialApproval keeps the approval at path; that the file is there is what counts.
func writeTrialApproval(path string) error {
	err := atomicjson.WriteFile(path, []byte("approved\n"), trialFileMode)
	if err != nil {
		return fmt.Errorf("keep the approval: %w", err)
	}

	return nil
}

// CanGoBack implements web.OwnerTrial.
func (t *ownerTrial) CanGoBack() error {
	t.mu.Lock()
	defer t.mu.Unlock()

	switch {
	case t.state != ownerTrialWaiting:
		return web.ErrNoTrial
	case !t.boot.counted():
		return web.ErrNoWayBack
	}

	return nil
}

// GoBack implements web.OwnerTrial.
func (t *ownerTrial) GoBack() error { return t.leave("the owner asked for it") }

// Sound implements web.OwnerTrial.
func (t *ownerTrial) Sound(ctx context.Context) error {
	if active, _ := t.State(); !active {
		return web.ErrNoTrial
	}

	if t.sound == nil {
		return web.ErrTrialSilent
	}

	return t.sound(ctx)
}

// keepApproval stores the approval and lets the boot confirm.
func (t *ownerTrial) keepApproval() error {
	t.mu.Lock()
	defer t.mu.Unlock()

	if t.state != ownerTrialWaiting {
		return web.ErrNoTrial
	}

	err := writeTrialApproval(t.approval)
	if err != nil {
		return err
	}

	t.state = ownerTrialApproved
	close(t.settled)

	return nil
}

// playWith sets the test sound once the audio side is up, before the API serves; a nil trial
// has none.
func (t *ownerTrial) playWith(sound func(context.Context) error) {
	if t != nil {
		t.sound = sound
	}
}

// leave goes back to the slot that booted before. Nothing else answers the trial from here
// on, unless the way back fails: then it waits for its owner again.
func (t *ownerTrial) leave(why string) error {
	err := t.CanGoBack()
	if err != nil {
		return err
	}

	if !t.move(ownerTrialWaiting, ownerTrialLeaving) {
		return web.ErrNoTrial
	}

	t.log.Warn("going back to the software this speaker had before", "why", why)

	err = t.goBack(func() { t.move(ownerTrialLeaving, ownerTrialWaiting) })
	if err != nil {
		t.move(ownerTrialLeaving, ownerTrialWaiting)

		return err
	}

	t.boot.note("SoundTap's trial ends: " + why + "; restarting into the other slot")

	return nil
}

// move changes the state from one to the next, and says whether it was from.
func (t *ownerTrial) move(from, next ownerTrialState) bool {
	t.mu.Lock()
	defer t.mu.Unlock()

	if t.state != from {
		return false
	}

	t.state = next

	return true
}

// run reads whether this boot is on trial and, while it waits for its owner, goes back once a
// limit is over.
func (t *ownerTrial) run(ctx context.Context) {
	if !t.begin(ctx) {
		return
	}

	t.log.Warn("SoundTap is on trial on this untested model: it waits for its owner to say that sound and network work",
		"goes back after", ownerTrialLimit, "without a network address after", ownerTrialOffline)

	for failures := 0; failures < ownerTrialTries; {
		wait := t.poll

		if why := t.overdue(); why != "" {
			wait = t.retry

			err := t.leave(why)

			switch {
			case errors.Is(err, web.ErrNoWayBack):
				t.log.Error("not going back: a restart would lead to this same start", "err", err)

				return
			case errors.Is(err, firmware.ErrInstallBusy), errors.Is(err, web.ErrNoTrial):
				// An install or a BCO flash runs to its end first, or the owner just answered.
			case err != nil:
				failures++

				t.log.Error("could not go back", "err", err, "try", failures)
			default:
				failures++ // still here after the wait: the restart did not work
			}
		}

		select {
		case <-ctx.Done():
			return
		case <-t.settled:
			return
		case <-time.After(wait):
		}
	}

	t.log.Error("not going back by itself any more in this boot", "tries", ownerTrialTries)
}

// begin finds out whether this boot waits for its owner. A read of the environment that keeps
// failing is no trial: U-Boot cannot read it either, and the confirmation repairs it.
func (t *ownerTrial) begin(ctx context.Context) bool {
	trial := false

	for try := 1; !exists(t.approval); try++ {
		var err error

		trial, err = t.onTrial()
		if err == nil {
			break
		}

		t.log.Warn("could not tell whether this boot is on trial", "err", err, "try", try)

		if try == ownerTrialTries {
			break
		}

		if !sleepCtx(ctx, t.poll) {
			return false
		}
	}

	if trial {
		return t.move(ownerTrialUnread, ownerTrialWaiting)
	}

	t.move(ownerTrialUnread, ownerTrialNone)
	close(t.settled)

	return false
}

// overdue says why the speaker has to go back now, "" while it may wait.
func (t *ownerTrial) overdue() string {
	t.mu.Lock()
	defer t.mu.Unlock()

	if t.state != ownerTrialWaiting {
		return ""
	}

	left, why := t.left()
	if left > 0 {
		return ""
	}

	return why
}

// left is how long the trial still waits, and why it ends then. t.mu is held.
func (t *ownerTrial) left() (time.Duration, string) {
	if !t.wasThere && t.online() {
		t.wasThere = true

		err := os.WriteFile(t.address, nil, trialFileMode)
		if err != nil {
			t.log.Warn("a restarted soundtapd will not know that this boot had a network address", "err", err)
		}
	}

	if !t.wasThere {
		return ownerTrialOffline - t.uptime(), "no network address in " + ownerTrialOffline.String()
	}

	return ownerTrialLimit - t.uptime(), "no answer in " + ownerTrialLimit.String()
}

// hasLANAddress reports whether the station or the wired interface is up with an address
// others can reach. On the ST20's board both are on the BCO link. lanIPv4 says why no other
// interface counts, the setup network's among them; IPv6 alone is enough here (ADR 0134).
func hasLANAddress(ifaces []ifaceIPs) bool {
	const live = net.FlagUp | net.FlagRunning

	for _, iface := range ifaces {
		if (iface.name != stationIface && iface.name != wiredIface) || iface.flags&live != live {
			continue
		}

		for _, ip := range iface.ips {
			if ip.IsGlobalUnicast() { // neither loopback nor link-local
				return true
			}
		}
	}

	return false
}

// uptimeSince is the time since power-on, or since started where the kernel does not say.
func uptimeSince(started time.Time) time.Duration {
	raw, err := os.ReadFile("/proc/uptime")
	if err != nil {
		return time.Since(started)
	}

	first, _, _ := strings.Cut(string(raw), " ")

	secs, err := strconv.ParseFloat(first, 64)
	if err != nil {
		return time.Since(started)
	}

	return time.Duration(secs * float64(time.Second))
}
