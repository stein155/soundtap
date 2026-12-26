// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package speakerstate_test

import (
	"bytes"
	"log/slog"
	"strings"
	"testing"

	"github.com/stein155/soundtap/app/internal/speaker"
	"github.com/stein155/soundtap/app/internal/speakerstate"
)

// newLoggedSpeaker is a speaker whose volume log goes to the returned buffer.
func newLoggedSpeaker() (*speakerstate.Speaker, *bytes.Buffer) {
	var buf bytes.Buffer

	spk := speakerstate.New() // 30
	spk.SetLog(slog.New(slog.NewTextHandler(&buf, nil)))

	return spk, &buf
}

// Every volume and mute change is logged once, with the old and new value and its origin.
func TestVolumeChangesAreLoggedWithTheirOrigin(t *testing.T) {
	t.Parallel()

	spk, buf := newLoggedSpeaker()
	ctx := t.Context()

	err := spk.SetVolume(speaker.WithOrigin(ctx, "upnp", "192.0.2.9"), 42)
	if err != nil {
		t.Fatal(err)
	}

	err = spk.SetVolume(ctx, 42) // no change: no line
	if err != nil {
		t.Fatal(err)
	}

	spk.ApplyKey("MUTE")
	spk.ApplyKeyFrom("lpm", "MUTE")
	spk.MarkMuted("lpm")

	err = spk.SetVolume(ctx, 20)
	if err != nil {
		t.Fatal(err)
	}

	want := []string{
		`from=30 to=42 muted=false origin=upnp client=192.0.2.9`,
		`from=42 to=42 muted=true origin=key was_muted=false`,
		`from=42 to=42 muted=false origin=lpm was_muted=true`,
		`from=42 to=42 muted=true origin=lpm was_muted=false`,
		`from=42 to=20 muted=true origin=internal`,
	}

	lines := strings.Split(strings.TrimSpace(buf.String()), "\n")
	if len(lines) != len(want) {
		t.Fatalf("%d lines, want %d:\n%s", len(lines), len(want), buf)
	}

	for i, line := range lines {
		if !strings.Contains(line, `msg="volume change"`) || !strings.HasSuffix(line, want[i]) {
			t.Errorf("line %d = %q, want it to end in %q", i, line, want[i])
		}
	}
}

// SwapVolume writes only over the level expected, and never lifts a mute, also when it
// raises the level an unmute returns to.
func TestSwapVolumeKeepsOthersLevelsAndMutes(t *testing.T) {
	t.Parallel()

	spk, _ := newLoggedSpeaker() // 30
	ctx := t.Context()

	swapped, err := spk.SwapVolume(ctx, 25, 10)
	if err != nil || swapped {
		t.Fatalf("swap over another level = %v, %v; want refused", swapped, err)
	}

	swapped, err = spk.SwapVolume(ctx, 30, 10)
	if err != nil || !swapped {
		t.Fatalf("swap = %v, %v; want done", swapped, err)
	}

	err = spk.Key(ctx, "MUTE")
	if err != nil {
		t.Fatal(err)
	}

	swapped, err = spk.SwapVolume(ctx, 10, 30)
	if err != nil || !swapped {
		t.Fatalf("swap while muted = %v, %v; want done", swapped, err)
	}

	if v, _ := spk.Volume(ctx); v != 30 || !spk.Muted() {
		t.Fatalf("volume %d, muted %v; want 30 and still muted", v, spk.Muted())
	}
}

// The status says what the last volume or mute change came from, so the ST20's panel can
// leave out the sleep timer's fade; a change that moves nothing keeps the one before.
func TestStatusNamesTheVolumeOrigin(t *testing.T) {
	t.Parallel()

	spk, _ := newLoggedSpeaker() // 30
	ctx := t.Context()

	swapped, err := spk.SwapVolume(speaker.WithOrigin(ctx, "sleep", ""), 30, 29)
	if err != nil || !swapped {
		t.Fatalf("swap: %v, %v", swapped, err)
	}

	if got := spk.StatusSnapshot().VolumeOrigin; got != "sleep" {
		t.Fatalf("after a fade step: origin %q", got)
	}

	err = spk.SetVolume(speaker.WithOrigin(ctx, "web", "192.0.2.9"), 29) // no change
	if err != nil {
		t.Fatal(err)
	}

	if got := spk.StatusSnapshot().VolumeOrigin; got != "sleep" {
		t.Fatalf("after no change: origin %q", got)
	}

	spk.ApplyKey("VOLUME_UP")

	if got := spk.StatusSnapshot().VolumeOrigin; got != "key" {
		t.Fatalf("after a key: origin %q", got)
	}
}
