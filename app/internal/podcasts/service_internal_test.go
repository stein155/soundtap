// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package podcasts

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// fakeSpeaker records what it is asked to play.
type fakeSpeaker struct {
	hooks   Hooks
	started *Track
	ask     string
	failed  string
	now     Played
	left    []Played
	moved   []time.Duration
}

func (f *fakeSpeaker) SetPodcasts(hooks Hooks) { f.hooks = hooks }

func (f *fakeSpeaker) StartPodcast(_ uint64, track *Track) bool {
	f.started = track

	return true
}

func (f *fakeSpeaker) FailPodcast(_ uint64, reason string) { f.failed = reason }

func (f *fakeSpeaker) PlayPodcast(_ context.Context, track *Track, ask string) error {
	f.started, f.ask = track, ask

	return nil
}

func (f *fakeSpeaker) Podcast() Played { return f.now }

func (f *fakeSpeaker) MovePodcast(track *Track, to time.Duration) {
	if f.now.Track == track && !f.now.Running {
		f.now.Position = to
		f.moved = append(f.moved, to)
	}
}

func (f *fakeSpeaker) TakePodcasts() []Played {
	left := f.left
	f.left = nil

	return left
}

// roundTrip is a feed's server without a network.
type roundTrip func(*http.Request) (*http.Response, error)

func (f roundTrip) RoundTrip(req *http.Request) (*http.Response, error) { return f(req) }

var errOffline = errors.New("offline")

// service is a service whose feeds all answer with body, and how often one was asked for. An
// empty body is a network that is away.
func service(t *testing.T, body *string) (*Service, *fakeSpeaker, *atomic.Int32) {
	t.Helper()

	now := christmas()
	speaker, asked, changes := &fakeSpeaker{}, &atomic.Int32{}, &atomic.Int32{}
	made := New(storeAt(t, &now), speaker, func() { changes.Add(1) }, pinned(nil), slog.New(slog.DiscardHandler))
	made.client = &http.Client{Transport: roundTrip(func(req *http.Request) (*http.Response, error) {
		asked.Add(1)

		if *body == "" {
			return nil, errOffline
		}

		return &http.Response{
			StatusCode: http.StatusOK, Header: http.Header{}, Request: req,
			Body: io.NopCloser(strings.NewReader(*body)),
		}, nil
	})}

	return made, speaker, asked
}

// The speaker's own resume names the episode and where it was: that one starts there, whatever
// a pick of the show would choose and wherever it was last kept. One the feed no longer lists
// is still found while it is unfinished; one nobody knows fails.
func TestResumeStartsTheEpisodeWhereTheSpeakerHadIt(t *testing.T) {
	t.Parallel()

	feed := feedHead + item(3) + item(2) + item(1)
	made, speaker, _ := service(t, &feed)

	must(t, made.store.Heard(&Progress{Feed: feedA, ID: "id-2", PositionMs: 300000, DurationMs: 1800000}))
	must(t, made.store.Heard(&Progress{
		Feed: feedA, ID: "id-0", URL: "https://media.example.org/0.mp3", PositionMs: 60000, DurationMs: 1800000,
	}))

	for episode, from := range map[string]time.Duration{"id-2": 12 * time.Minute, "id-0": 3 * time.Minute} {
		speaker.started = nil
		speaker.hooks.Resume(1, feedA, episode, from)

		if speaker.started == nil || speaker.started.Episode != episode || speaker.started.Start != from ||
			speaker.failed != "" {
			t.Fatalf("%s: started %+v, failed %q", episode, speaker.started, speaker.failed)
		}
	}

	speaker.started = nil
	speaker.hooks.Resume(2, feedA, "id-9", time.Minute)

	if speaker.started != nil || speaker.failed == "" {
		t.Errorf("an episode the show does not have: started %+v, failed %q", speaker.started, speaker.failed)
	}
}

