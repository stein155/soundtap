// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package web

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"testing"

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
		spotify.ErrNotAuthenticated:                 "spotify_not_authenticated",
		spotify.ErrNotConnected:                     "spotify_not_connected",
		spotify.ErrUnavailable:                      "spotify_content_unavailable",
		fmt.Errorf("%w: boom", spotify.ErrPlayback): "spotify_playback_failed",
		errSpotifyCatalogue:                         "spotify_playback_failed",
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

func TestSpotifyRoutesWithoutReceiver(t *testing.T) {
	t.Parallel()

	s := testServer()
	s.log = quiet()
	mux := &routeMux{ServeMux: http.NewServeMux(), patterns: nil}
	s.spotifyRoutes(mux)

	for _, path := range []string{
		"/api/spotify/play", "/api/spotify/pause", "/api/spotify/next", "/api/spotify/seek", "/api/spotify/shuffle",
	} {
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequestWithContext(t.Context(), http.MethodPost, path, strings.NewReader("{}")))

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

// The routes Soloist cannot serve stay for 1.0.0 clients and answer as documented.
func TestSpotifyDeprecatedRoutesAnswerAsDocumented(t *testing.T) {
	t.Parallel()

	s := testServer()
	s.log = quiet()
	mux := &routeMux{ServeMux: http.NewServeMux(), patterns: nil}
	s.spotifyRoutes(mux)

	for _, route := range []struct{ method, path, want string }{
		{http.MethodGet, "/api/spotify/search?q=x", `"spotify_search_unavailable"`},
		{http.MethodGet, "/api/spotify/albums/2noRn2Aes5aoNVsU6iWThc", `"spotify_browse_unavailable"`},
		{http.MethodGet, "/api/spotify/me/shows", `"spotify_browse_unavailable"`},
		{http.MethodPost, "/api/spotify/liked", `"spotify_browse_unavailable"`},
		{http.MethodPost, "/api/spotify/repeat", `"spotify_browse_unavailable"`},
	} {
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequestWithContext(t.Context(), route.method, route.path, strings.NewReader("{}")))

		if w.Code != http.StatusServiceUnavailable || !strings.Contains(w.Body.String(), route.want) {
			t.Errorf("%s %s: %d %s", route.method, route.path, w.Code, w.Body)
		}
	}

	w := httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/api/spotify/liked", http.NoBody))

	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"available":false`) {
		t.Errorf("liked: %d %s", w.Code, w.Body)
	}
}
