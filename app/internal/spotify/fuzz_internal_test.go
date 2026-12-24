// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package spotify

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"
)

// FuzzReadHits feeds the reader of Spotify's search answers anything at all.
func FuzzReadHits(f *testing.F) {
	f.Add([]byte(entity(daftPunk, "Daft Punk")))
	f.Add([]byte(entity(discovery, "Discovery", str(6, num(3, 2001)))))
	f.Fuzz(func(t *testing.T, body []byte) {
		hits, err := readHits(body, kindArtist)
		if err == nil && len(hits) > searchLimit {
			t.Fatalf("%d hits", len(hits))
		}
	})
}

// podcastSeeds are answers a session got from Spotify (testdata/README.md).
func podcastSeeds(f *testing.F) [][]byte {
	f.Helper()

	names := []string{"show.pb", "episode.pb", "followed-shows.pb", "search-show.pb", "search-episode.pb"}
	seeds := make([][]byte, 0, len(names)+1)

	for _, name := range names {
		data, err := os.ReadFile(filepath.Join("testdata", name))
		if err != nil {
			f.Fatal(err)
		}

		seeds = append(seeds, data)
	}

	return append(seeds, []byte{})
}

// FuzzReadPodcasts feeds the readers of Spotify's show, episode and followed-shows answers
// anything at all. What they take is what the page shows and the speaker starts: ids and
// URIs of Spotify's own form, texts in UTF-8, a picture the speaker itself serves and a
// length within a day.
func FuzzReadPodcasts(f *testing.F) {
	for _, seed := range podcastSeeds(f) {
		f.Add(seed)
	}

	f.Fuzz(func(t *testing.T, body []byte) {
		meta, err := readShow(body)
		if err == nil {
			checkPodcastRef(t, kindShow, meta.show.URI, meta.show.Name, meta.show.Artwork)

			if meta.show.Total != len(meta.episodes) || len(meta.episodes) > len(body)/gidBytes {
				t.Fatalf("%d episodes, total %d, from %d bytes", len(meta.episodes), meta.show.Total, len(body))
			}

			for _, id := range meta.episodes {
				if !ValidID(id) {
					t.Fatalf("episode id %q", id)
				}
			}
		}

		episode, err := readEpisode(body)
		if err == nil {
			checkPodcastRef(t, kindEpisode, episode.URI, episode.Name, episode.Artwork)

			long := episode.DurationMs < 0 || episode.DurationMs > maxTrackSeconds*msPerSecond
			if long || len(episode.ReleaseDate) > len("2006-01-02") {
				t.Fatalf("episode of %d ms released %q", episode.DurationMs, episode.ReleaseDate)
			}

			if episode.Show != nil {
				checkPodcastRef(t, kindShow, episode.Show.URI, episode.Show.Name, "")
			}
		}

		shows, next, err := readShowsPage(body)
		if err == nil {
			if !utf8.ValidString(next) || len(shows) > len(body) {
				t.Fatalf("%d shows and next page %q from %d bytes", len(shows), next, len(body))
			}

			for _, show := range shows {
				if !ValidID(show.id) {
					t.Fatalf("followed show id %q", show.id)
				}
			}
		}
	})
}

// checkPodcastRef holds a show or an episode to Spotify's own form.
func checkPodcastRef(t *testing.T, kind, uri, name, artwork string) {
	t.Helper()

	if _, ok := uriID(uri, kind); !ok || !utf8.ValidString(name) {
		t.Fatalf("%s %q named %q", kind, uri, name)
	}

	if artwork != "" && !strings.HasPrefix(artwork, "/api/spotify/images/") {
		t.Fatalf("%s picture %q", kind, artwork)
	}
}