func TestAPresetGoesOnWhereItWasLeft(t *testing.T) {
	t.Parallel()

	feed := feedHead + item(3) + item(2) + item(1)
	made, speaker, asked := service(t, &feed)

	speaker.hooks.Ask(1, "new:"+feedA)

	if speaker.started == nil || speaker.started.Episode != "id-3" || speaker.started.Start != 0 ||
		speaker.started.Show != "Broncode" {
		t.Fatalf("started %+v", speaker.started)
	}

	// Left halfway, and asked for again before the service heard of it.
	speaker.left = []Played{{Track: speaker.started, Position: 7 * time.Minute, Ended: false, Running: false}}
	speaker.hooks.Ask(2, "new:"+feedA)

	if speaker.started.Episode != "id-3" || speaker.started.Start != 7*time.Minute {
		t.Errorf("went on with %+v", speaker.started)
	}

	speaker.left = []Played{{Track: speaker.started, Position: 22 * time.Minute, Ended: true, Running: false}}
	speaker.hooks.Ask(3, "new:"+feedA)

	if speaker.started.Episode != "id-2" {
		t.Errorf("after the newest was heard: %+v", speaker.started)
	}

	speaker.hooks.Ask(4, "latest:"+feedA)

	if speaker.started.Episode != "id-3" || speaker.started.Start != 0 {
		t.Errorf("always the newest: %+v", speaker.started)
	}

	if asked.Load() != 1 {
		t.Errorf("the feed was read %d times", asked.Load())
	}

	if len(made.State().Progress) != 1 {
		t.Errorf("state %+v", made.State())
	}
}

// A file that ends long before its feed's length was heard to its end: the show's next new
// episode starts after it, not the same one again at the place where it stopped. One whose
// connection broke off there goes on from that place.
func TestAnEpisodeThatEndsEarlyCountsAsHeard(t *testing.T) {
	t.Parallel()

	for brokeOff, want := range map[bool]Track{
		false: {Episode: "id-2", Start: 0},
		true:  {Episode: "id-3", Start: 5 * time.Minute},
	} {
		feed := feedHead + item(3) + item(2) + item(1)
		_, speaker, _ := service(t, &feed)

		speaker.hooks.Ask(1, "new:"+feedA)

		// The feed says 22:05; the file ended at five minutes.
		speaker.left = []Played{{
			Track: speaker.started, Position: 5 * time.Minute, Ended: true, BrokeOff: brokeOff, Running: false,
		}}
		speaker.hooks.Ask(2, "new:"+feedA)

		if speaker.started.Episode != want.Episode || speaker.started.Start != want.Start {
			t.Errorf("broke off %v: %+v", brokeOff, speaker.started)
		}
	}
}

// The episode that plays, asked for again, goes on from this moment and not from where it was
// left the time before.
func TestWhatPlaysGoesOnFromWhereItIs(t *testing.T) {
	t.Parallel()

	feed := feedHead + item(3) + item(2)
	made, speaker, _ := service(t, &feed)
	must(t, made.store.Heard(&Progress{Feed: feedA, ID: "id-2", PositionMs: 60000, DurationMs: 1320000}))

	speaker.now = Played{
		Track:    &Track{Feed: feedA, Episode: "id-2", Duration: 22 * time.Minute},
		Position: 9 * time.Minute, Ended: false, Running: true,
	}

	for name, play := range map[string]func() error{
		"its row":  func() error { return made.Play(t.Context(), feedA, "id-2", "") },
		"its show": func() error { return made.Play(t.Context(), feedA, "", PickResume) },
	} {
		must(t, play())

		if speaker.started.Episode != "id-2" || speaker.started.Start != 9*time.Minute {
			t.Errorf("%s: started %+v", name, speaker.started)
		}
	}

	// Another show's place is its own.
	must(t, made.Play(t.Context(), feedB, "id-2", ""))

	if speaker.started.Start != 0 {
		t.Errorf("another show starts at %v", speaker.started.Start)
	}
}

