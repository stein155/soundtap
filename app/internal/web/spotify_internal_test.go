// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package web

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/stein155/soundtap/app/internal/spotify"
)

// errSpotifyCatalogue is a catalogue failure whose detail must not reach the browser.
var errSpotifyCatalogue = errors.New("catalogue /x: HTTP 500 secret-ish body")

func TestSpotifyImageCacheStaysBounded(t *testing.T) {
	t.Parallel()

	var cache imageCache

	blob := make([]byte, 300<<10)
	for i := range 40 {
		cache.put(imageEntry{id: strconv.Itoa(i), typ: "image/jpeg", data: blob})
	}

	if cache.size > imageCacheBytes {
		t.Fatalf("cache holds %d bytes, limit %d", cache.size, imageCacheBytes)
	}

	if _, ok := cache.get("39"); !ok {
		t.Fatal("newest image evicted")
	}

	if _, ok := cache.get("0"); ok {
		t.Fatal("oldest image kept past the limit")
	}
}

func TestSpotifyErrorCodes(t *testing.T) {
	t.Parallel()

	srv := testServer()
	srv.log = quiet()

	for err, want := range map[error]string{
		spotify.ErrNotAuthenticated: "spotify_not_authenticated",
		spotify.ErrNotConnected:     "spotify_not_connected",
		spotify.ErrUnavailable:      "spotify_content_unavailable",
		fmt.Errorf("%w: %w", spotify.ErrSearchUnavailable, spotify.ErrUnavailable): "spotify_search_unavailable",
		fmt.Errorf("%w: boom", spotify.ErrPlayback):                                "spotify_playback_failed",
		errSpotifyCatalogue: "spotify_playback_failed",
		fmt.Errorf("%w: %w", spotify.ErrCutShort, spotify.ErrNotConnected): "spotify_list_cut_short",
	} {
		rec := httptest.NewRecorder()
		srv.spotifyError(rec, "t", err)

		if !strings.Contains(rec.Body.String(), `"error":"`+want+`"`) {
			t.Errorf("%v -> %s, want %s", err, rec.Body, want)
		}

		if strings.Contains(rec.Body.String(), "boom") || strings.Contains(rec.Body.String(), "secret") {
			t.Errorf("error detail reached the browser: %s", rec.Body)
		}
	}
}

func TestSpotifyTrackFollowsTheHook(t *testing.T) {
	t.Parallel()

	srv, _, _ := radioServer(t)
	post := func(body string) {
		req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/api/nowplaying", strings.NewReader(body))
		req.RemoteAddr = "127.0.0.1:1234"
		srv.setNowPlaying(httptest.NewRecorder(), req)
	}
	post(`{"source":"SPOTIFY","uri":"spotify:track:a"}`)

	if got := srv.spotifyTrack.Load(); got == nil || *got != "spotify:track:a" {
		t.Fatalf("track = %v", got)
	}

	post(`{"source":"AIRPLAY","uri":"spotify:track:b"}`)

	if got := srv.spotifyTrack.Load(); *got != "spotify:track:a" {
		t.Errorf("another source moved the track to %q", *got)
	}
}

func TestSpotifyRoutesWithoutReceiver(t *testing.T) {
	t.Parallel()

	s := testServer()
	s.log = quiet()
	mux := &routeMux{ServeMux: http.NewServeMux(), patterns: nil}
	s.spotifyRoutes(mux)

	for _, path := range []string{
		"/api/spotify/search?q=x", "/api/spotify/albums/2noRn2Aes5aoNVsU6iWThc", "/api/spotify/liked",
		"/api/spotify/shows/2MAi0BvDc6GTFvKFPXnkCL?offset=50", "/api/spotify/episodes/0t3NFoql3jFVlFW5iTWfIN",
		"/api/spotify/me/shows",
	} {
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequestWithContext(t.Context(), http.MethodGet, path, http.NoBody))

		if w.Code != http.StatusServiceUnavailable || !strings.Contains(w.Body.String(), "spotify_not_connected") {
			t.Errorf("%s: %d %s", path, w.Code, w.Body)
		}
	}

	w := httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/api/spotify/status", http.NoBody))

	if !strings.Contains(w.Body.String(), `"state":"unavailable"`) {
		t.Errorf("status: %s", w.Body)
	}
}

// rememberingBackend records what the play handler names on the speaker.
type rememberingBackend struct {
	*countingBackend

	remembered [][3]string
}

func (b *rememberingBackend) RememberSpotify(uri, name, art string) {
	b.remembered = append(b.remembered, [3]string{uri, name, art})
}

