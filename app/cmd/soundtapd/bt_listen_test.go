// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package main

import (
	"context"
	"errors"
	"log/slog"
	"sync/atomic"
	"testing"
	"time"
)

// The ear claims once it heard sound, and Stop returns only once the listen let go of the
// phone's stream: the switch calls it before bt.sh opens that stream for bluealsa-aplay.
func TestPhoneEarClaimsOnSoundAndStopLetsGo(t *testing.T) {
	t.Parallel()

	var (
		ear              phoneEar
		listens, holding atomic.Int32
	)

	sound := make(chan bool)
	claimed := make(chan struct{}, 1)

	ear.wire(func(ctx context.Context, _ func() bool) (bool, error) {
		listens.Add(1)
		holding.Store(1)

		defer holding.Store(0)

		select {
		case s := <-sound:
			return s, nil
		case <-ctx.Done():
			time.Sleep(20 * time.Millisecond) // closing the stream takes a moment

			return false, nil
		}
	}, func() bool { return true }, func() { claimed <- struct{}{} }, slog.New(slog.DiscardHandler))

	ear.Listen(t.Context())
	waitFor(t, "the listen", func() bool { return listens.Load() == 1 })
	ear.Listen(t.Context()) // asked again while it runs: the same listen goes on

	sound <- true

	select {
	case <-claimed:
	case <-time.After(5 * time.Second):
		t.Fatal("sound claimed nothing")
	}

	// The second ask is dropped: the claim the sound made is on its way, and a listen then
	// could still hold the stream once the switch hands it to bluealsa-aplay.
	waitFor(t, "the listen to end", func() bool {
		ear.mu.Lock()
		defer ear.mu.Unlock()

		return ear.cancel == nil
	})

	if got := listens.Load(); got != 1 {
		t.Fatalf("%d listens after sound, want 1", got)
	}

	ear.Listen(t.Context())
	waitFor(t, "the next listen", func() bool { return listens.Load() == 2 })
	ear.Stop()

	if holding.Load() != 0 {
		t.Fatal("Stop returned while the listen still held the stream")
	}

	// Stopped, the ear listens to nothing until it is opened: the switch published Bluetooth,
	// and the speaker's state shows it only some time later.
	ear.Listen(t.Context())
	time.Sleep(50 * time.Millisecond)

	if got := listens.Load(); got != 2 {
		t.Fatalf("listened after Stop: %d listens, want 2", got)
	}

	ear.Open()
	ear.Listen(t.Context())
	waitFor(t, "a listen once opened", func() bool { return listens.Load() == 3 })
	ear.Stop()

	select {
	case <-claimed:
		t.Fatal("a stopped listen claimed")
	default:
	}
}

var errBusy = errors.New("busy")

// A listen that failed while the phone may still take the speaker is tried again: the
// stream may still be busy for a moment after bluealsa-aplay let go of it.
func TestPhoneEarTriesAFailedListenAgain(t *testing.T) {
	t.Parallel()

	var (
		ear     phoneEar
		listens atomic.Int32
	)

	claimed := make(chan struct{}, 1)

	ear.wire(func(context.Context, func() bool) (bool, error) {
		if listens.Add(1) == 1 {
			return false, errBusy
		}

		return true, nil
	}, func() bool { return true }, func() { claimed <- struct{}{} }, slog.New(slog.DiscardHandler))

	ear.Listen(t.Context())

	select {
	case <-claimed:
	case <-time.After(5 * time.Second):
		t.Fatal("the second listen claimed nothing")
	}

	ear.Stop()
}

// Unwired, as off the speaker or without Bluetooth, the ear listens to nothing.
func TestPhoneEarUnwired(t *testing.T) {
	t.Parallel()

	var ear phoneEar

	ear.Listen(t.Context())
	ear.Stop()
}
