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
