// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package main

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"time"
)

// bcoTrialLimit is how long a trial boot of the ST20 waits for its own BCO app before it
// reboots, so that U-Boot counts the boot and, once the trial boots run out, falls back to
// the slot that booted before (ADR 0010). Two flash attempts' bound: the first attempt,
// after the settle delay (bcoInstallDelay) and on a first install the read of stock's
// Wi-Fi (stockBCOImportLimit), is over within about 21 minutes, and its first retry,
// 5 minutes after a failure (bco.RetryDelay), starts before the limit. The guard never cuts
// an attempt short: it takes the operations lock, which each attempt holds, so a retry
// that started before the limit runs to its own end (bcoFlashLimit) first. Only a flash
// that failed is retried: an image written whose app did not come up is left to the guard
// (bco.ErrAppNotUp).
const bcoTrialLimit = 2 * bcoFlashLimit

// bootTraceMode is the boot trace's mode when soundtapd creates it.
const bootTraceMode = 0o600

// bcoTrialRetry is how often the guard asks for the operations lock again while a BCO
// attempt, or another firmware operation, holds it.
const bcoTrialRetry = time.Minute

// bootRecords are the files that tell about this boot across a reboot.
type bootRecords struct {
	// count is where init keeps the boot count U-Boot started this boot with, written only
	// when SCRATCH2 held our U-Boot's count magic: then this bootloader counts boots
	// (init.d/soundtap's unconfirmed_boot_guard).
	count string
	// trace is the boot trace on /mnt/nv that init and the Wi-Fi manager append to; it
	// survives the reboot and goes into the support bundle.
	trace string
}

// speakerBootRecords are the speaker's own boot records.
func speakerBootRecords() bootRecords {
	return bootRecords{count: "/run/soundtap/uboot-boot-count", trace: "/mnt/nv/soundtap-boot.log"}
}

// bcoTrialGuard reboots an ST20 trial boot whose BCO app never brought up bcolink0, the
// link without which its boot confirmation never comes (bootGate.checks). Without it such
// a slot stayed up unconfirmed and unreachable for good: init's boot watchdog is disarmed
// once soundtapd binds its listener, and keepBCOInstalled retries a failed flash for as
// long as soundtapd runs. The reboot is the one soundtapd's crash loop gets from init: on
// an unconfirmed boot only, so that U-Boot counts it.
//
// Never on a confirmed slot. There a reboot leads back into the same slot, and rebooting
// it for the network would be the network watchdog ADR 0031 forbids: on a confirmed boot
// the BCO's only recovery is its power cycle, on evidence that the radio is dead. Nor
// because of the network: bcolink0 is the link to the BCO app itself, there with or
// without a router behind it.
type bcoTrialGuard struct {
	// onTrial reports whether the running slot is on trial (firmware's RunningOnTrial).
	onTrial func() (bool, error)
	// ownApp reports whether bcolink0 exists.
	ownApp func() bool
	// lock takes the operations lock the BCO attempts hold.
	lock func() (unlock func(), ok bool)
	wait func(context.Context, time.Duration) bool
	// reboot restarts the speaker, with the operations lock held.
	reboot func(context.Context) error
	boot   bootRecords
	log    *slog.Logger
}

// run waits bcoTrialLimit, then for the operations lock, and reboots when this boot is a
// trial U-Boot counts and bcolink0 is still missing. It looks once: a boot that has its
// link by then confirms within bootConfirmPoll, and one that is not on trial never will be.
// It reports whether it rebooted.
func (g *bcoTrialGuard) run(ctx context.Context) bool {
	if !g.wait(ctx, bcoTrialLimit) {
		return false
	}

	unlock, locked := g.lock()
	for !locked {
		if !g.wait(ctx, bcoTrialRetry) {
			return false
		}

		unlock, locked = g.lock()
	}

	if g.ownApp() {
		unlock()

		return false
	}

	trial, err := g.onTrial()
	if err != nil {
		// Not knowing is no trial: U-Boot cannot read that environment either.
		g.log.Warn("BCO link missing; could not tell whether this boot is on trial, not rebooting", "err", err)

		trial = false
	}

	if !trial || !g.boot.counted() {
		unlock()

		return false
	}

	g.log.Error("trial boot: the BCO app never brought up bcolink0; rebooting so U-Boot counts this boot "+
		"towards the fallback to the other slot (ADR 0010)", "after", bcoTrialLimit)
	g.boot.note(fmt.Sprintf("BCO link missing %s into a trial boot: rebooting towards rollback", bcoTrialLimit))

	// The reboot goes ahead even when shutdown cancelled ctx meanwhile; the lock stays
	// held, so no install or BCO attempt starts before it.
	err = g.reboot(context.WithoutCancel(ctx))
	if err != nil {
		g.log.Error("reboot of the trial boot without its BCO link", "err", err)
		unlock()

		return false
	}

	return true
}

// counted reports whether U-Boot counted this boot: init kept the count it found in
// SCRATCH2. Without it a reboot would not be counted, and could only loop.
func (b bootRecords) counted() bool {
	_, err := os.Stat(b.count)

	return err == nil
}

// note appends line to the boot trace; a trace that cannot be written is no reason to stop.
func (b bootRecords) note(line string) {
	trace, err := os.OpenFile(b.trace, os.O_APPEND|os.O_WRONLY|os.O_CREATE, bootTraceMode)
	if err != nil {
		return
	}

	_, _ = fmt.Fprintf(trace, "%s %s\n", time.Now().Format(time.UnixDate), line)
	_ = trace.Close()
}
