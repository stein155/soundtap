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
// does not say who it is, as Acast does with 403 for Go's default User-Agent. HEAD is answered
// with what the host makes of it, never with the file. GET on /hop/n redirects to the next
// hop, the last one to the file under a signed address as long as the hosts make them.
func podcastHost(t *testing.T, hops int, head func(http.ResponseWriter), query string) *httptest.Server {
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
			head(w)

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
			http.Redirect(w, r, "/file.mp3?"+query, http.StatusFound)
		}
	}))
}

// The owner's show on Acast did not play: the host answered the speaker's question where the
// episode is with 403, because the question came with Go's default User-Agent. The other
// hosts measured answer any client, over up to six hops and with a signed address of up to
// 2282 characters, and some answer HEAD with something else than the file.
func TestPodcastFileIsFoundOnTheBigHosts(t *testing.T) {
	t.Parallel()

	lie := func(w http.ResponseWriter) {
		w.Header().Set("Content-Type", "text/plain")
		_, _ = w.Write([]byte("ok"))
	}
	refuse := func(w http.ResponseWriter) { w.WriteHeader(http.StatusMethodNotAllowed) }
	signed := "aid=6b22df39de80d89d56694804&chid=6114541c545d640012cfb625&ci=" + strings.Repeat("Zk9-_", 130) +
		"&pf=rss&range=bytes%3D0-&sv=sphinx%401.279.0&uid=0a1b2c&Expires=1798150000&Signature=" +
		strings.Repeat("a~B", 60) + "__"

	hosts := []struct {
		name  string
		hops  int
		head  func(http.ResponseWriter)
		query string
	}{
		{"one hop to a signed file, HEAD lies", 0, lie, signed},
		{"six hops of download counters, HEAD refused", 5, refuse, signed},
		{"very long signed address", 2, refuse, strings.Repeat(signed+"&", 4) + "z=1"},
		{"no query", 1, lie, ""},
	}
	for _, host := range hosts {
		t.Run(host.name, func(t *testing.T) {
			t.Parallel()

			srv := podcastHost(t, host.hops, host.head, host.query)
			defer srv.Close()

			got, err := podcastFile(t.Context(), srv.Client(), srv.URL+"/hop/0")
			if err != nil {
				t.Fatalf("podcastFile: %v", err)
			}

			if want := srv.URL + "/file.mp3?" + host.query; got != want {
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
