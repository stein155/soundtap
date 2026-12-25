// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package web

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stein155/soundtap/app/internal/podcasts"
	"github.com/stein155/soundtap/app/internal/web/apierror"
)

const podcastFeed = "https://feeds.example.org/a.xml"

var errPresetsUnreadable = errors.New("presets unreadable")

// podcastSpeaker is a Server with its own podcasts and nothing else.
func podcastSpeaker(t *testing.T) *Server {
	t.Helper()

	srv := testServer()
	srv.log = quiet()
	srv.podcastSync = newPodcastSync()
	srv.podcastSync.settle, srv.podcastSync.look = time.Millisecond, 10*time.Millisecond
	srv.podcasts = newPodcasts(srv, filepath.Join(t.TempDir(), "podcasts.json"))

	return srv
}

// meet makes the speaker behind handler known to srv.
func meet(t *testing.T, srv *Server, handler http.Handler) {
	t.Helper()

	backend := httptest.NewServer(handler)
	t.Cleanup(backend.Close)

	host, port, _ := strings.Cut(strings.TrimPrefix(backend.URL, "http://"), ":")
	srv.SetDevice(Device{
		ID: "bedroom", IP: host, Port: atoiPort(t, port), Name: "", Model: "", Firmware: "",
		Departure: false, Capabilities: nil,
	})

	srv.devices.mu.Lock()
	defer srv.devices.mu.Unlock()

	srv.devices.by["bedroom"].verified = backend.URL
}

func run(t *testing.T, srv *Server) {
	t.Helper()

	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})

	go func() {
		defer close(done)

		srv.syncPodcasts(ctx)
	}()

	t.Cleanup(func() {
		cancel()
		<-done
	})
}

func inTheEnd(t *testing.T, what string, met func() bool) {
	t.Helper()

	for range 500 {
		if met() {
			return
		}

		time.Sleep(10 * time.Millisecond)
	}

	t.Fatal("never: " + what)
}

func follow(t *testing.T, srv *Server, feed string) {
	t.Helper()

	err := srv.podcasts.Follow(podcasts.Show{Feed: feed, Name: "x", Art: "", Gone: false, Updated: 0})
	if err != nil {
		t.Fatal(err)
	}
}

// Two speakers that each followed a show before they met know both, and a later change on
// one reaches the other.
func TestSpeakersShareTheirPodcasts(t *testing.T) {
	t.Parallel()

	kitchen, bedroom := podcastSpeaker(t), podcastSpeaker(t)
	follow(t, kitchen, podcastFeed)
	follow(t, bedroom, "https://feeds.example.org/b.xml")

	mux := http.NewServeMux()
	mux.HandleFunc("POST "+podcastMergePath, bedroom.mergePodcasts)
	meet(t, kitchen, mux)
	run(t, kitchen)

	same := func(shows int) func() bool {
		return func() bool {
			ours, theirs := kitchen.podcasts.Store().State(), bedroom.podcasts.Store().State()

			return len(kitchen.podcasts.State().Shows) == shows && reflect.DeepEqual(ours, theirs)
		}
	}
	inTheEnd(t, "both know both", same(2))

	err := kitchen.podcasts.Unfollow(podcastFeed)
	if err != nil {
		t.Fatal(err)
	}

	inTheEnd(t, "both dropped it", same(1))
}

// A speaker with a build from before podcasts is asked once, not at every look.
func TestAnOlderSpeakerIsLeftAlone(t *testing.T) {
	t.Parallel()

	var asked atomic.Int32

	kitchen := podcastSpeaker(t)
	meet(t, kitchen, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		asked.Add(1)
		http.NotFound(w, nil)
	}))
	run(t, kitchen)
	inTheEnd(t, "asked", func() bool { return asked.Load() == 1 })
	time.Sleep(100 * time.Millisecond)

	if got := asked.Load(); got != 1 {
		t.Errorf("asked %d times", got)
	}
}

