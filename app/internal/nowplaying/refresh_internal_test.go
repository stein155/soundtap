// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package nowplaying

import (
	"io"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/stein155/soundtap/app/internal/tunein"
)

// stationWeb answers TuneIn, a station's stream and the cover search, and counts the
// lookups a refresh makes.
type stationWeb struct {
	mu                  sync.Mutex
	title               string // the stream's ICY title line, "" for a stream without one
	song, artist        string // what TuneIn's Describe names
	searchFails         bool   // the cover search answers 503
	describes, searches int
}

func (w *stationWeb) RoundTrip(r *http.Request) (*http.Response, error) {
	w.mu.Lock()
	defer w.mu.Unlock()

	resp := &http.Response{StatusCode: http.StatusOK, Header: http.Header{}, Request: r}
	body := ""

	switch {
	case strings.HasSuffix(r.URL.Path, "/Tune.ashx"):
		body = "https://edge.example/station\n"
	case strings.HasSuffix(r.URL.Path, "/Describe.ashx"):
		w.describes++
		body = `{"body":[{"current_song":"` + w.song + `","current_artist":"` + w.artist + `"}]}`
	case r.URL.Host == "itunes.apple.com" && w.searchFails:
		w.searches++
		resp.StatusCode = http.StatusServiceUnavailable
	case r.URL.Host == "itunes.apple.com":
		w.searches++
		body = `{"results":[{"artworkUrl100":"https://img.example/` +
			strconv.Itoa(w.searches) + `/100x100bb.jpg"}]}`
	case r.URL.Host == "edge.example" && w.title != "":
		meta := "StreamTitle='" + w.title + "';"
		units := (len(meta) + 15) / 16
		padding := strings.Repeat("\x00", units*16-len(meta))

		body = string(make([]byte, 16)) + string([]byte{byte(units)}) + meta + padding

		resp.Header.Set("Icy-Metaint", "16")
	case r.URL.Host == "edge.example":
	default:
		resp.StatusCode = http.StatusNotFound
	}

	resp.Body = io.NopCloser(strings.NewReader(body))

	return resp, nil
}

func (w *stationWeb) set(title, song, artist string) {
	w.mu.Lock()
	w.title, w.song, w.artist = title, song, artist
	w.mu.Unlock()
}

func (w *stationWeb) failSearch(fails bool) {
	w.mu.Lock()
	w.searchFails = fails
	w.mu.Unlock()
}

func (w *stationWeb) counts() (int, int) {
	w.mu.Lock()
	defer w.mu.Unlock()

	return w.describes, w.searches
}

func stationEnricher(web *stationWeb) *Enricher {
	enricher := New(nil, tunein.New().WithTransport(web))
	enricher.stream = &http.Client{Transport: web}
	enricher.proxy = &http.Client{Transport: web}

	return enricher
}

// wantLookups fails the test unless TuneIn and the cover search were asked this often.
func wantLookups(t *testing.T, web *stationWeb, when string, describes, searches int) {
	t.Helper()

	if gotDescribes, gotSearches := web.counts(); gotDescribes != describes || gotSearches != searches {
		t.Fatalf("%s: %d Describe, %d searches; want %d and %d", when, gotDescribes, gotSearches, describes, searches)
	}
}

// A refresh that finds the stream's title line unchanged asks neither TuneIn nor the cover
// search again: on a group's leader each of them took a TLS set-up's CPU from the stream to
// the other speakers, every 48 s. The song, its order and its cover stay as found; a new
// title line looks both up again.
func TestRefreshLooksUpOnlyANewTitle(t *testing.T) {
	t.Parallel()

	web := &stationWeb{}
	web.set("Just The Way You Are - BRUNO MARS", "Just the Way You Are", "Bruno Mars")
	enricher := stationEnricher(web)

	enricher.refresh("s1")
	enricher.refresh("s1")
	wantLookups(t, web, "same title twice", 1, 1)

	ent := enricher.cache["s1"]
	if ent.artist != "Bruno Mars" || ent.song != "Just The Way You Are" ||
		ent.art != "https://img.example/1/600x600bb.jpg" {
		t.Fatalf("kept entry = %q / %q / %q", ent.artist, ent.song, ent.art)
	}

	web.set("Zara Larsson - Lush Life", "Lush Life", "Zara Larsson")
	enricher.refresh("s1")
	wantLookups(t, web, "new title", 2, 2)

	ent = enricher.cache["s1"]
	if ent.artist != "Zara Larsson" || ent.song != "Lush Life" ||
		ent.art != "https://img.example/2/600x600bb.jpg" {
		t.Fatalf("new entry = %q / %q / %q", ent.artist, ent.song, ent.art)
	}
}

// TuneIn still on the song before when the stream's title changed: the next refresh asks
// again and takes TuneIn's order and spelling, then the title's lookups stand.
func TestRefreshRetriesATuneInStillOnTheSongBefore(t *testing.T) {
	t.Parallel()

	web := &stationWeb{}
	web.set("Blue Moon - ZARA LARSSON", "Lush Life", "Zara Larsson")
	enricher := stationEnricher(web)

	enricher.refresh("s3")

	if ent := enricher.cache["s3"]; ent.artist != "ZARA LARSSON" || ent.settled {
		t.Fatalf("first entry = %q, settled %v; want the stream's own, not settled", ent.artist, ent.settled)
	}

	web.set("Blue Moon - ZARA LARSSON", "Blue Moon", "Zara Larsson")
	enricher.refresh("s3")
	enricher.refresh("s3")
	wantLookups(t, web, "retry", 2, 2)

	if ent := enricher.cache["s3"]; ent.artist != "Zara Larsson" || ent.song != "Blue Moon" {
		t.Fatalf("after the retry = %q / %q, want Zara Larsson / Blue Moon", ent.artist, ent.song)
	}
}

// A cover search that failed is tried once more at the next refresh, not for the whole song.
func TestRefreshRetriesAFailedCoverSearchOnce(t *testing.T) {
	t.Parallel()

	web := &stationWeb{}
	web.set("Zara Larsson - Lush Life", "Lush Life", "Zara Larsson")
	web.failSearch(true)
	enricher := stationEnricher(web)

	for range 3 {
		enricher.refresh("s4")
	}

	wantLookups(t, web, "failing search", 2, 2)

	web.failSearch(false)
	web.set("Zara Larsson - Blue Moon", "Blue Moon", "Zara Larsson")
	enricher.refresh("s4")

	if ent := enricher.cache["s4"]; ent.art != "https://img.example/3/600x600bb.jpg" {
		t.Fatalf("next song's cover = %q", ent.art)
	}
}

// A stream without a title line still asks TuneIn every refresh, the only source of its
// song, but looks for a cover only when TuneIn names another song.
func TestRefreshWithoutStreamTitleSearchesCoverOncePerSong(t *testing.T) {
	t.Parallel()

	web := &stationWeb{}
	web.set("", "Lush Life", "Zara Larsson")
	enricher := stationEnricher(web)

	enricher.refresh("s2")
	enricher.refresh("s2")
	wantLookups(t, web, "same song twice", 2, 1)

	if ent := enricher.cache["s2"]; ent.song != "Lush Life" || ent.art != "https://img.example/1/600x600bb.jpg" {
		t.Fatalf("entry = %q / %q", ent.song, ent.art)
	}

	web.set("", "Blue Moon", "Zara Larsson")
	enricher.refresh("s2")
	wantLookups(t, web, "new song", 3, 2)
}
