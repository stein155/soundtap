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
	marker := filepath.Join(t.TempDir(), "selected")

	var pauses, drops atomic.Int32

	ctx := t.Context()

	go followBluetooth(ctx, speaker, marker, func() {},
		func() error {
			pauses.Add(1)

			return nil
		}, func() error {
			drops.Add(1)

			return nil
		},
		50*time.Millisecond, slog.Default())

	exists := func() bool {
		_, err := os.Stat(marker)

		return err == nil
	}

	speaker.ApplyKey(sourceBluetooth)
	waitFor(t, "the marker", exists)
	speaker.ApplyKey("AUX_INPUT")
	waitFor(t, "the marker to go", func() bool { return !exists() })
	waitFor(t, "the pause", func() bool { return pauses.Load() == 1 })
	waitFor(t, "the link to drop", func() bool { return drops.Load() == 1 })
}

func TestFollowBluetoothKeepsTheLinkWhenSelectedAgain(t *testing.T) {
	t.Parallel()

	speaker := speakerstate.New()
	marker := filepath.Join(t.TempDir(), "selected")

	var drops atomic.Int32

	ctx := t.Context()

	go followBluetooth(ctx, speaker, marker, func() {},
		func() error { return nil }, func() error {
			drops.Add(1)

			return nil
		},
		200*time.Millisecond, slog.Default())

	exists := func() bool {
		_, err := os.Stat(marker)

		return err == nil
	}

	speaker.ApplyKey(sourceBluetooth)
	waitFor(t, "the marker", exists)
	speaker.ApplyKey("AUX_INPUT")
	waitFor(t, "the marker to go", func() bool { return !exists() })
	speaker.ApplyKey(sourceBluetooth)
	waitFor(t, "the marker again", exists)
	time.Sleep(300 * time.Millisecond)

	if drops.Load() != 0 {
		t.Fatal("dropped the link of a Bluetooth selected again")
	}
}

func TestYieldBluetoothWaitsForTheWriterToGo(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	marker, routed := filepath.Join(dir, "selected"), filepath.Join(dir, "routed")

	for _, p := range []string{marker, routed} {
		err := os.WriteFile(p, nil, 0o600)
		if err != nil {
			t.Fatal(err)
		}
	}

	var woken, quiet atomic.Bool

	// bt.sh, woken: it sees the marker gone and reaps its writer a moment later.
	wake := func() {
		woken.Store(true)

		go func() {
			time.Sleep(100 * time.Millisecond)

			if !exists(marker) {
				_ = os.Remove(routed)
			}
		}()
	}

	start := time.Now()

	yieldBluetooth(marker, routed, wake, func() { quiet.Store(!exists(routed)) }, 5*time.Second)

	if exists(marker) {
		t.Fatal("the selection marker is still there")
	}

	if !woken.Load() {
		t.Fatal("bt.sh was not woken")
	}

	if exists(routed) {
		t.Fatal("yieldBluetooth returned while the writer still ran")
	}

	if !quiet.Load() {
		t.Fatal("the bus wait ran before the writer was gone")
	}

	if took := time.Since(start); took > 2*time.Second {
		t.Fatalf("took %v", took)
	}
}

func TestYieldBluetoothIsBoundedWithoutAnAnswer(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	routed := filepath.Join(dir, "routed")

	err := os.WriteFile(routed, nil, 0o600)
	if err != nil {
		t.Fatal(err)
	}

	start := time.Now()

	yieldBluetooth(filepath.Join(dir, "selected"), routed, func() {}, nil, 100*time.Millisecond)

	if took := time.Since(start); took > time.Second {
		t.Fatalf("a bt.sh that never answers held the source change for %v", took)
	}
}

func TestYieldBluetoothWithNothingRoutedReturnsAtOnce(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	waited := false

	yieldBluetooth(filepath.Join(dir, "selected"), filepath.Join(dir, "routed"), func() {},
		func() { waited = true }, time.Second)

	if waited {
		t.Fatal("waited for a quiet bus with nothing of Bluetooth's on it")
	}
}
