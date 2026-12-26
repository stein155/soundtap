// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package speakerstate_test

import (
	"testing"

	"github.com/stein155/soundtap/app/internal/speakerstate"
)

const failedSpotifyURI = "spotify:playlist:37i9dQZF1DXcBWIGoYBM5M"

// spotifyPresetSpeaker is a speaker with a Spotify preset on key 1 whose loads are counted.
func spotifyPresetSpeaker(t *testing.T) (*speakerstate.Speaker, chan string) {
	t.Helper()

	spk := speakerstate.New()
	loads := make(chan string, 4)

	spk.OnSpotifyPreset(func(uri string) { loads <- uri })

	err := spk.StorePreset(t.Context(), 1, "SPOTIFY", "uri", failedSpotifyURI, "Road trip", "")
	if err != nil {
		t.Fatal(err)
	}

	spk.ApplyKey("PRESET_1")

	if uri := <-loads; uri != failedSpotifyURI {
		t.Fatalf("loaded %q", uri)
	}

	return spk, loads
}

// A Spotify preset that cannot start shows failed; pause and stop leave it so, and play
// loads it again. It never shows Spotify playing while nothing plays.
func TestAFailedSpotifyPresetPlaysOnlyByLoadingAgain(t *testing.T) {
	t.Parallel()

	spk, loads := spotifyPresetSpeaker(t)
	spk.FailSource("SPOTIFY", failedSpotifyURI, "not signed in")

	for _, key := range []string{"PAUSE", "STOP"} {
		spk.ApplyKey(key)

		if got := now(t, spk); got.Source != "SPOTIFY" || !got.Failed || got.PlayStatus != "STOP_STATE" {
			t.Fatalf("after %s: %s %s failed %v, want the failed preset", key, got.Source, got.PlayStatus, got.Failed)
		}
	}

	spk.ApplyKey("PLAY_PAUSE")

	if got := now(t, spk); got.Source != "SPOTIFY" || got.Failed || got.PlayStatus != "BUFFERING_STATE" {
		t.Fatalf("after PLAY_PAUSE: %s %s failed %v, want the preset loading again",
			got.Source, got.PlayStatus, got.Failed)
	}

	if uri := <-loads; uri != failedSpotifyURI {
		t.Fatalf("loaded %q again", uri)
	}
}

// A preset paused while it loads still shows failed when its load fails.
func TestASpotifyPresetPausedWhileLoadingStillFails(t *testing.T) {
	t.Parallel()

	spk, _ := spotifyPresetSpeaker(t)
	spk.ApplyKey("PLAY_PAUSE")
	spk.FailSource("SPOTIFY", failedSpotifyURI, "not signed in")

	if got := now(t, spk); got.Source != "SPOTIFY" || !got.Failed || got.FailReason != "not signed in" {
		t.Fatalf("now %s %s failed %v %q, want the failed preset",
			got.Source, got.PlayStatus, got.Failed, got.FailReason)
	}
}
