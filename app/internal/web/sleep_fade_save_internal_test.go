// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package web

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/stein155/soundtap/app/internal/settings"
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

// Between the fade being taken at standby and its level being given back, a save still keeps
// the level from before the fade; once it is back, nothing of the fade is kept.
func TestSleepFadeSavesTheLevelFromBeforeUntilItIsBack(t *testing.T) {
	t.Parallel()

	srv, spk, _ := radioServer(t)
	srv.sleepUnit, srv.sleepFadeLen = 3*time.Second, 2500*time.Millisecond

	playStation(t, spk)
	setVolume(t, spk, 30)
	radioDo(t, srv.Handler(), http.MethodPost, "/api/sleep", `{"minutes":1}`)

	eventually(t, "faded", func() bool {
		v := volumeOf(context.Background(), spk)

		return v > 0 && v < 25
	})

	taken := srv.takeSleepFade()
	if v, got := volumeOf(context.Background(), spk), srv.VolumeToSave(volumeOf(context.Background(), spk)); got != 30 {
		t.Fatalf("taken at about %d: save %d, want 30", v, got)
	}

	srv.giveSleepFade(taken)

	if v := volumeOf(context.Background(), spk); v != 30 {
		t.Fatalf("volume %d after giving it back, want 30", v)
	}

	if srv.sleepSaved.Load() != nil {
		t.Fatal("the fade is still kept for saving after its level is back")
	}
}

// A follower faded by its leader keeps the level from before the fade for its next start: the
// leader sends it with each step, and any other volume request ends it.
func TestSleepFadeFollowerSavesItsLevelFromBefore(t *testing.T) {
	t.Parallel()

	srv, spk, _ := radioServer(t)
	handler := srv.Handler()

	playStation(t, spk)

	rec := radioDo(t, handler, http.MethodPost, "/api/volume", `{"volume":12}`,
		volumeSyncHeader, "1", sleepFromHeader, "40")
	if rec.Code != http.StatusOK {
		t.Fatalf("fade step = %d %s", rec.Code, rec.Body)
	}

	if got := srv.VolumeToSave(12); got != 40 {
		t.Fatalf("faded to 12 by the leader: save %d, want the 40 from before", got)
	}

	// The step is the fade's, which the ST20's panel shows no volume screen for.
	if got := spk.StatusSnapshot().VolumeOrigin; got != "sleep" {
		t.Fatalf("the fade step's origin is %q", got)
	}

	radioDo(t, handler, http.MethodPost, "/api/volume", `{"volume":20}`)

	if got := srv.VolumeToSave(12); got != 12 {
		t.Fatalf("after a volume set by hand: save %d for 12, want 12", got)
	}

	if got := spk.StatusSnapshot().VolumeOrigin; got != "web" {
		t.Fatalf("a volume set by hand comes from %q", got)
	}
}

// The leader's fade step tells the follower its level from before the fade.
func TestSleepFadeStepSendsTheFollowersLevelFromBefore(t *testing.T) {
	t.Parallel()

	srv := groupServer(t, settings.Multiroom{DissolveGroups: false, SyncVolume: false}).srv

	var (
		mu   sync.Mutex
		from string
	)

	follower := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			mu.Lock()
			from = r.Header.Get(sleepFromHeader)
			mu.Unlock()
		}

		writeJSON(w, http.StatusOK, map[string]int{"volume": 50})
	}))
	t.Cleanup(follower.Close)

	peer := &fadedLevel{from: 50, at: 50, tried: 50}
	if !srv.stepPeerFade(context.Background(), follower.URL, peer, 40) {
		t.Fatal("the follower left the fade")
	}

	mu.Lock()
	defer mu.Unlock()

	if from != "50" {
		t.Fatalf("%s = %q, want 50", sleepFromHeader, from)
	}
}

// Giving a follower its level back is a step of the fade too: the follower's ST20 panel shows
// no volume screen for it.
func TestSleepFadeGivesTheFollowerItsLevelBackAsAFadeStep(t *testing.T) {
	t.Parallel()

	srv := groupServer(t, settings.Multiroom{DissolveGroups: false, SyncVolume: false}).srv

	var (
		mu   sync.Mutex
		from string
	)

	follower := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			mu.Lock()
			from = r.Header.Get(sleepFromHeader)
			mu.Unlock()
		}

		writeJSON(w, http.StatusOK, map[string]int{"volume": 12})
	}))
	t.Cleanup(follower.Close)

	srv.restorePeer(context.Background(), follower.URL, &fadedLevel{from: 50, at: 12, tried: 12})

	mu.Lock()
	defer mu.Unlock()

	if from != "50" {
		t.Fatalf("given back with %s = %q, want 50", sleepFromHeader, from)
	}
}
