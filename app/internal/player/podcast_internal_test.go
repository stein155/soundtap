// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package player

import (
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stein155/soundtap/app/internal/podcasts"
	"github.com/stein155/soundtap/app/internal/safehttp"
	"github.com/stein155/soundtap/app/internal/speakerstate"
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

// An episode of a private feed carries the subscriber's token in its address. An error, which
// the log takes over, names the file without it.
func TestPodcastFileErrorLeavesTheTokenOut(t *testing.T) {
	t.Parallel()

	srv := httptest.NewServer(http.NotFoundHandler())
	defer srv.Close()

	_, refused := podcastFile(t.Context(), srv.Client(), srv.URL+"/episode.mp3?subscriber=s3cr3t1")

	srv.Close()

	_, away := podcastFile(t.Context(), srv.Client(), srv.URL+"/episode.mp3?subscriber=s3cr3t2")

	for _, err := range []error{refused, away} {
		if err == nil || strings.Contains(err.Error(), "s3cr3t") || !strings.Contains(err.Error(), "/episode.mp3") {
			t.Errorf("podcastFile error %v", err)
		}
	}
}

// While an episode plays, the player's lines and ffmpeg's leave its query out: a private
// feed's episode carries the subscriber's token there. A radio stream keeps what is no
// credential, which tells which stream it was.
func TestAnEpisodesQueryStaysOutOfTheLog(t *testing.T) {
	t.Parallel()

	const episode, radio = "https://cdn.example/e.mp3?subscriber=s3cr3t", "https://radio.example/live?type=aac"

	var logged strings.Builder

	podcast := &loop{private: true}
	out := podcast.decoderLog(&logged)
	_, err := io.WriteString(out, "[https @ 0x1] HTTP error 403 Forbidden\nError opening input file "+episode+".\n")

	if err != nil || strings.Contains(podcast.logURL(episode)+logged.String(), "s3cr3t") ||
		!strings.Contains(logged.String(), "https://cdn.example/e.mp3?<redacted>") {
		t.Errorf("logged %q and %q, %v", podcast.logURL(episode), logged.String(), err)
	}

	if got := (&loop{}).logURL(radio); got != radio {
		t.Errorf("radio logged as %q", got)
	}
}

func playEpisode(t *testing.T, speakerState *speakerstate.Speaker, url string) {
	t.Helper()

	err := speakerState.PlayPodcast(t.Context(), &podcasts.Track{
		Feed: "https://feed.example/rss", Episode: "1", URL: url, Title: "Episode", Show: "Show", Art: "",
		Start: 0, Duration: time.Hour,
	}, "")
	if err != nil {
		t.Fatal(err)
	}
}

// A host that refuses the episode says the same at every later question: the speaker asks
// once, shows that the episode has no address and stops asking until it is played again.
func TestRunPlayerRefusedEpisodeIsNotAskedAgain(t *testing.T) {
	t.Parallel()

	var asked atomic.Int32

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		asked.Add(1)
		http.Error(w, "{}", http.StatusForbidden)
	}))
	defer srv.Close()

	cfg := testConfig()
	cfg.episode = srv.Client()
	spawns := fakeDecoder(t, cfg, "sleep 30")
	cfg.resolve = nil // the episode's own lookup, not the stand-in
	speakerState := startPlayerWith(t, nil, cfg)
	playEpisode(t, speakerState, srv.URL+"/episode.mp3")
	waitStatus(t, speakerState, playStopped)
	noSpawn(t, spawns, 5*time.Second) // the first retry came after 2 s

	if got := asked.Load(); got != 1 {
		t.Fatalf("the host was asked %d times, want once", got)
	}

	now, err := speakerState.NowPlaying(t.Context())
	if err != nil || !now.Failed || now.FailReason != reasonNoStream {
		t.Fatalf("now playing %+v, %v, want failed with %q", now, err, reasonNoStream)
	}
}

// An episode that played and dropped, and whose host then refuses it, is shown as failed at
// once: nothing asks again, so "buffering" would stay for good.
func TestRunPlayerEpisodeRefusedAfterADropIsShownAsFailed(t *testing.T) {
	t.Parallel()

	var asked atomic.Int32

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if asked.Add(1) > 1 {
			http.Error(w, "{}", http.StatusGone)

			return
		}

		_, _ = w.Write([]byte("ID3"))
	}))
	defer srv.Close()

	cfg := testConfig()
	cfg.episode = srv.Client()
	spawns := fakeDecoder(t, cfg, "sleep 3; exit 1")
	cfg.resolve = nil // the episode's own lookup, not the stand-in
	speakerState := startPlayerWith(t, nil, cfg)
	playEpisode(t, speakerState, srv.URL+"/episode.mp3")
	nextSpawn(t, spawns, 2*time.Second)
	waitStatus(t, speakerState, playPlaying)
	time.Sleep(6 * time.Second) // the drop, and the retry 2 s after it
	waitStatus(t, speakerState, playStopped)
	noSpawn(t, spawns, 3*time.Second)

	if got := asked.Load(); got != 2 {
		t.Fatalf("the host was asked %d times, want twice", got)
	}
}

// The lookup of an episode's file may take long on a slow line, so it ends when something
// else is selected: the speaker does not sit out the lookup first.
func TestRunPlayerEpisodeLookupEndsWhenSomethingElseIsSelected(t *testing.T) {
	t.Parallel()

	asked, release := make(chan struct{}, 1), make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/next.mp3" {
			_, _ = w.Write([]byte("ID3"))

			return
		}

		asked <- struct{}{}

		select {
		case <-r.Context().Done():
		case <-release:
		}
	}))

	defer srv.Close()
	defer close(release)

	cfg := testConfig()
	cfg.episode = srv.Client()
	spawns := fakeDecoder(t, cfg, "sleep 30")
	cfg.resolve = nil // the episode's own lookup, not the stand-in
	speakerState := startPlayerWith(t, nil, cfg)
	playEpisode(t, speakerState, srv.URL+"/episode.mp3")

	select {
	case <-asked:
	case <-time.After(5 * time.Second):
		t.Fatal("the episode's host was never asked")
	}

	playEpisode(t, speakerState, srv.URL+"/next.mp3")

	if got := nextSpawn(t, spawns, 3*time.Second); got.url != srv.URL+"/next.mp3" {
		t.Fatalf("started %s, want the episode chosen last", got.url)
	}
}
