// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package web

import (
	"context"
	"net/http"
	"testing"
	"time"
)

// A restart or a power cut during the fade must not bring the speaker back at a faded level:
// the level to save for the next start is the one from before the fade while the fade's own
// level stands, and the one somebody sets during the fade once they set it.
func TestSleepFadeSavesTheLevelFromBefore(t *testing.T) {
	t.Parallel()

	srv, spk, _ := radioServer(t)
	srv.sleepUnit, srv.sleepFadeLen = 3*time.Second, 2500*time.Millisecond

	playStation(t, spk)
	setVolume(t, spk, 30)

	if got := srv.VolumeToSave(30); got != 30 {
		t.Fatalf("before the timer: save %d, want 30", got)
	}

	radioDo(t, srv.Handler(), http.MethodPost, "/api/sleep", `{"minutes":1}`)

	eventually(t, "faded", func() bool {
		v := volumeOf(context.Background(), spk)

		return v > 0 && v < 25
	})

	if v, got := volumeOf(context.Background(), spk), srv.VolumeToSave(volumeOf(context.Background(), spk)); got != 30 {
		t.Fatalf("faded to about %d: save %d, want the 30 from before the fade", v, got)
	}

	setVolume(t, spk, 70)

	if got := srv.VolumeToSave(70); got != 70 {
		t.Fatalf("set to 70 during the fade: save %d, want 70", got)
	}
}
