// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"time"

	"github.com/stein155/soundtap/app/internal/bco"
	"github.com/stein155/soundtap/app/internal/counters"
	"github.com/stein155/soundtap/app/internal/oplock"
)

// bcoInstallDelay lets the boot settle before the BCO install step starts.
const bcoInstallDelay = 30 * time.Second

// bcoFlashLimit bounds one BCO flash attempt. Power cycle and loader menus, the TFTP upload
// (6 min), its confirmation, the XMODEM fallback and the new app's start fit in it. The boot
// confirmation waits for the attempt on the ST20, so this is part of its bound (ADR 0010).
const bcoFlashLimit = 15 * time.Minute

// bcoRebootWait bounds how long the reboot after a first install of our BCO app waits for the
// boot confirmation, so that a good slot is not charged a boot for it.
const bcoRebootWait = 2 * time.Minute

// bcoFlashTranscript is where a BCO flash writes its transcript: the LAN is down while it
// runs, so a failed flash is diagnosed afterwards, from this file.
const bcoFlashTranscript = "/run/soundtap/bco-flash.log"

// flashBCOImage writes image into the BCO on tty within bcoFlashLimit and returns the
// version the new app reports.
func flashBCOImage(ctx context.Context, tty string, image []byte) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, bcoFlashLimit)
	defer cancel()

	transcript, err := os.Create(bcoFlashTranscript)
	if err != nil {
		return "", fmt.Errorf("BCO flash transcript: %w", err)
	}
	defer transcript.Close()

	ver, err := bco.Flash(ctx, tty, image, transcript)
	if err != nil {
		counters.BCOFlashFailures.Add(1) // /api/health (ADR 0127)

		return ver, fmt.Errorf("BCO flash: %w", err)
	}

	return ver, nil
}

// wireBCOFlash installs Core's own BCO image on the ST20's front CPU on tty, once per image
// (recorded in marker, homeLayout's bcoImageMarker), and marks the gate once that step is
// over. onTrial says whether the running slot is on trial: one whose BCO app never brings
// up its link reboots towards the rollback (bcoTrialGuard).
func wireBCOFlash(
	ctx context.Context, tty, wifiConf, marker string, gate *bootGate, onTrial func() (bool, error),
	log *slog.Logger,
) {
	flashBCO := func(ctx context.Context, image []byte) (string, error) {
		return flashBCOImage(ctx, tty, image)
	}
	// The own app (ADR 0031) is the only BCO firmware that brings up soundtap_bco's link.
	ownBCOApp := func() bool {
		_, err := os.Stat("/sys/class/net/bcolink0")

		return err == nil
	}
	// The operations lock, not a one-time look at firmwareActive: a Core install or
	// reboot starting during a flash must be refused.
	var operation oplock.Lock

	lock := func() (func(), bool) {
		if !operation.TryLock() {
			return nil, false
		}

		return operation.Unlock, true
	}
	// A trial boot U-Boot counts has the trial guard for an image whose app does not come
	// up: it reboots towards the fallback, so writing the image again only wears the flash.
	guarded := func() bool {
		trial, err := onTrial()

		return err == nil && trial && speakerBootRecords().counted()
	}
	first, wasOwn := true, true
	attempt := func(ctx context.Context) (bool, error) {
		if first {
			first, wasOwn = false, ownBCOApp()
			if !wasOwn {
				// Bose's app is about to go, and the network it joined with it: the install
				// waits until the read gave an answer or ran out of tries (stockBCOImportLimit).
				adoptStockBCOWifi(ctx, wifiConf, func(ctx context.Context) (bco.StockProfile, error) {
					return bco.ReadStockProfile(ctx, tty)
				}, sleepCtx, log)
			}
		}

		return bco.AutoInstall(ctx, bcoImage, marker, ownBCOApp, flashBCO, guarded, os.Stderr)
	}
	// A trial boot whose BCO app never comes up rolls back (ADR 0010).
	goSafe("bcoTrialGuard", func() {
		guard := bcoTrialGuard{
			onTrial: onTrial, ownApp: ownBCOApp, lock: lock, wait: sleepCtx, reboot: rebootSystemContext,
			boot: speakerBootRecords(), log: log,
		}
		guard.run(ctx)
	})
	// Core's own BCO image (ADR 0031); let the boot settle first.
	goSafe("bcoInstall", func() {
		if !sleepCtx(ctx, bcoInstallDelay) {
			return
		}

		// Before the notice on the panel and the read of Bose's Wi-Fi network: nothing is
		// announced or read for an install that does not happen.
		if !bcoInstallCanKeepItsMarker(persistentStorageMark, log) {
			gate.bcoDone()

			return
		}

		defer bcoUpdateNotice(!ownBCOApp())()

		flashed := keepBCOInstalled(ctx, lock, attempt, ownBCOApp, guarded, sleepCtx, log)

		gate.bcoDone()
		// This boot found stock's BCO, so init.d/soundtap set up stock's static eth0 and no
		// Wi-Fi. The own app has no use for that: wlan0 stays down and the speaker stays
		// offline until something restarts it. Only a new boot takes the own app's network
		// path.
		if flashed && !wasOwn {
			rebootAfterBCOInstall(ctx, gate, log)
		}
	})
}

