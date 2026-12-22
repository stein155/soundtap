// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package btstandby_test

import (
	"log/slog"
	"testing"
	"time"

	"github.com/stein155/soundtap/app/internal/btstandby"
	"github.com/stein155/soundtap/app/internal/speakerstate"
)

const bluetooth = "BLUETOOTH"

func never() bool { return false }

func noPhone() (bool, bool) { return false, true }

// After the grace the speaker goes to standby only when Bluetooth is still the same
// selection, no phone is connected and no install or update runs.
func TestPhoneLeftEndsBluetoothOnlyWhenNothingKeepsIt(t *testing.T) {
	t.Parallel()

	for _, row := range []struct {
		name                string
		then                string // the source picked during the grace, "" for none
		connected, updating bool
		want                bool
	}{
		{"the phone left Bluetooth", "", false, false, true},
		{"the phone came back in the grace", "", true, false, false},
		{"an install or update runs", "", false, true, false},
		{"the user picked another source", "TUNEIN", false, false, false},
		{"this speaker joined a group", "MULTIROOM", false, false, false},
	} {
		ctx := t.Context()
		speaker := speakerstate.New()
		_ = speaker.SetSource(ctx, bluetooth)

		run := btstandby.WhenPhoneLeft(ctx, speaker,
			func() (bool, bool) { return row.connected, true },
			func() bool { return row.updating }, time.Millisecond, slog.Default())(nil)
		if row.then != "" {
			_ = speaker.SetSource(ctx, row.then)
		}

		run()

		if got := speaker.IsStandby(); got != row.want {
			t.Errorf("%s: standby %v, want %v", row.name, got, row.want)
		}
	}
}

// A phone that disconnects while another source plays changes nothing.
func TestPhoneLeftOnAnotherSource(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	speaker := speakerstate.New()

	_ = speaker.SetSource(ctx, "AIRPLAY")
	if run := btstandby.WhenPhoneLeft(ctx, speaker, noPhone, never, time.Millisecond, slog.Default())(nil); run != nil {
		t.Fatal("disconnect on another source started a standby timer")
	}

	if speaker.IsStandby() {
		t.Fatal("standby for a phone that left while Bluetooth was not the source")
	}
}

func TestPhoneLeftWaitsForGrace(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	speaker := speakerstate.New()
	_ = speaker.SetSource(ctx, bluetooth)

	done := make(chan struct{})
	go func() {
		defer close(done)

		btstandby.WhenPhoneLeft(ctx, speaker, noPhone, never, 100*time.Millisecond, slog.Default())(nil)()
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
	_ = speaker.SetSource(ctx, bluetooth)
	back := make(chan struct{})
	done := make(chan struct{})

	go func() {
		defer close(done)

		btstandby.WhenPhoneLeft(ctx, speaker, noPhone, never, time.Second, slog.Default())(back)()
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

// While the link state is unknown, another source picked in the grace ends the wait.
func TestPhoneLeftStopsWaitingOnAnotherSource(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	speaker := speakerstate.New()
	_ = speaker.SetSource(ctx, bluetooth)
	run := btstandby.WhenPhoneLeft(ctx, speaker, func() (bool, bool) { return false, false },
		never, time.Millisecond, slog.Default())(nil)
	_ = speaker.SetSource(ctx, "TUNEIN")

	done := make(chan struct{})
	go func() { defer close(done); run() }()

	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("kept waiting for the link after another source was picked")
	}

	if speaker.IsStandby() {
		t.Fatal("standby after another source was picked")
	}
}
