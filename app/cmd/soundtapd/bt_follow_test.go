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
