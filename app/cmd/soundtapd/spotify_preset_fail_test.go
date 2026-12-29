// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package main

import (
	"log/slog"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stein155/soundtap/app/internal/speaker"
	"github.com/stein155/soundtap/app/internal/speakerstate"
	"github.com/stein155/soundtap/app/internal/spotify"
)

// A Spotify preset that cannot start, because no account is signed in or Spotify refuses
// what it holds, shows as failed and keeps the speaker on. It went to standby without a
// word, and standby dismissed a ringing alarm before its fallback tone: an alarm on such a
// preset woke nobody.
func TestASpotifyPresetThatCannotStartFailsWithoutStandby(t *testing.T) {
	t.Parallel()

	for _, test := range []struct {
		name, status, body, reason string
	}{
		{"no account", "503", `{"error":"not_connected","state":"unpaired"}`, spotifyNotSignedIn},
		{"sign in again", "503", `{"error":"not_connected","state":"auth_required"}`, spotifyNotSignedIn},
		{"not available", "502", `{"error":"command_failed","kind":"NotFound","message":"gone"}`, spotifyDidNotStart},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			ctl := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				code := map[string]int{"503": http.StatusServiceUnavailable, "502": http.StatusBadGateway}[test.status]
				w.WriteHeader(code)
				_, _ = w.Write([]byte(test.body))
			}))
			t.Cleanup(ctl.Close)

			spk := speakerstate.New()

			var standby atomic.Int32

			spk.OnStandby(func() { standby.Add(1) })

			const uri = "spotify:playlist:37i9dQZF1DXcBWIGoYBM5M"

			must(t, spk.StorePreset(t.Context(), 1, sourceSpotify, "uri", uri, "Mix", ""))
			wireSpotifyPresets(t.Context(), spk, &spotify.Client{Ctl: ctl.URL, HTTP: ctl.Client()},
				newPresetLoad(nil), slog.New(slog.DiscardHandler))

			spk.ApplyKey("PRESET_1")

			np := waitFailed(t, spk)
			if np.Source != sourceSpotify || np.Location != uri || np.FailReason != test.reason {
				t.Errorf("now playing %s %q failed %v %q, want SPOTIFY %q failed %q",
					np.Source, np.Location, np.Failed, np.FailReason, uri, test.reason)
			}

			if n := standby.Load(); n != 0 {
				t.Errorf("the failed preset went to standby %d times", n)
			}
		})
	}
}

// waitFailed waits for now playing to say failed, and returns it.
func waitFailed(t *testing.T, spk *speakerstate.Speaker) *speaker.NowPlaying {
	t.Helper()

	deadline := time.Now().Add(5 * time.Second)

	for {
		np, err := spk.NowPlaying(t.Context())
		must(t, err)

		if np.Failed || time.Now().After(deadline) {
			return np
		}

		time.Sleep(10 * time.Millisecond)
	}
}

// A load librespot stops again after its one retry has failed: the stop shows the preset
// as failed instead of releasing it to standby, and so does a repeated stop; the load stays
// pending, so a late start after the user moved on is refused. Any other stop releases.
func TestSpotifyStopAfterTheRetryFailsThePreset(t *testing.T) {
	t.Parallel()

	loads := newPresetLoad(nil)

	var retried, failed atomic.Int32

	stop := spotifyStop(loads, func() { retried.Add(1) }, func() { failed.Add(1) })

	if !stop(sourceAirPlay) || !stop(sourceSpotify) {
		t.Fatal("a stop with no preset loading was not released")
	}

	loads.start()

	if stop(sourceSpotify) {
		t.Fatal("the first early stop was released")
	}

	if stop(sourceSpotify) {
		t.Fatal("the stop after the retry was released")
	}

	waitFor(t, "the retry and the failure", func() bool { return retried.Load() == 1 && failed.Load() == 1 })

	if stop(sourceSpotify) {
		t.Fatal("a repeated stop of the failed load was released")
	}

	// The user moves on: a late start of the failed load must not take the amp back.
	loads.leave()

	if ok, _ := loads.claim(true); ok {
		t.Fatal("the failed load, left, claimed the amp")
	}

	loads.start()
	loads.claim(true)

	if !stop(sourceSpotify) {
		t.Fatal("the stop of a preset that played was not released")
	}
}

// What the app plays on Spotify is checked as a preset is: librespot's /load only queues it,
// and the app's play answered ok while nothing played for 80 s (Zolder, 0.1.0-alpha.54,
// 2026-12-27). The speaker shows it loading, a stop before it starts loads it once more,
// and a second stop shows it did not start.
func TestAppSpotifyPlayIsCheckedAsAPresetIs(t *testing.T) {
	t.Parallel()

	var loads atomic.Int32

	ctl := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/load" {
			loads.Add(1)
		}

		_, _ = w.Write([]byte(`{"status":"ok"}`))
	}))
	t.Cleanup(ctl.Close)

	spk := speakerstate.New()
	presets := newPresetLoad(nil)
	wired := wireSpotifyPresets(t.Context(), spk, &spotify.Client{Ctl: ctl.URL, HTTP: ctl.Client()},
		presets, slog.New(slog.DiscardHandler))
	stop := spotifyStop(presets, wired.retry, wired.fail)

	const list = "spotify:playlist:37i9dQZF1DXcBWIGoYBM5M"

	item := speaker.Item{Source: sourceSpotify, Location: list, Name: "Mix"}
	must(t, wired.play(t.Context(), "spotify:track:4uLU6hMCjMI75M1A2tKUQC", list, &item))

	now, err := spk.NowPlaying(t.Context())
	if err != nil || now.Source != sourceSpotify || now.Location != list {
		t.Fatalf("after play the speaker shows %+v, %v; want SPOTIFY %q loading", now, err, list)
	}

	if stop(sourceSpotify) {
		t.Fatal("librespot's stop before the start released the source")
	}

	waitFor(t, "the load sent once more", func() bool { return loads.Load() == 2 })

	if stop(sourceSpotify) {
		t.Fatal("the stop after the retry released the source")
	}

	now = waitFailed(t, spk)
	if now.Source != sourceSpotify || now.Location != list || now.FailReason != spotifyDidNotStart {
		t.Errorf("now playing %s %q failed %v %q, want SPOTIFY %q failed %q",
			now.Source, now.Location, now.Failed, now.FailReason, list, spotifyDidNotStart)
	}
}
