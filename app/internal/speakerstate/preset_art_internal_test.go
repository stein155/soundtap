// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package speakerstate

import "testing"

// A logo found for a preset lands only while the slot still holds that station.
func TestSetPresetArtKeepsANewerPreset(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	spk := New()

	err := spk.StorePreset(ctx, 1, "TUNEIN", "stationurl", "/v1/playback/station/s6712", "Radio 538", "")
	if err != nil {
		t.Fatal(err)
	}

	set, err := spk.SetPresetArt(ctx, 1, "/v1/playback/station/s9483", "https://cdn.example/s9483.png")
	if err != nil || set {
		t.Fatalf("logo for another station set = %v, %v", set, err)
	}

	set, err = spk.SetPresetArt(ctx, 1, "/v1/playback/station/s6712", "https://cdn.example/s6712.png")
	if err != nil || !set || spk.presets[1].Art != "https://cdn.example/s6712.png" {
		t.Fatalf("logo set = %v, %v; art %q", set, err, spk.presets[1].Art)
	}
}