// A shutdown keeps the place in the episode that plays: a restart or a reboot between two
// checkpoints must not set it back by up to checkpointEvery.
func TestAShutdownKeepsThePlaceOfWhatPlays(t *testing.T) {
	t.Parallel()

	feed := feedHead + item(3) + item(2)
	made, speaker, _ := service(t, &feed)
	must(t, made.store.Heard(&Progress{Feed: feedA, ID: "id-2", PositionMs: 60000, DurationMs: 1320000}))

	speaker.now = Played{
		Track:    &Track{Feed: feedA, Episode: "id-2", Duration: 22 * time.Minute},
		Position: 9 * time.Minute, Ended: false, Running: true,
	}
	// One that stopped just before is kept as well.
	speaker.left = []Played{{
		Track:    &Track{Feed: feedB, Episode: "id-3", Duration: 22 * time.Minute},
		Position: 4 * time.Minute, Ended: false, Running: false,
	}}

	made.Save()

	kept := map[string]int64{}
	for _, progress := range made.store.State().Progress {
		kept[progress.Feed+" "+progress.ID] = progress.PositionMs
	}

	if kept[feedA+" id-2"] != (9*time.Minute).Milliseconds() || kept[feedB+" id-3"] != (4*time.Minute).Milliseconds() {
		t.Errorf("kept %v, want id-2 of the first show at 9 min and id-3 of the second at 4 min", kept)
	}
}

func TestAFeedNotReadIsNotTheSpeakersFault(t *testing.T) {
	t.Parallel()

	feed := ""
	made, _, _ := service(t, &feed)

	err := made.Play(t.Context(), feedA, "", PickNew)
	if !errors.Is(err, ErrUnread) || !errors.Is(err, errOffline) {
		t.Errorf("failed with %v", err)
	}
}

// A private feed carries its subscriber's token in its address, in a parameter of any name or
// before the host. The log, which goes into the support bundle, keeps neither.
func TestAPrivateFeedsTokenStaysOutOfTheLog(t *testing.T) {
	t.Parallel()

	feed := ""
	made, _, _ := service(t, &feed)

	var logged bytes.Buffer

	made.log = slog.New(slog.NewTextHandler(&logged, nil))

	for _, address := range []string{
		"https://feeds.example.org/a.xml?private=s3cr3t1",
		"https://member:s3cr3t2@feeds.example.org/b.xml",
	} {
		_ = made.Play(t.Context(), address, "", PickNew)
	}

	for _, token := range []string{"s3cr3t1", "s3cr3t2", "member"} {
		if strings.Contains(logged.String(), token) {
			t.Errorf("log holds %q:\n%s", token, logged.String())
		}
	}

	if !strings.Contains(logged.String(), "feeds.example.org/a.xml") {
		t.Errorf("log lost the feed:\n%s", logged.String())
	}
}

func TestResumeWorksWithoutTheFeed(t *testing.T) {
	t.Parallel()

	feed := ""
	made, speaker, _ := service(t, &feed)
	must(t, made.store.Heard(&Progress{
		Feed: feedA, ID: "9", Title: "Nine", Show: "A", URL: "https://media.example.org/9.mp3", PositionMs: 60000,
	}))

	speaker.hooks.Ask(1, "resume:"+feedA)

	if speaker.started == nil || speaker.started.Episode != "9" || speaker.started.Start != time.Minute {
		t.Errorf("started %+v", speaker.started)
	}

	speaker.hooks.Ask(2, "new:"+feedA)

	if speaker.failed != "cannot connect" {
		t.Errorf("failed with %q", speaker.failed)
	}
}

func TestPlayAnEpisode(t *testing.T) {
	t.Parallel()

	feed := feedHead + item(3) + item(2)
	made, speaker, _ := service(t, &feed)
	must(t, made.Follow(Show{Feed: feedA, Name: "My name for it"}))
	must(t, made.Play(t.Context(), feedA, "id-2", ""))

	if speaker.started.Episode != "id-2" || speaker.ask != "resume:"+feedA || speaker.started.Show != "My name for it" {
		t.Errorf("started %+v, ask %s", speaker.started, speaker.ask)
	}

	err := made.Play(t.Context(), feedA, "gone", "")
	if !errors.Is(err, ErrNoEpisode) {
		t.Errorf("an episode that is not there: %v", err)
	}
}

