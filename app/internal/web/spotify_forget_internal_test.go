// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package web

import (
	"context"
	"net/http"
	"testing"
)

// forgetCount counts the Spotify logins forgotten.
type forgetCount struct{ n int }

func (f *forgetCount) Forget() error {
	f.n++

	return nil
}

// Disconnecting Spotify while it plays kills librespot, which then never says it stopped:
// the speaker kept showing Spotify playing, its position counting, until auto-off.
func TestSpotifyDisconnectReleasesSpotify(t *testing.T) {
	t.Parallel()

	srv, spk, _ := radioServer(t)
	account := new(forgetCount)
	srv.spotifyAccount = account

	list := "spotify:playlist:37i9dQZF1DXcBWIGoYBM5M"

	err := spk.Select(context.Background(), "SPOTIFY", "", list, "Road trip", "", "")
	if err != nil {
		t.Fatal(err)
	}

	spk.ConfirmPlaying(spk.BeginBuffering("SPOTIFY"))

	rec := radioDo(t, srv.Handler(), http.MethodPost, "/api/spotify/disconnect", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("disconnect = %d %s", rec.Code, rec.Body)
	}

	if account.n != 1 {
		t.Errorf("Forget called %d times, want 1", account.n)
	}

	if src := spk.StatusSnapshot().Source; src != "STANDBY" {
		t.Errorf("source = %s after the disconnect, want STANDBY", src)
	}
}

// A disconnect, or any late stop of a source that no longer owns the amp, leaves what
// plays alone and off the recent list: it is still playing.
func TestSpotifyDisconnectLeavesTheRadioAlone(t *testing.T) {
	t.Parallel()

	srv, spk, _ := radioServer(t)
	srv.spotifyAccount = new(forgetCount)

	playStation(t, spk)

	rec := radioDo(t, srv.Handler(), http.MethodPost, "/api/spotify/disconnect", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("disconnect = %d %s", rec.Code, rec.Body)
	}

	if src := spk.StatusSnapshot().Source; src != "TUNEIN" {
		t.Errorf("source = %s after the disconnect, want TUNEIN", src)
	}

	if got := srv.recentStore.All(); len(got) != 0 {
		t.Errorf("recent = %+v while Radio 1 still plays, want nothing", got)
	}
}