// persistentStorageMark is the file init leaves when /mnt/nv is the flash, not the tmpfs that
// stands in for one it could not mount (init/storage.sh).
const persistentStorageMark = "/run/soundtap/persistent-storage"

// bcoInstallCanKeepItsMarker says whether the BCO install step runs: only where its marker
// outlives the boot, a file at persistent. Without one the BCO is left as it is: every boot
// would take the image for a new one and write it again, with the LAN gone for the minutes
// that takes, and a BCO that still runs Bose's app would lose the network it gives this
// speaker, with nowhere to keep another. A BCO that runs no app at all then stays without
// one, as it cannot be told from Bose's here.
func bcoInstallCanKeepItsMarker(persistent string, log *slog.Logger) bool {
	if exists(persistent) {
		return true
	}

	log.Info("BCO image install", "skipped", "no persistent storage to record the image in")

	return false
}

// rebootAfterBCOInstall reboots into the own BCO app's network path. The boot is confirmed
// first where it can be, or the reboot would count against a slot that just proved itself.
func rebootAfterBCOInstall(ctx context.Context, gate *bootGate, log *slog.Logger) {
	if !gate.awaitAttempt(ctx, bcoRebootWait) {
		log.Warn("rebooting after the BCO install before the boot was confirmed")
	}

	log.Info("BCO now runs the own app, rebooting to start its network")

	// The reboot goes ahead even when shutdown cancelled ctx meanwhile.
	err := rebootSystemContext(context.WithoutCancel(ctx))
	if err != nil {
		log.Error("reboot after BCO install", "err", err)
	}
}

// keepBCOInstalled runs attempt (bco.AutoInstall) until it needs no retry: once when the
// BCO runs our app, and again after bco.RetryDelay for as long as it runs none, since then
// the speaker has no network to protect and gets none without it. Each attempt holds the
// operations lock, so a Core install or reboot meanwhile is refused; between
// attempts they can run. A busy lock is waited out the same way, or, with our app on the
// BCO, left for the next boot. An image that was written but whose app did not come up
// (bco.ErrAppNotUp) is not retried while guarded: the trial guard decides about the slot.
// flashed says whether a new image went in.
func keepBCOInstalled(
	ctx context.Context,
	lock func() (unlock func(), ok bool),
	attempt func(context.Context) (bool, error),
	ownApp func() bool,
	guarded func() bool,
	wait func(context.Context, time.Duration) bool,
	log *slog.Logger,
) bool {
	for retry := 1; ; retry++ {
		if unlock, ok := lock(); ok {
			flashed, err := attempt(ctx)

			unlock()

			if err != nil {
				log.Warn("BCO image install", "err", err)
			}

			if !retryBCOInstall(err, ownApp, guarded, log) {
				return flashed
			}
		} else {
			log.Info("BCO image install", "skipped", "another firmware operation is running")

			if ownApp() {
				return false
			}
		}

		delay := bco.RetryDelay(retry)
		log.Warn("BCO runs no own app; installing its image again later", "in", delay)

		if !wait(ctx, delay) {
			return false
		}
	}
}

// retryBCOInstall says whether keepBCOInstalled tries again after err (bco.RetryInstall),
// except for an image written whose app did not come up while guarded: the trial guard
// decides about that slot, and writing the image again only wears the BCO flash.
func retryBCOInstall(err error, ownApp, guarded func() bool, log *slog.Logger) bool {
	if !bco.RetryInstall(err, ownApp) {
		return false
	}

	if errors.Is(err, bco.ErrAppNotUp) && guarded() {
		log.Warn("BCO image written but its app did not come up; leaving it to the trial guard")

		return false
	}

	return true
}