func TestATapIsNotListening(t *testing.T) {
	t.Parallel()

	feed := feedHead + item(1)
	made, speaker, _ := service(t, &feed)
	track := &Track{Feed: feedA, Episode: "id-1", Duration: time.Hour}

	speaker.left = []Played{{Track: track, Position: 3 * time.Second, Ended: false, Running: false}}

	made.absorb()

	if got := made.State().Progress; len(got) != 0 {
		t.Errorf("kept %+v", got)
	}
}

func TestStateShowsThePlaceOfThisMoment(t *testing.T) {
	t.Parallel()

	feed := ""
	made, speaker, _ := service(t, &feed)
	must(t, made.store.Heard(&Progress{Feed: feedA, ID: "1", PositionMs: 60000}))

	speaker.now = Played{
		Track:    &Track{Feed: feedA, Episode: "1", Duration: time.Hour},
		Position: 2 * time.Minute, Ended: false, Running: true,
	}

	if got := made.State().Progress; len(got) != 1 || got[0].PositionMs != 120000 {
		t.Errorf("progress %+v", got)
	}
}

// The other speakers take State: an episode that plays and is not kept yet comes on top of a
// full list, and the list must still be one a merge takes (Check).
func TestStateOfAFullListWhileANewEpisodePlaysPassesTheCheck(t *testing.T) {
	t.Parallel()

	feed := ""
	made, speaker, _ := service(t, &feed)

	for i := range MaxProgress {
		must(t, made.store.Heard(&Progress{Feed: feedA, ID: fmt.Sprint("old-", i), Done: true}))
	}

	speaker.now = Played{
		Track:    &Track{Feed: feedA, Episode: "new", Duration: time.Hour},
		Position: 2 * time.Minute, Ended: false, Running: true,
	}

	state := made.State()

	err := state.Check()
	if err != nil {
		t.Fatalf("state with %d episodes: %v", len(state.Progress), err)
	}

	if state.Progress[0].ID != "new" {
		t.Errorf("first episode %q, want the one that plays", state.Progress[0].ID)
	}
}

func TestNewsIsTheNewestOfEachShow(t *testing.T) {
	t.Parallel()

	feed := feedHead + item(3) + item(2)
	made, _, _ := service(t, &feed)
	must(t, made.Follow(Show{Feed: feedA, Name: "A"}))
	must(t, made.Follow(Show{Feed: feedB, Name: "B"}))
	must(t, made.Unfollow(feedB))

	news := made.News(t.Context())
	if len(news) != 1 || news[0].Show != "A" || news[0].Episode.ID != "id-3" || news[0].Art == "" {
		t.Errorf("news %+v", news)
	}
}

// A feed that stops answering is shown as it was read last.
func TestFeedStaysWhenItsServerIsAway(t *testing.T) {
	t.Parallel()

	feed := feedHead + item(1)
	made, _, _ := service(t, &feed)

	_, err := made.Feed(t.Context(), feedA)
	must(t, err)

	made.feeds[feedA] = cachedFeed{feed: made.feeds[feedA].feed, at: time.Now().Add(-time.Hour)}
	feed = ""

	got, err := made.Feed(t.Context(), feedA)
	if err != nil || len(got.Episodes) != 1 {
		t.Errorf("%+v %v", got, err)
	}
}

// The real client never reaches the home network, whatever a name resolves to.
func TestFeedsComeFromThePublicInternetOnly(t *testing.T) {
	t.Parallel()

	now := christmas()
	made := New(storeAt(t, &now), nil, func() {}, pinned(nil), slog.New(slog.DiscardHandler))

	for _, address := range []string{"http://127.0.0.1:1/a.xml", "http://localhost:1/a.xml"} {
		_, err := made.Feed(t.Context(), address)
		if err == nil || strings.Contains(err.Error(), "connection refused") {
			t.Errorf("%s: %v", address, err)
		}
	}
}

