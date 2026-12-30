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

// btPhone is what followBluetooth asks of the phone: AVRCP pause and play, dropping its link,
// and how many times a phone was started (btPhoneStarts).
type btPhone struct {
	pause, play, disconnect func() error
	starts                  func() uint64
}

// btPhoneStarts counts the phones' AVRCP starts: a status that turned to playing.
//
//nolint:gochecknoglobals // process-wide state: the bluez agent counts, followBluetooth reads
var btPhoneStarts atomic.Uint64

// followBluetooth follows the selection for the phone. bt.sh routes the phone to the amp
// while the selected source the switch publishes is Bluetooth. On leaving it the phone is
// told to pause, and the link is dropped after idle unless Bluetooth is selected again first.
//
// The pause cannot be called back: soundtap-root runs bluetoothctl, which takes about a
// second, and once it has sent Pause the phone pauses. A phone that pressed play meanwhile
// (it woke the speaker from the standby just chosen) was paused by it, and the speaker stayed
// on Bluetooth without sound. So once the pauses on their way have returned, a phone that was
// started since Bluetooth was left is told to play again: it asked to, and a phone that is
// started takes the speaker. Its stream may yet have to claim Bluetooth, so the selection is
// not asked. A phone that was not started asked for nothing, and stays paused.
func followBluetooth(
	ctx context.Context, speaker *speakerstate.Speaker, phone btPhone, idle time.Duration, log *slog.Logger,
) {
	selected := false

	var drop <-chan time.Time

	paused := make(chan struct{})
	pausing := 0 // pauses on their way

	var startsAtLeave uint64

	for {
		changed := speaker.Changed()

		now := speaker.StatusSnapshot().Source == sourceBluetooth
		if now != selected {
			if now {
				drop = nil
			} else {
				drop = time.After(idle)
				startsAtLeave = phone.starts()
				pausing++

				go pausePhone(ctx, phone.pause, paused, log)
			}

			selected = now
		}

		select {
		case <-ctx.Done():
			return
		case <-changed:
		case <-paused:
			pausing--

			if pausing == 0 && phone.starts() != startsAtLeave {
				err := phone.play()
				if err != nil {
					log.Warn("play phone again", "err", err)
				}
			}
		case <-drop:
			drop = nil

			err := phone.disconnect()
			if err != nil {
				log.Warn("drop idle phone", "err", err)
			}
		}
	}
}

// pausePhone tells the phone to pause after Bluetooth was left, and says on done when that
// returned.
func pausePhone(ctx context.Context, pause func() error, done chan<- struct{}, log *slog.Logger) {
	err := pause()
	if err != nil {
		log.Warn("pause phone", "err", err)
	}

	select {
	case done <- struct{}{}:
	case <-ctx.Done():
	}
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

// recallLostPhone calls the phones back after a link timed out while Bluetooth is still the
// source, a bounded number of times; bt-ctl.sh returns at once when a phone is back. One
// recall runs at a time: recalling is set while one does.
func recallLostPhone(ctx context.Context, speaker *speakerstate.Speaker, recalling *atomic.Bool, log *slog.Logger) {
	if !recalling.CompareAndSwap(false, true) {
		return
	}
	defer recalling.Store(false)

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