// What another speaker answers is held to the same rules as what it sends.
func TestAPeersAnswerIsChecked(t *testing.T) {
	t.Parallel()

	kitchen := podcastSpeaker(t)
	meet(t, kitchen, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"shows":[{"feed":"http://192.168.1.1/","name":"x","updated":1}]}`))
	}))

	err := kitchen.tradePodcasts(t.Context(), kitchen.peerAddresses(1)["bedroom"])
	if err == nil || len(kitchen.podcasts.State().Shows) != 0 {
		t.Errorf("taken in: %v, %+v", err, kitchen.podcasts.State())
	}
}

// A skip of a podcast answers for itself: the key's own queue would lose the error.
func TestSkippingAPodcastAnswersWithHowItWent(t *testing.T) {
	t.Parallel()

	srv, spk, _ := radioServer(t)
	skip := func(ctx context.Context, key string) int {
		req := httptest.NewRequestWithContext(ctx, http.MethodPost, "/api/key", strings.NewReader(`{"key":"`+key+`"}`))
		rec := httptest.NewRecorder()
		srv.postKey(rec, req)

		return rec.Code
	}

	err := spk.PlayPodcast(t.Context(), &podcasts.Track{
		Feed: podcastFeed, Episode: "1", URL: "https://media.example.org/1.mp3", Title: "One", Show: "A",
		Art: "", Start: time.Minute, Duration: time.Hour,
	}, "resume:"+podcastFeed)
	if err != nil {
		t.Fatal(err)
	}

	for _, step := range []struct {
		key  string
		want time.Duration
	}{{"NEXT_TRACK", 90 * time.Second}, {"PREV_TRACK", 75 * time.Second}} {
		if code := skip(t.Context(), step.key); code != http.StatusOK || spk.StartAt() != step.want {
			t.Errorf("%s: %d, at %v", step.key, code, spk.StartAt())
		}
	}

	gone, cancel := context.WithCancel(t.Context())
	cancel()

	if code := skip(gone, "NEXT_TRACK"); code == http.StatusOK {
		t.Error("a skip that failed was answered with OK")
	}
}

// A podcast's server that is away is not the speaker refusing.
func TestPodcastFailures(t *testing.T) {
	t.Parallel()

	srv := podcastSpeaker(t)

	for _, failure := range []struct {
		err  error
		want int
		code apierror.Code
	}{
		{podcasts.ErrNoEpisode, http.StatusNotFound, apierror.NotFound},
		{podcasts.ErrUnread, http.StatusBadGateway, apierror.FeedFailed},
		{context.Canceled, http.StatusInternalServerError, apierror.Internal},
	} {
		rec := httptest.NewRecorder()
		srv.podcastFailed(rec, "play failed", failure.err)

		if rec.Code != failure.want || !strings.Contains(rec.Body.String(), `"`+string(failure.code)+`"`) {
			t.Errorf("%v answers %d %s", failure.err, rec.Code, rec.Body)
		}
	}
}

// The shows on a preset keep what was heard of them when unfollowed; a radio preset is no show.
func TestPresetsPinTheirShows(t *testing.T) {
	t.Parallel()

	srv, spk, _ := radioServer(t)
	ctx := t.Context()

	presets := map[int][2]string{1: {podcasts.Source, "new:" + podcastFeed}, 2: {"TUNEIN", "/v1/playback/station/s1"}}
	for slot, item := range presets {
		err := spk.StorePreset(ctx, slot, item[0], "", item[1], "x", "")
		if err != nil {
			t.Fatal(err)
		}
	}

	if got := srv.pinnedPodcasts(); !reflect.DeepEqual(got, map[string]bool{podcastFeed: true}) {
		t.Errorf("pinned %v", got)
	}

	srv.presetsLoadErr = func() error { return errPresetsUnreadable }
	if got := srv.pinnedPodcasts(); got != nil {
		t.Errorf("with unreadable presets %v, want nil: nothing is forgotten", got)
	}

	if got := podcastSpeaker(t).pinnedPodcasts(); got != nil {
		t.Errorf("without a speaker %v, want nil: nothing is forgotten", got)
	}
}
