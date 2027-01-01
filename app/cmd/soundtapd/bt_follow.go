// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package main

import (
	"context"
	"log/slog"
	"maps"
	"sync"
	"sync/atomic"
	"time"

	"github.com/godbus/dbus/v5"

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

// btPhone is what followBluetooth asks of the phone and the speaker: AVRCP pause and play,
// dropping the links of all phones but some, how many times a phone's sound took the speaker
// (btPhoneHeard) and a phone was started (btPhoneStarts), how many times each phone connected
// (btPhoneConnects), and whether the speaker is in standby.
type btPhone struct {
	pause, play    func() error
	disconnect     func(keep []dbus.ObjectPath) error
	heard, started func() uint64
	connected      func() map[dbus.ObjectPath]uint64
	asleep         func() bool
}

// btPhoneStarts counts the times a phone's AVRCP player turned to playing.
//
//nolint:gochecknoglobals // process-wide state: the agent counts, followBluetooth reads
var btPhoneStarts atomic.Uint64

// btPhoneHeard counts the times a phone's stream was heard to carry sound while it could take
// the speaker: the times a phone that plays took it.
//
//nolint:gochecknoglobals // process-wide state: the ear counts, followBluetooth reads
var btPhoneHeard atomic.Uint64

// btPhoneConnects counts, per phone, the times its link came up.
//
//nolint:gochecknoglobals // process-wide state: the agent counts, followBluetooth reads
var btPhoneConnects phoneConnects

// phoneConnects counts, per phone, the times its link came up.
type phoneConnects struct {
	mu sync.Mutex
	n  map[dbus.ObjectPath]uint64
}

// add counts a link of phone coming up.
func (c *phoneConnects) add(phone dbus.ObjectPath) {
	c.mu.Lock()
	defer c.mu.Unlock()

	if c.n == nil {
		c.n = map[dbus.ObjectPath]uint64{}
	}

	c.n[phone]++
}

// counts is a copy of the counts.
func (c *phoneConnects) counts() map[dbus.ObjectPath]uint64 {
	c.mu.Lock()
	defer c.mu.Unlock()

	return maps.Clone(c.n)
}

// connectedSince lists the phones whose count in now is not the one in before.
func connectedSince(before, now map[dbus.ObjectPath]uint64) []dbus.ObjectPath {
	var since []dbus.ObjectPath

	for phone, n := range now {
		if n != before[phone] {
			since = append(since, phone)
		}
	}

	return since
}

// followBluetooth follows the selection for the phone. bt.sh routes the phone to the amp
// while the selected source the switch publishes is Bluetooth. On leaving it the phone is
// told to pause, and the links are dropped after idle unless Bluetooth is selected again
// first, but for the phones that connected since: a phone that walked out of range, which
// left Bluetooth, and came back within idle is a phone just connected, not one left unused.
// So is a second phone that connected within idle; the first phone's link is still dropped.
//
// The pause cannot be called back: soundtap-root runs bluetoothctl, which takes about a
// second, and once it has sent Pause the phone pauses. A phone that pressed play meanwhile
// (it woke the speaker from the standby just chosen) was paused by it, and the speaker stayed
// on Bluetooth without sound. So once the pauses on their way have returned, a phone whose
// sound took the speaker since Bluetooth was left is told to play again: it played, and a
// phone that plays takes the speaker. Its claim may still be on its way, so the selection is
// not asked. A phone started into the standby the pause left is told to play again too: its
// sound may not have come before the pause reached it. A phone that was only started while
// another source has the speaker, its status turning to playing without a sound (one that is
// Spotify's remote control, when the speaker's Spotify starts), took nothing and asked for
// nothing: it is not played (Werkkamer, 2026-12-30).
func followBluetooth(
	ctx context.Context, speaker *speakerstate.Speaker, phone btPhone, idle time.Duration, log *slog.Logger,
) {
	selected := false

	var drop <-chan time.Time

	paused := make(chan struct{})
	pausing := 0 // pauses on their way

	var heardAtLeave, startsAtLeave uint64

	var connectsAtLeave map[dbus.ObjectPath]uint64

	for {
		changed := speaker.Changed()

		now := speaker.StatusSnapshot().Source == sourceBluetooth
		if now != selected {
			if now {
				drop = nil
			} else {
				drop = time.After(idle)
				heardAtLeave, startsAtLeave, connectsAtLeave = phone.heard(), phone.started(), phone.connected()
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

			if pausing == 0 {
				playAgain(phone, heardAtLeave, startsAtLeave, log)
			}
		case <-drop:
			drop = nil

			err := phone.disconnect(connectedSince(connectsAtLeave, phone.connected()))
			if err != nil {
				log.Warn("drop idle phone", "err", err)
			}
		}
	}
}

// playAgain tells the phone to play once the pauses after Bluetooth was left have returned, if
// its sound was heard since, or it was started into the standby they left (followBluetooth).
func playAgain(phone btPhone, heardAtLeave, startsAtLeave uint64, log *slog.Logger) {
	if phone.heard() == heardAtLeave && (phone.started() == startsAtLeave || !phone.asleep()) {
		return
	}

	err := phone.play()
	if err != nil {
		log.Warn("play phone again", "err", err)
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
