// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package player

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"github.com/stein155/soundtap/app/internal/safehttp"
)

// podcastHost stands in for the hosts podcast companies run. Every hop refuses a client that
// does not say who it is, as Acast does with 403 for Go's default User-Agent. GET on /hop/n
// redirects to the next hop, the last one to file. HEAD gets two bytes of text and no
// redirect, so a lookup by HEAD would end at the first hop.
func podcastHost(t *testing.T, hops int, file string) *httptest.Server {
	t.Helper()

	codes := []int{
		http.StatusFound, http.StatusMovedPermanently, http.StatusTemporaryRedirect,
		http.StatusPermanentRedirect, http.StatusSeeOther,
	}

	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		agent := r.UserAgent()
		if agent == "" || strings.HasPrefix(agent, "Go-http-client") {
			http.Error(w, "{}", http.StatusForbidden)

			return
		}

		if r.Method == http.MethodHead {
			w.Header().Set("Content-Type", "text/plain")
			_, _ = w.Write([]byte("ok"))

			return
		}

		hop, err := strconv.Atoi(strings.TrimPrefix(r.URL.Path, "/hop/"))

		switch {
		case err != nil:
			w.Header().Set("Content-Type", "audio/mpeg")
			_, _ = w.Write([]byte("ID3"))
		case hop < hops:
			http.Redirect(w, r, "/hop/"+strconv.Itoa(hop+1), codes[hop%len(codes)])
		default:
			http.Redirect(w, r, file, http.StatusFound)
		}
	}))
}

// A show on Acast did not play: the host answered the speaker's question where the episode
// is with 403, because the question came with Go's default User-Agent. The file must be found
// through a chain of download counters too, and its signed address come back whole.
func TestPodcastFileIsFoundOnTheBigHosts(t *testing.T) {
	t.Parallel()

	signed := "/file.mp3?aid=6b22df39de80d89d56694804&chid=6114541c545d640012cfb625&ci=" +
		strings.Repeat("Zk9-_", 130) + "&pf=rss&range=bytes%3D0-&sv=sphinx%401.279.0&uid=0a1b2c" +
		"&Expires=1798150000&Signature=" + strings.Repeat("a~B", 60) + "__"

	hosts := []struct {
		name string
		hops int
		file string
	}{
		{"one hop to a signed file", 0, signed},
		{"six hops of download counters", 5, signed},
		{"very long signed address", 2, signed + strings.Repeat("&sig="+signed[10:], 3)},
		{"no query", 1, "/file.mp3"},
	}
	for _, host := range hosts {
		t.Run(host.name, func(t *testing.T) {
			t.Parallel()

			srv := podcastHost(t, host.hops, host.file)
			defer srv.Close()

			got, err := podcastFile(t.Context(), srv.Client(), srv.URL+"/hop/0")
			if err != nil {
				t.Fatalf("podcastFile: %v", err)
			}

			if want := srv.URL + host.file; got != want {
				t.Fatalf("file = %q (%d characters),\nwant   %q (%d)", got, len(got), want, len(want))
			}
		})
	}
}

// A host that refuses the episode stays an error with its status, never a file for ffmpeg.
func TestPodcastFileRefusedByTheHostIsAnError(t *testing.T) {
	t.Parallel()

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/gone" {
			http.NotFound(w, r)

			return
		}

		http.Redirect(w, r, "/gone", http.StatusFound)
	}))
	defer srv.Close()

	got, err := podcastFile(t.Context(), srv.Client(), srv.URL+"/episode.mp3")

	status, ok := errors.AsType[safehttp.HTTPStatusError](err)
	if !ok || status.Status != http.StatusNotFound || got != "" {
		t.Fatalf("podcastFile = %q, %v, want no file and status 404", got, err)
	}
}