// An episode is named on the speaker without a URI, so a held key does not store it, nor
// what played before it; a song keeps its URI.
func TestSpotifyPlayNamesAnEpisodeWithoutURI(t *testing.T) {
	t.Parallel()

	var backend *rememberingBackend

	srv, _, _ := radioServerWith(t, func(sp *countingBackend) Backend {
		backend = &rememberingBackend{countingBackend: sp, remembered: nil}

		return backend
	})
	ctl := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, "{}")
	}))
	t.Cleanup(ctl.Close)

	srv.spotify = spotify.New()
	srv.spotify.Ctl = ctl.URL

	const episode, track = "spotify:episode:0t3NFoql3jFVlFW5iTWfIN", "spotify:track:4Wz1qVlDlRdG4iyDxORgSw"

	for _, uri := range []string{episode, track} {
		body := `{"uri":"` + uri + `","item":{"uri":"` + uri + `","name":"N","art":"a"}}`
		rec := httptest.NewRecorder()
		srv.spotifyPlay(rec, httptest.NewRequestWithContext(
			t.Context(), http.MethodPost, "/api/spotify/play", strings.NewReader(body)))

		if rec.Code != http.StatusOK {
			t.Fatalf("%s: %d %s", uri, rec.Code, rec.Body)
		}
	}

	want := [][3]string{{"", "N", "a"}, {track, "N", "a"}}
	if !slices.Equal(backend.remembered, want) {
		t.Errorf("remembered %v, want %v", backend.remembered, want)
	}
}

// served is what spotifyServe answers and logs for a call that ends as ended says, on a
// request whose context is ctx.
func served(ctx context.Context, t *testing.T, ended func(context.Context) error) (int, string) {
	t.Helper()

	var logged bytes.Buffer

	srv := testServer()
	srv.spotify, srv.log = spotify.New(), slog.New(slog.NewTextHandler(&logged, nil))

	rec := httptest.NewRecorder()
	req := httptest.NewRequestWithContext(ctx, http.MethodGet, "/api/spotify/me/shows", http.NoBody)

	spotifyServe(srv, rec, req, "followed shows", func(ctx context.Context) ([]spotify.Show, error) {
		<-ctx.Done()

		return nil, ended(ctx)
	})

	return rec.Code, logged.String()
}

// Every request of a list that the deadline ends reads as a receiver that is not there. It
// was there and too slow, and the log has to say so.
func TestSpotifyDeadlineOnEveryFetchIsLogged(t *testing.T) {
	t.Parallel()

	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Millisecond)
	defer cancel()

	code, logged := served(ctx, t, func(context.Context) error { return spotify.ErrNotConnected })
	if code != http.StatusServiceUnavailable || strings.Count(logged, "spotify followed shows") != 1 {
		t.Fatalf("code %d, log %q; want 503 and one line", code, logged)
	}
}

// A cut list whose every request died on the deadline is logged once, as the cut list.
func TestSpotifyListCutShortIsLoggedOnce(t *testing.T) {
	t.Parallel()

	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Millisecond)
	defer cancel()

	code, logged := served(ctx, t, func(context.Context) error {
		return fmt.Errorf("%w: %w", spotify.ErrCutShort, spotify.ErrNotConnected)
	})
	if code != http.StatusGatewayTimeout || strings.Count(logged, "spotify followed shows") != 1 {
		t.Fatalf("code %d, log %q; want 504 and one line", code, logged)
	}
}

// A browser that left is no failure of the speaker's.
func TestSpotifyClientThatLeftIsNotLogged(t *testing.T) {
	t.Parallel()

	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	_, logged := served(ctx, t, func(ctx context.Context) error {
		return fmt.Errorf("followed shows: %w", ctx.Err())
	})
	if logged != "" {
		t.Fatalf("log %q; want nothing", logged)
	}
}

// A list cut short has its own answer, also when every request died as a receiver that is
// not there does: the page asks again for this one and not for a session that is away.
func TestSpotifyListCutShortHasItsOwnCode(t *testing.T) {
	t.Parallel()

	for _, err := range []error{
		fmt.Errorf("%w: %w", spotify.ErrCutShort, context.DeadlineExceeded),
		fmt.Errorf("%w: %w", spotify.ErrCutShort, spotify.ErrNotConnected),
	} {
		var logged bytes.Buffer

		srv := testServer()
		srv.log = slog.New(slog.NewTextHandler(&logged, nil))

		rec := httptest.NewRecorder()
		srv.spotifyError(rec, "followed shows", err)

		if rec.Code != http.StatusGatewayTimeout || !strings.Contains(rec.Body.String(), `"spotify_list_cut_short"`) ||
			strings.Count(logged.String(), "spotify followed shows") != 1 {
			t.Errorf("%v: %d %s, log %q", err, rec.Code, rec.Body, logged.String())
		}
	}
}
