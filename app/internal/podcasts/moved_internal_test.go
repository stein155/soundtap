// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package podcasts

import (
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
)

const feedNew = "https://new.example.org/a.xml"

// movedService is a service whose feeds answer from bodies, by address; one not there is away.
func movedService(t *testing.T, bodies map[string]string) (*Service, *fakeSpeaker) {
	t.Helper()

	empty := ""
	made, speaker, _ := service(t, &empty)
	made.client = &http.Client{Transport: roundTrip(func(req *http.Request) (*http.Response, error) {
		body, found := bodies[req.URL.String()]
		if !found {
			return nil, errOffline
		}

		return &http.Response{
			StatusCode: http.StatusOK, Header: http.Header{}, Request: req,
			Body: io.NopCloser(strings.NewReader(body)),
		}, nil
	})}

	return made, speaker
}

// movedHead is the head of a feed that says the show is at feedNew now.
func movedHead() string {
	return strings.Replace(feedHead, "<title>Broncode</title>",
		"<title>Broncode</title><itunes:new-feed-url>"+feedNew+"</itunes:new-feed-url>", 1)
}

// A show whose feed says it moved goes on at the new address once that answers with a feed:
// followed there, with the places and heard markers of its episodes, and a preset, an alarm
// or a scene that names the old address starts it from the new one.
func TestAShowFollowsItsNewFeed(t *testing.T) {
	t.Parallel()

	made, speaker := movedService(t, map[string]string{
		feedA: movedHead() + item(2) + item(1), feedNew: feedHead + item(3) + item(2) + item(1),
	})

	must(t, made.Follow(Show{Feed: feedA, Name: "Broncode"}))
	must(t, made.store.Heard(&Progress{Feed: feedA, ID: "id-2", Done: true}))
	must(t, made.store.Heard(&Progress{
		Feed: feedA, ID: "id-1", URL: "https://media.example.org/1.mp3", PositionMs: 60000, DurationMs: 1325000,
	}))

	speaker.hooks.Ask(1, "resume:"+feedA)

	if speaker.started == nil || speaker.started.Feed != feedNew || speaker.started.Episode != "id-1" ||
		speaker.started.Start != time.Minute {
		t.Fatalf("started %+v", speaker.started)
	}

	state := made.State()
	if len(state.Shows) != 1 || state.Shows[0].Feed != feedNew || state.Shows[0].Name != "Broncode" {
		t.Errorf("shows %+v", state.Shows)
	}

	for _, at := range state.Progress {
		if at.Feed != feedNew {
			t.Errorf("kept at the old address: %+v", at)
		}
	}

	speaker.hooks.Ask(2, "new:"+feedA)

	if speaker.started.Feed != feedNew || speaker.started.Episode != "id-3" {
		t.Errorf("new: %+v", speaker.started)
	}

	// Unfollowed from a page that still has the old address.
	must(t, made.Unfollow(feedA))

	if shows := made.State().Shows; len(shows) != 0 {
		t.Errorf("still followed: %+v", shows)
	}
}

// A new address that does not answer with a feed, one the feed gives for itself, or one whose
// feed says it moved back changes nothing.
func TestAShowStaysWhenItsNewFeedFails(t *testing.T) {
	t.Parallel()

	for name, bodies := range map[string]map[string]string{
		"away":    {feedA: movedHead() + item(1)},
		"no feed": {feedA: movedHead() + item(1), feedNew: "<html>moved</html>"},
		"itself":  {feedA: strings.ReplaceAll(movedHead(), feedNew, feedA) + item(1)},
		"back": {
			feedA:   movedHead() + item(1),
			feedNew: strings.ReplaceAll(movedHead(), feedNew, feedA) + item(1),
		},
	} {
		made, _ := movedService(t, bodies)
		must(t, made.Follow(Show{Feed: feedA, Name: "Broncode"}))

		_, err := made.Feed(t.Context(), feedA)
		must(t, err)

		if shows := made.State().Shows; len(shows) != 1 || shows[0].Feed != feedA {
			t.Errorf("%s: %+v", name, shows)
		}
	}
}

// Another speaker that hears of the move takes its own places along, as does a place left at
// the old address after it, and the move settles alike on both.
func TestAMoveReachesTheOtherSpeakers(t *testing.T) {
	t.Parallel()

	now := christmas()
	moved, kitchen := storeAt(t, &now), storeAt(t, &now)
	must(t, moved.Follow(Show{Feed: feedA, Name: "Broncode"}))
	merge(t, kitchen, moved)

	now = now.Add(time.Minute)

	must(t, kitchen.Heard(&Progress{Feed: feedA, ID: "id-1", URL: "https://media.example.org/1.mp3", PositionMs: 9000}))

	now = now.Add(time.Minute)

	changed, err := moved.Move(feedA, feedNew, "Broncode")
	if err != nil || !changed {
		t.Fatalf("move: %v %v", changed, err)
	}

	merge(t, kitchen, moved)
	merge(t, moved, kitchen)

	now = now.Add(time.Minute)

	must(t, kitchen.Heard(&Progress{Feed: feedA, ID: "id-2", URL: "https://media.example.org/2.mp3", PositionMs: 5000}))

	for name, store := range map[string]*Store{"moved": moved, "kitchen": kitchen} {
		if name == "moved" {
			merge(t, moved, kitchen)
		}

		state := store.State()
		if len(state.Progress) == 0 && name == "kitchen" {
			t.Errorf("%s: no places", name)
		}

		for _, at := range state.Progress {
			if at.Feed != feedNew {
				t.Errorf("%s: kept at the old address: %+v", name, at)
			}
		}

		if store.MovedTo(feedA) != feedNew {
			t.Errorf("%s: moved to %q", name, store.MovedTo(feedA))
		}
	}

	if merge(t, kitchen, moved) || merge(t, moved, kitchen) {
		t.Error("the move does not settle")
	}
}

func TestParseFeedReadsWhereTheShowMoved(t *testing.T) {
	t.Parallel()

	feed, err := parseFeed(strings.NewReader(movedHead() + item(1)))
	if err != nil || feed.Moved != feedNew {
		t.Errorf("moved %q, %v", feed.Moved, err)
	}
}
