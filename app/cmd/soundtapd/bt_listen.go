// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package main

import (
	"context"
	"log/slog"
	"sync"
	"time"
)

// earRetry is how long the ear waits before it tries again a listen that failed while the
// phone could still take the speaker: bluealsa-aplay may still hold the stream for a moment
// after Bluetooth was left, and bluealsa may show the stream as running a moment late.
const earRetry = 250 * time.Millisecond

// phoneEar listens to a phone's stream for sound while the phone may take the speaker
// (speakerstate's BluetoothListen), without playing it, and claims Bluetooth once it hears
// some. A phone that reports playing while it streams silence, as one that is only Spotify's
// remote control does, takes nothing (Werkkamer, 2026-12-30). One listen runs at a time.
type phoneEar struct {
	mu     sync.Mutex
	hear   func(ctx context.Context, want func() bool) (bool, error)
	want   func() bool
	heard  func()
	log    *slog.Logger
	again  bool               // a listen was asked for since the running one began
	closed bool               // Bluetooth is published: listen to nothing until another source is
	cancel context.CancelFunc // ends the running listen; nil when none runs
	done   chan struct{}      // closed once the running listen let go of the phone's stream
}

// btEar is soundtapd's ear on the phone. bluetoothAgent wires it on a speaker with Bluetooth;
// unwired, it listens to nothing.
//
//nolint:gochecknoglobals // process-wide state: one phone stream, which the switch frees
var btEar = &phoneEar{}

// Listen listens to the phone's stream until it carries sound or may no longer take the
// speaker. Asked while a listen runs, that one goes on, and listens once more if it ends
// without sound: the speaker's state may have moved on since it last looked. Once it heard
// sound it listens no more: the claim it made is on its way.
func (e *phoneEar) Listen(ctx context.Context) {
	e.mu.Lock()
	defer e.mu.Unlock()

	if e.hear == nil || e.closed {
		return
	}

	e.again = true
	if e.cancel != nil {
		return
	}

	ctx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	e.cancel, e.done = cancel, done

	goSafe("bt-listen", func() {
		defer close(done)
		defer cancel()

		e.run(ctx)
	})
}

// Stop ends a running listen and returns once it let go of the phone's stream, which
// bluealsa gives to one client at a time: the source switch calls it before it tells bt.sh
// that Bluetooth is selected, so bluealsa-aplay can open it. bluealsa-aplay does not try
// again a stream it found busy, so no listen starts after it until Open: the speaker's state
// shows Bluetooth only some time after the switch published it.
func (e *phoneEar) Stop() {
	e.mu.Lock()
	cancel, done := e.cancel, e.done
	e.again, e.closed = false, true
	e.mu.Unlock()

	if cancel == nil {
		return
	}

	cancel()
	<-done
}

// Open lets the ear listen again: the source switch published another source than Bluetooth.
func (e *phoneEar) Open() {
	e.mu.Lock()
	e.closed = false
	e.mu.Unlock()
}

// wire sets what the ear listens with and what it does once it heard sound.
func (e *phoneEar) wire(
	hear func(context.Context, func() bool) (bool, error), want func() bool, heard func(), log *slog.Logger,
) {
	e.mu.Lock()
	e.hear, e.want, e.heard, e.log = hear, want, heard, log
	e.mu.Unlock()
}

func (e *phoneEar) run(ctx context.Context) {
	logged := false

	for {
		e.mu.Lock()
		if !e.again || ctx.Err() != nil {
			e.cancel, e.done, e.again = nil, nil, false
			e.mu.Unlock()

			return
		}

		e.again = false
		e.mu.Unlock()

		heard, err := e.hear(ctx, e.want)
		if heard {
			e.mu.Lock()
			e.again = false
			e.mu.Unlock()
			// Not here: the claim it makes ends in Stop, which waits for this listen.
			goSafe("bt-heard", e.heard)

			continue
		}

		if err != nil && ctx.Err() == nil && e.want() {
			if !logged {
				e.log.Info("bluetooth: listening to the phone again", "comp", "bt-follow", "err", err)

				logged = true
			}

			e.retry(ctx)
		}
	}
}

// retry asks for another listen after earRetry, unless the ear is stopped first.
func (e *phoneEar) retry(ctx context.Context) {
	select {
	case <-ctx.Done():
	case <-time.After(earRetry):
		e.mu.Lock()
		e.again = true
		e.mu.Unlock()
	}
}
