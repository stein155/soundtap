// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package speakerstate_test

import (
	"context"
	"testing"

	"github.com/stein155/soundtap/app/internal/speakerstate"
)

func TestSetArtSetsAndClearsTheCover(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	speaker := speakerstate.New()

	err := speaker.SetSource(ctx, "AIRPLAY")
	if err != nil {
		t.Fatal(err)
	}

	_ = speaker.SetTrackMeta(ctx, "AIRPLAY", "Song", "Band", "")
	speaker.SetArt("AIRPLAY", "/api/airplay/art?v=1")

	if np, _ := speaker.NowPlaying(ctx); np.Art != "/api/airplay/art?v=1" {
		t.Fatalf("art = %q", np.Art)
	}

	speaker.SetArt("SPOTIFY", "/other") // not the source that owns the amp

	if np, _ := speaker.NowPlaying(ctx); np.Art != "/api/airplay/art?v=1" {
		t.Fatalf("a foreign source set the art: %q", np.Art)
	}

	speaker.SetArt("AIRPLAY", "")

	if np, _ := speaker.NowPlaying(ctx); np.Art != "" {
		t.Fatalf("art not cleared: %q", np.Art)
	}
}

// The cover that arrives before the source flips to AIRPLAY is applied at the flip, like the title.
func TestSetArtBeforeTheSourceFlipIsLatched(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	speaker := speakerstate.New()

	_ = speaker.SetTrackMeta(ctx, "AIRPLAY", "Song", "Band", "")
	speaker.SetArt("AIRPLAY", "/api/airplay/art?v=2")

	err := speaker.SetSource(ctx, "AIRPLAY")
	if err != nil {
		t.Fatal(err)
	}

	if np, _ := speaker.NowPlaying(ctx); np.Art != "/api/airplay/art?v=2" || np.Track != "Song" {
		t.Fatalf("after the flip: %q / %q", np.Track, np.Art)
	}
}
