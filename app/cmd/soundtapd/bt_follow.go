// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package main

import (
	"context"
	"log/slog"
	"sync/atomic"
	"time"

	"github.com/stein155/soundtap/app/internal/panel"
	"github.com/stein155/soundtap/app/internal/speakerstate"
	"github.com/stein155/soundtap/app/oled/screen"
)

// btRoutedMarker exists while bt.sh runs bluealsa-aplay, the writer that puts a phone's
// audio on the bus. bt.sh removes it once that writer has exited.
const btRoutedMarker = "/run/soundtap/bt-routed"

// btYieldMax bounds how long a source change waits for Bluetooth's writer to be gone.
const btYieldMax = 1500 * time.Millisecond

// btYieldPoll is how often yieldBluetooth looks at the routed marker.
const btYieldPoll = 20 * time.Millisecond

// yieldBluetooth stops Bluetooth's writer before another source takes the amp: the
// receivers' preempt for Bluetooth, run by the source switch after it published the new
// source. bluealsa-aplay otherwise went on writing the phone's audio into the bus until
// bt.sh's next pass, chopped in with the new source's (2026-12-01, a crackle on every switch
// from a phone to Spotify). It wakes bt.sh, which reads the selected source, and waits,
// bounded, until bt.sh has reaped the writer. The switch then waits for a quiet bus. With
// nothing routed it returns at once.
func yieldBluetooth(routed string, wake func(), maxWait time.Duration) {
	if !exists(routed) {
		return
	}

	wake()

	for end := time.Now().Add(maxWait); exists(routed) && time.Now().Before(end); {
		time.Sleep(btYieldPoll)
	}
}

// btIdleLink is how long a phone stays connected after Bluetooth was left, as in stock.
const btIdleLink = time.Minute

// followBluetooth follows the selection for the phone. bt.sh routes the phone to the amp
// while the selected source the switch publishes is Bluetooth. On leaving it the phone is
// told to pause, and the link is dropped after idle unless Bluetooth is selected again first.
func followBluetooth(
	ctx context.Context, speaker *speakerstate.Speaker,
	pause, disconnect func() error, idle time.Duration, log *slog.Logger,
) {
	selected := false

	var drop <-chan time.Time

	for {
		changed := speaker.Changed()

		now := speaker.StatusSnapshot().Source == sourceBluetooth
		if now != selected {
			if now {
				drop = nil
			} else {
				drop = pauseThenDrop(pause, idle, log)
			}

			selected = now
		}

		select {
		case <-ctx.Done():
			return
		case <-changed:
		case <-drop:
			drop = nil

			err := disconnect()
			if err != nil {
				log.Warn("drop idle phone", "err", err)
			}
		}
	}
}

// pauseThenDrop tells the phone to pause after Bluetooth was left and returns the timer
// for dropping its link.
func pauseThenDrop(pause func() error, idle time.Duration, log *slog.Logger) <-chan time.Time {
	go func() {
		err := pause()
		if err != nil {
			log.Warn("pause phone", "err", err)
		}
	}()

	return time.After(idle)
}

// btReconnect calls the paired phones. bt-ctl.sh does nothing if one is already connected
// and gives up after five bounded tries. The ST20 panel says it is reconnecting while
// this runs and, as stock, that it could not connect when no phone came.
func btReconnect(ctx context.Context, log *slog.Logger) {
	cctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()

	btReconnecting.Store(true)
	defer btReconnecting.Store(false)

	err := runBTCtlVerb(cctx, "reconnect")
	switch {
	case err == nil:
	case exitCode(err) == btNoPhoneCame:
		frontPanel.Show(panel.NoticeFor, func() *screen.Frame {
			return panel.SayScreen("Can't connect")
		})
	default:
		log.Warn("bluetooth reconnect failed", "comp", "bt-pair", "err", err)
	}
}

// btNoPhoneCame is bt-ctl.sh reconnect's exit when it called phones and none connected.
const btNoPhoneCame = 3

// btReconnecting is set while btReconnect calls the phones.
//
//nolint:gochecknoglobals // process-wide state: btReconnect sets it, the ST20 panel shows it
var btReconnecting atomic.Bool

// lostPhoneTries and lostPhoneGap bound the calls after a lost link: a phone that walks back
// in range within about two minutes is called back, as stock retries its paired list.
const (
	lostPhoneTries = 4
	lostPhoneGap   = 30 * time.Second
)

// recallingPhone keeps to one recall at a time.
//
//nolint:gochecknoglobals // process-wide state: every lost link's recall checks it
var recallingPhone atomic.Bool

// recallLostPhone calls the phones back after a link timed out while Bluetooth is still the
// source, a bounded number of times; bt-ctl.sh returns at once when a phone is back. One
// recall runs at a time.
func recallLostPhone(ctx context.Context, speaker *speakerstate.Speaker, log *slog.Logger) {
	if !recallingPhone.CompareAndSwap(false, true) {
		return
	}
	defer recallingPhone.Store(false)

	for range lostPhoneTries {
		if speaker.StatusSnapshot().Source != sourceBluetooth {
			return
		}

		btReconnect(ctx, log)

		select {
		case <-ctx.Done():
			return
		case <-time.After(lostPhoneGap):
		}
	}
}

// phoneLeftGrace is how long a phone that disconnected itself may take to come back before
// the speaker goes to standby: a phone that reconnects at once (switching its own audio
// route, a Bluetooth toggle flicked off and on) keeps the speaker on Bluetooth.
const phoneLeftGrace = 5 * time.Second

// phoneLeftEndsBluetooth decides, once the grace is over, whether the phone's disconnect
// ended Bluetooth: it is still the source (not another one the user picked meanwhile, and
// not a group this speaker follows, whose source is MULTIROOM), no phone is connected, and
// no firmware install or network card update runs.
func phoneLeftEndsBluetooth(source string, phoneConnected, updating bool) bool {
	return source == sourceBluetooth && !phoneConnected && !updating
}

// standbyWhenPhoneLeft is the hook for a phone that closed its link: when Bluetooth was the
// source then, and the grace ends with phoneLeftEndsBluetooth, the speaker goes to standby
// the way auto-off and the power key do. A link that timed out instead (out of range) keeps
// waiting for the phone (recallLostPhone).
func standbyWhenPhoneLeft(
	ctx context.Context, speaker *speakerstate.Speaker, connected, updating func() bool,
	grace time.Duration, log *slog.Logger,
) func() {
	return func() {
		if speaker.StatusSnapshot().Source != sourceBluetooth {
			return
		}

		select {
		case <-ctx.Done():
			return
		case <-time.After(grace):
		}

		if !phoneLeftEndsBluetooth(speaker.StatusSnapshot().Source, connected(), updating()) {
			return
		}

		log.Info("bluetooth: the phone disconnected, entering standby")

		err := speaker.EnterStandby(ctx)
		if err != nil {
			log.Warn("standby after the phone left", "err", err)
		}
	}
}