// An unfollow forgets the feed read for the show too, unless a preset starts it.
func TestUnfollowForgetsTheFeed(t *testing.T) {
	t.Parallel()

	feed := feedHead + item(1)
	made, _, _ := service(t, &feed)
	made.pinned = pinned(map[string]bool{feedB: true})

	for _, address := range []string{feedA, feedB} {
		must(t, made.Follow(Show{Feed: address, Name: "x"}))

		_, err := made.Feed(t.Context(), address)
		must(t, err)
		must(t, made.Unfollow(address))
	}

	if _, kept := made.cached(feedA); kept {
		t.Error("the unfollowed feed is still kept")
	}

	if _, kept := made.cached(feedB); !kept {
		t.Error("the feed of a preset went")
	}
}

func pinned(feeds map[string]bool) func() map[string]bool {
	return func() map[string]bool { return feeds }
}

// An episode paused here goes on where another speaker of the household has since left it, not
// from where it was paused: pressed Play later, it would play that part again, and its stop
// would put the household's place back.
func TestAPausedEpisodeGoesOnWhereAnotherSpeakerLeftIt(t *testing.T) {
	t.Parallel()

	feed := feedHead + item(1)
	made, speaker, _ := service(t, &feed)
	track := &Track{Feed: feedA, Episode: "id-1", URL: "https://media.example.org/1.mp3", Duration: 30 * time.Minute}

	speaker.now = Played{Track: track, Position: 7 * time.Minute}
	speaker.left = []Played{speaker.now}

	made.absorb()

	// The kitchen went on with it for twelve minutes, and stopped.
	kitchen := made.store.State()
	kitchen.Progress[0].PositionMs = (19 * time.Minute).Milliseconds()
	kitchen.Progress[0].Updated += time.Minute.Milliseconds()
	must(t, made.Merge(kitchen))

	if len(speaker.moved) != 1 || speaker.now.Position != 19*time.Minute {
		t.Fatalf("paused at %v, moved %v", speaker.now.Position, speaker.moved)
	}

	// Nothing new: it stays.
	must(t, made.Merge(kitchen))

	// Playing here, it is not moved under the listener.
	speaker.now.Running = true
	kitchen.Progress[0].PositionMs = (25 * time.Minute).Milliseconds()
	kitchen.Progress[0].Updated += time.Minute.Milliseconds()
	must(t, made.Merge(kitchen))

	if len(speaker.moved) != 1 {
		t.Errorf("moved %v", speaker.moved)
	}

	// Paused here later than the place kept, which is not written yet: news of another episode
	// leaves it where it is.
	speaker.now = Played{Track: track, Position: 27 * time.Minute}

	kitchen.Progress = append(kitchen.Progress,
		Progress{Feed: feedA, ID: "id-9", PositionMs: 60000, Updated: kitchen.Progress[0].Updated})
	must(t, made.Merge(kitchen))

	if len(speaker.moved) != 1 || speaker.now.Position != 27*time.Minute {
		t.Errorf("moved back: %v at %v", speaker.moved, speaker.now.Position)
	}
}

