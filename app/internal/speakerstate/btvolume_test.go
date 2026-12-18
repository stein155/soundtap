// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package speakerstate_test

import (
	"testing"

	"github.com/stein155/soundtap/app/internal/speakerstate"
)

func TestBluetoothVolumeIsConditionalAndCapped(t *testing.T) {
	t.Parallel()

	spk := speakerstate.New() // 30
	ctx := t.Context()

	steps := []struct {
		name            string
		expected, level int
		first           bool
		want            int
		ok              bool
	}{
		{"a first event raises one phone step at most", 30, 100, true, 35, true},
		{"a first event may lower", 35, 20, true, 20, true},
		{"a raise is capped per event", 20, 100, false, 30, true},
		{"a lower is not capped", 30, 0, false, 0, true},
		{"a stale base loses", 30, 25, false, 0, false},
	}
	for _, st := range steps {
		got, ok, err := spk.SetBluetoothVolume(ctx, st.expected, st.level, st.first)
		if err != nil || ok != st.ok || (ok && got != st.want) {
			t.Fatalf("%s: got %d %v %v, want %d %v", st.name, got, ok, err, st.want, st.ok)
		}
	}

	if v, _ := spk.Volume(ctx); v != 0 {
		t.Fatalf("volume %d, want 0", v)
	}
}

func TestBluetoothVolumeUnmutesOnlyOnARaise(t *testing.T) {
	t.Parallel()

	spk := speakerstate.New() // 30
	ctx := t.Context()

	spk.ApplyKey("MUTE")

	if _, ok, _ := spk.SetBluetoothVolume(ctx, 30, 24, false); !ok || !spk.Muted() {
		t.Fatalf("a lower level unmuted (ok %v)", ok)
	}

	if v, _ := spk.Volume(ctx); v != 24 {
		t.Fatalf("stored level %d, want 24", v)
	}

	if _, ok, _ := spk.SetBluetoothVolume(ctx, 24, 30, false); !ok || spk.Muted() {
		t.Fatalf("a raise stayed muted (ok %v)", ok)
	}
}

// A phone that offers an AVRCP player can skip and pause from the app; only while Bluetooth
// is the source, and a source change forgets it until the phone says so again.
func TestBluetoothPhonePlayerCanSkip(t *testing.T) {
	t.Parallel()

	spk := speakerstate.New()
	ctx := t.Context()

	canSkip := func() bool {
		n, err := spk.NowPlaying(ctx)
		if err != nil {
			t.Fatal(err)
		}

		return n.CanSkip
	}

	spk.SetBluetoothTrack("Anna", "Song", "Band", "", true) // not the source yet: ignored
	_ = spk.SetSource(ctx, "BLUETOOTH")

	if canSkip() {
		t.Fatal("can skip before the phone said it has a player")
	}

	spk.SetBluetoothTrack("Anna", "", "", "", true)

	if !canSkip() {
		t.Fatal("a phone with a player cannot skip")
	}

	spk.SetBluetoothTrack("Anna", "", "", "", false)

	if canSkip() {
		t.Fatal("a phone without a player can skip")
	}

	spk.SetBluetoothTrack("Anna", "", "", "", true)
	_ = spk.SetSource(ctx, "AIRPLAY")
	_ = spk.SetSource(ctx, "BLUETOOTH")

	if canSkip() {
		t.Fatal("the player outlived a source change")
	}
}
