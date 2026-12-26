// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package podcasts

import (
	"encoding/json"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

// allocated is how many bytes run asks the heap for, the least of three runs: another
// goroutine's work does not count against it.
func allocated(run func()) uint64 {
	const runs = 3

	least := ^uint64(0)

	for range runs {
		var before, after runtime.MemStats

		runtime.ReadMemStats(&before)
		run()
		runtime.ReadMemStats(&after)

		least = min(least, after.TotalAlloc-before.TotalAlloc)
	}

	return least
}

// checkFeedText holds one text of a feed to what a list shows.
func checkFeedText(t *testing.T, what, text string) {
	t.Helper()

	if !utf8.ValidString(text) || utf8.RuneCountInString(text) > maxText {
		t.Fatalf("%s %q is not a text of at most %d characters", what, text, maxText)
	}
}

// FuzzParseFeed is whatever a podcast's address answers with. What comes out is what the
// page lists and a speaker plays: a bounded number of episodes, each with an address a
// speaker fetches from, texts a list can show and a length that is not negative. Reading it
// takes memory by the size of the answer, not by what it claims to hold. `go test` runs the
// seeds; `go test -fuzz=FuzzParseFeed ./internal/podcasts` searches further.
func FuzzParseFeed(f *testing.F) {
	whole := feedHead + item(3) + item(2) + item(1) + "</channel></rss>"
	for _, seed := range []string{
		whole,
		feedHead + item(1) + item(2) + item(3),
		strings.Replace(whole, "UTF-8", "ISO-8859-1", 1),
		strings.Replace(whole, "22:05", "1000000:00:00", 1),
		strings.Replace(whole, `type="audio/mpeg"`, `type="video/mp4"`, 1),
		feedHead + `<item><title>A &amp; B<br>C</title><itunes:image href="http://127.0.0.1/x.png"/>` +
			`<enclosure url="https://media.example.org/a.mp3"/><guid>` +
			strings.Repeat("g", maxID+1) + `</guid></item>`,
		feedHead + "<!DOCTYPE x [<!ENTITY a 'b'>]><item><title>&a;&nbsp;&#x41;</title>",
		feedHead + strings.Repeat("<a>", maxDepth+1),
		feedHead + strings.Replace(item(1), "id-1", "id-2", 1) + item(2) + item(2),
		"<html><body>no feed</body></html>",
		"\xff\xfe<rss>",
		"",
	} {
		f.Add([]byte(seed))
	}

	f.Fuzz(func(t *testing.T, data []byte) {
		var (
			feed Feed
			err  error
		)

		// The decoder copies each token; a feed of nothing but markup costs the most.
		const perByte, floor = 400, 4 << 20

		used := allocated(func() { feed, err = parseFeed(strings.NewReader(string(data))) })
		if limit := uint64(floor + perByte*len(data)); used > limit {
			t.Fatalf("reading %d bytes allocated %d, over %d", len(data), used, limit)
		}

		if err != nil {
			if len(feed.Episodes) != 0 || feed.Name != "" {
				t.Fatalf("a feed came with the error %v: %+v", err, feed)
			}

			return
		}

		if len(feed.Episodes) == 0 || len(feed.Episodes) > maxEpisodes {
			t.Fatalf("%d episodes", len(feed.Episodes))
		}

		checkFeedText(t, "show", feed.Name)

		if feed.Art != "" && CheckURL(feed.Art) != nil {
			t.Fatalf("show picture %q", feed.Art)
		}

		ids := map[string]bool{}

		for index := range feed.Episodes {
			episode := &feed.Episodes[index]
			checkFeedText(t, "title", episode.Title)

			if ids[episode.ID] {
				t.Fatalf("two episodes with id %q", episode.ID)
			}

			ids[episode.ID] = true

			if episode.ID == "" || len(episode.ID) > maxID || !utf8.ValidString(episode.ID) {
				t.Fatalf("episode id %q", episode.ID)
			}

			if CheckURL(episode.URL) != nil || (episode.Art != "" && CheckURL(episode.Art) != nil) {
				t.Fatalf("episode at %q with picture %q", episode.URL, episode.Art)
			}

			if episode.DurationMs < 0 {
				t.Fatalf("episode of %d ms", episode.DurationMs)
			}
		}

		_, err = json.Marshal(feed)
		if err != nil {
			t.Fatalf("the feed does not encode: %v", err)
		}
	})
}

// FuzzParsePick is the location a preset, an alarm or a backup names a podcast by: one that
// is taken says the same thing when written down again, and names a feed a speaker fetches.
func FuzzParsePick(f *testing.F) {
	for _, seed := range []string{
		"new:https://feeds.example.org/show.xml",
		"resume:http://feeds.example.org/a?b=c:d",
		"latest:https://[2001:db8::1]/feed",
		"latest:http://127.0.0.1/feed",
		"new:file:///etc/passwd",
		"new:https://" + strings.Repeat("a", maxFeedURL),
		"newest:https://feeds.example.org/",
		":",
		"",
	} {
		f.Add(seed)
	}

	f.Fuzz(func(t *testing.T, location string) {
		pick, err := ParsePick(location)
		if err != nil {
			return
		}

		if pick.Location() != location || CheckFeed(pick.Feed) != nil || len(pick.Feed) > maxFeedURL {
			t.Fatalf("%q read as %+v", location, pick)
		}
	})
}

// FuzzMergeState is what another speaker of the household, or a backup, says about the
// podcasts. A state that passes Check merges into a store within its limits, stays one that
// passes Check, and merging it a second time changes nothing.
func FuzzMergeState(f *testing.F) {
	f.Add([]byte(`{"shows":[{"feed":"https://feeds.example.org/a","name":"A","updated":5},` +
		`{"feed":"https://feeds.example.org/b","name":"B","gone":true,"updated":7}],` +
		`"progress":[{"feed":"https://feeds.example.org/a","id":"1","positionMs":1000,"updated":6},` +
		`{"feed":"https://feeds.example.org/a","id":"2","done":true,"updated":9223372036854775807}]}`))
	f.Add([]byte(`{"shows":[{"feed":"https://feeds.example.org/a","name":"A","updated":5},` +
		`{"feed":"https://feeds.example.org/a","name":"Z","updated":5}]}`))
	f.Add([]byte(`{"shows":null,"progress":[{"feed":"http://10.0.0.1/a","id":"x","updated":-1}]}`))
	f.Add([]byte(`{}`))

	f.Fuzz(func(t *testing.T, data []byte) {
		var theirs State

		err := json.Unmarshal(data, &theirs)
		if err != nil || theirs.Check() != nil {
			return
		}

		store := Open(filepath.Join(t.TempDir(), "podcasts.json"))
		store.now = func() time.Time { return time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC) }
		store.synced = func() bool { return true }

		t.Cleanup(func() { _ = store.Close() })

		_, err = store.Merge(theirs, map[string]bool{})
		if err != nil {
			t.Fatalf("merge: %v", err)
		}

		held := store.State()

		err = held.Check()
		if err != nil {
			t.Fatalf("a state that passed came out as one that does not (%v): %+v", err, held)
		}

		again, err := store.Merge(theirs, map[string]bool{})
		if err != nil || again {
			t.Fatalf("the same state merged twice: changed %v, %v", again, err)
		}
	})
}
