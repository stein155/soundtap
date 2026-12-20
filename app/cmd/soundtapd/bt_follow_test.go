// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package main

import (
	"log/slog"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stein155/soundtap/app/internal/speakerstate"
)

func waitFor(t *testing.T, what string, ok func() bool) {
	t.Helper()

	deadline := time.Now().Add(5 * time.Second)
	for !ok() {
		if time.Now().After(deadline) {
			t.Fatal("timed out waiting for " + what)
		}

		time.Sleep(5 * time.Millisecond)
	}
}

func TestFollowBluetoothLeavesAndDropsTheLink(t *testing.T) {
	t.Parallel()

	speaker := speakerstate.New()

	var pauses, drops atomic.Int32

	ctx := t.Context()

	go followBluetooth(ctx, speaker,
		func() error {
			pauses.Add(1)

			return nil
		}, func() error {
			drops.Add(1)

			return nil
		},
		50*time.Millisecond, slog.Default())

	speaker.ApplyKey(sourceBluetooth)
	time.Sleep(50 * time.Millisecond)
	speaker.ApplyKey("AUX_INPUT")
	waitFor(t, "the pause", func() bool { return pauses.Load() == 1 })
	waitFor(t, "the link to drop", func() bool { return drops.Load() == 1 })
}

func TestFollowBluetoothKeepsTheLinkWhenSelectedAgain(t *testing.T) {
	t.Parallel()

	speaker := speakerstate.New()

	var pauses, drops atomic.Int32

	ctx := t.Context()

	go followBluetooth(ctx, speaker,
		func() error {
			pauses.Add(1)

			return nil
		}, func() error {
			drops.Add(1)

			return nil
		},
		200*time.Millisecond, slog.Default())

	speaker.ApplyKey(sourceBluetooth)
	time.Sleep(50 * time.Millisecond)
	speaker.ApplyKey("AUX_INPUT")
	waitFor(t, "the pause", func() bool { return pauses.Load() == 1 })
	speaker.ApplyKey(sourceBluetooth)
	time.Sleep(300 * time.Millisecond)

	if drops.Load() != 0 {
		t.Fatal("dropped the link of a Bluetooth selected again")
	}
}

func TestYieldBluetoothWaitsForTheWriterToGo(t *testing.T) {
	t.Parallel()

	routed := filepath.Join(t.TempDir(), "routed")

	err := os.WriteFile(routed, nil, 0o600)
	if err != nil {
		t.Fatal(err)
	}

	var woken atomic.Bool

	// bt.sh, woken: it reads the selected source and reaps its writer a moment later.
	wake := func() {
		woken.Store(true)

		go func() {
			time.Sleep(100 * time.Millisecond)

			_ = os.Remove(routed)
		}()
	}

	start := time.Now()

	yieldBluetooth(routed, wake, 5*time.Second)

	if !woken.Load() {
		t.Fatal("bt.sh was not woken")
	}

	if exists(routed) {
		t.Fatal("yieldBluetooth returned while the writer still ran")
	}

	if took := time.Since(start); took > 2*time.Second {
		t.Fatalf("took %v", took)
	}
}

func TestYieldBluetoothIsBoundedWithoutAnAnswer(t *testing.T) {
	t.Parallel()

	routed := filepath.Join(t.TempDir(), "routed")

	err := os.WriteFile(routed, nil, 0o600)
	if err != nil {
		t.Fatal(err)
	}

	start := time.Now()

	yieldBluetooth(routed, func() {}, 100*time.Millisecond)

	if took := time.Since(start); took > time.Second {
		t.Fatalf("a bt.sh that never answers held the source change for %v", took)
	}
}

func TestYieldBluetoothWithNothingRoutedReturnsAtOnce(t *testing.T) {
	t.Parallel()

	woken := false

	yieldBluetooth(filepath.Join(t.TempDir(), "routed"), func() { woken = true }, time.Second)

	if woken {
		t.Fatal("woke bt.sh with nothing of Bluetooth's on the bus")
	}
}

func TestPhoneLeftEndsBluetooth(t *testing.T) {
	t.Parallel()

	for _, row := range []struct {
		name              string
		source            string
		connected, update bool
		want              bool
	}{
		{"the phone left Bluetooth", sourceBluetooth, false, false, true},
		{"the phone came back in the grace", sourceBluetooth, true, false, false},
		{"the user picked another source", "TUNEIN", false, false, false},
		{"this speaker follows a group", "MULTIROOM", false, false, false},
		{"already in standby", "STANDBY", false, false, false},
		{"an install or update runs", sourceBluetooth, false, true, false},
	} {
		if got := phoneLeftEndsBluetooth(row.source, row.connected, row.update); got != row.want {
			t.Errorf("%s: got %v, want %v", row.name, got, row.want)
		}
	}
}

func TestStandbyWhenPhoneLeft(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	never := func() bool { return false }
	noPhone := func() (bool, bool) { return false, true }

	speaker := speakerstate.New()
	_ = speaker.SetSource(ctx, sourceBluetooth)
	standbyWhenPhoneLeft(ctx, speaker, noPhone, never, time.Millisecond, slog.Default())(nil)()

	if !speaker.IsStandby() {
		t.Fatal("a phone that left Bluetooth did not end in standby")
	}

	// A phone that reconnects within the grace keeps Bluetooth.
	back := speakerstate.New()
	_ = back.SetSource(ctx, sourceBluetooth)
	standbyWhenPhoneLeft(ctx, back, func() (bool, bool) { return true, true },
		never, time.Millisecond, slog.Default())(nil)()

	if back.IsStandby() {
		t.Fatal("standby although the phone came back")
	}

	// A phone that disconnects while another source plays changes nothing.
	other := speakerstate.New()

	_ = other.SetSource(ctx, "AIRPLAY")
	if run := standbyWhenPhoneLeft(ctx, other, noPhone, never, time.Millisecond, slog.Default())(nil); run != nil {
		t.Fatal("disconnect on another source started a standby timer")
	}

	if other.IsStandby() {
		t.Fatal("standby for a phone that left while Bluetooth was not the source")
	}
}

func TestPhoneLeftWaitsForGrace(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	speaker := speakerstate.New()
	_ = speaker.SetSource(ctx, sourceBluetooth)

	done := make(chan struct{})
	go func() {
		defer close(done)

		standbyWhenPhoneLeft(ctx, speaker, func() (bool, bool) { return false, true },
			func() bool { return false }, 100*time.Millisecond, slog.Default())(nil)()
	}()

	select {
	case <-done:
		t.Fatal("standby before the grace ended")
	case <-time.After(20 * time.Millisecond):
	}

	if speaker.IsStandby() {
		t.Fatal("entered standby during the grace")
	}

	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("standby grace did not end")
	}

	if !speaker.IsStandby() {
		t.Fatal("did not enter standby after the grace")
	}
}

func TestReconnectCancelsStandbyGrace(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	speaker := speakerstate.New()
	_ = speaker.SetSource(ctx, sourceBluetooth)
	back := make(chan struct{})
	done := make(chan struct{})

	go func() {
		defer close(done)

		standbyWhenPhoneLeft(ctx, speaker, func() (bool, bool) { return false, true },
			func() bool { return false }, time.Second, slog.Default())(back)()
	}()

	close(back)

	select {
	case <-done:
	case <-time.After(500 * time.Millisecond):
		t.Fatal("reconnect did not cancel the timer")
	}

	if speaker.IsStandby() {
		t.Fatal("entered standby after reconnection")
	}
}