// An episode shorter than a tap, such as a trailer, that plays to its end was heard: the next
// press of a preset for the newest new one moves on, and it no longer shows as new. One left
// that soon, cut off, or ended before any of it played, was not.
func TestAVeryShortEpisodeThatEndsWasHeard(t *testing.T) {
	t.Parallel()

	short := strings.Replace(item(2), ">22:05<", ">6<", 1)
	feed := feedHead + short + item(1)
	made, speaker, _ := service(t, &feed)

	speaker.hooks.Ask(1, "new:"+feedA)

	tapped := Played{Track: speaker.started, Position: 4 * time.Second}
	cut := Played{Track: speaker.started, Position: 2 * time.Second, Ended: true, BrokeOff: true}
	silent := Played{Track: speaker.started, Position: 0, Ended: true}
	speaker.left = []Played{tapped, cut, silent}
	speaker.hooks.Ask(2, "new:"+feedA)

	if speaker.started.Episode != "id-2" || speaker.started.Start != 0 || speaker.started.Duration != 6*time.Second {
		t.Fatalf("after a tap: %+v", speaker.started)
	}

	speaker.left = []Played{{Track: speaker.started, Position: 6 * time.Second, Ended: true}}
	speaker.hooks.Ask(3, "new:"+feedA)

	if speaker.started.Episode != "id-1" {
		t.Errorf("after the short one ended: %+v", speaker.started)
	}

	if heard := made.heard(feedA)["id-2"]; !heard.Done {
		t.Errorf("kept %+v", heard)
	}
}

// A played episode tapped by mistake stays played: it does not come back as new, nor does a
// preset for the newest new one start it again from the tap.
func TestATapOnAPlayedEpisodeLeavesItPlayed(t *testing.T) {
	t.Parallel()

	feed := feedHead + item(2) + item(1)
	made, speaker, _ := service(t, &feed)

	speaker.hooks.Ask(1, "new:"+feedA)
	speaker.left = []Played{{Track: speaker.started, Position: 22 * time.Minute, Ended: true}}
	speaker.hooks.Ask(2, "new:"+feedA)

	if speaker.started.Episode != "id-1" {
		t.Fatalf("after the newest was heard: %+v", speaker.started)
	}

	must(t, made.Play(t.Context(), feedA, "id-2", PickResume))

	speaker.left = []Played{{Track: speaker.started, Position: 3 * time.Second}}
	speaker.hooks.Ask(3, "new:"+feedA)

	if speaker.started.Episode != "id-1" || !made.heard(feedA)["id-2"].Done {
		t.Errorf("after a tap on the played one: %+v, kept %+v", speaker.started, made.heard(feedA)["id-2"])
	}
}

// A feed that gives no episode lengths: how far one was heard is not its length. The page
// showed such an episode as nearly done, and gone on with after the feed dropped it, it
// counted as heard once it was left again.
func TestAnEpisodeWithoutALengthKeepsNone(t *testing.T) {
	t.Parallel()

	feed := feedHead + strings.Replace(item(1), "<itunes:duration>22:05</itunes:duration>", "", 1)
	made, speaker, _ := service(t, &feed)

	speaker.hooks.Ask(1, "new:"+feedA)
	speaker.left = []Played{{Track: speaker.started, Position: 7 * time.Minute}}

	made.absorb()

	if kept := made.heard(feedA)["id-1"]; kept.DurationMs != 0 || kept.PositionMs != (7*time.Minute).Milliseconds() {
		t.Errorf("kept %+v", kept)
	}

	// The feed dropped it: it goes on as kept.
	feed = feedHead + item(2)
	made.feeds = map[string]cachedFeed{}

	speaker.hooks.Resume(2, feedA, "id-1", 7*time.Minute)
	speaker.left = []Played{{Track: speaker.started, Position: 9 * time.Minute}}

	made.absorb()

	if kept := made.heard(feedA)["id-1"]; kept.Done || kept.PositionMs != (9*time.Minute).Milliseconds() {
		t.Errorf("after going on: %+v", kept)
	}
}

// A place kept by an earlier version with the place for its length goes on without a length.
func TestAnEpisodeKeptWithItsPlaceForItsLengthHasNone(t *testing.T) {
	t.Parallel()

	feed := feedHead + item(2)
	made, speaker, _ := service(t, &feed)

	must(t, made.store.Heard(&Progress{
		Feed: feedA, ID: "id-1", URL: "https://media.example.org/1.mp3", PositionMs: 420000, DurationMs: 420000,
	}))

	speaker.hooks.Resume(1, feedA, "id-1", 7*time.Minute)

	if speaker.started == nil || speaker.started.Duration != 0 {
		t.Fatalf("started %+v", speaker.started)
	}
}
