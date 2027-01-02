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
	describes, searches int
}

func (w *stationWeb) set(title, song, artist string) {
	w.mu.Lock()
	w.title, w.song, w.artist = title, song, artist
	w.mu.Unlock()
}

func (w *stationWeb) counts() (int, int) {
	w.mu.Lock()
	defer w.mu.Unlock()

	return w.describes, w.searches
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
	case r.URL.Host == "itunes.apple.com":
		w.searches++
		body = `{"results":[{"artworkUrl100":"https://img.example/` +
			strconv.Itoa(w.searches) + `/100x100bb.jpg"}]}`
	case r.URL.Host == "edge.example" && w.title != "":
		meta := "StreamTitle='" + w.title + "';"
		units := (len(meta) + 15) / 16
		resp.Header.Set("Icy-Metaint", "16")
		body = string(make([]byte, 16)) + string([]byte{byte(units)}) + meta + strings.Repeat("\x00", units*16-len(meta))
	case r.URL.Host == "edge.example":
	default:
		resp.StatusCode = http.StatusNotFound
	}

	resp.Body = io.NopCloser(strings.NewReader(body))

	return resp, nil
}

func stationEnricher(web *stationWeb) *Enricher {
	enricher := New(nil, tunein.New().WithTransport(web))
	enricher.stream = &http.Client{Transport: web}
	enricher.proxy = &http.Client{Transport: web}

	return enricher
}

// A refresh that finds the stream's title line unchanged asks neither TuneIn nor the cover
// search again: on a group's leader each of them took a TLS set-up's CPU from the stream to
// the other speakers, every 47 s. The song, its order and its cover stay as found; a new
// title line looks both up again.
func TestRefreshLooksUpOnlyANewTitle(t *testing.T) {
	t.Parallel()

	web := &stationWeb{}
	web.set("Just The Way You Are - BRUNO MARS", "Just the Way You Are", "Bruno Mars")
	enricher := stationEnricher(web)

	enricher.refresh("s1")
	enricher.refresh("s1")

	if describes, searches := web.counts(); describes != 1 || searches != 1 {
		t.Fatalf("same title twice: %d Describe, %d searches; want 1 and 1", describes, searches)
	}

	ent := enricher.cache["s1"]
	if ent.artist != "Bruno Mars" || ent.song != "Just The Way You Are" ||
		ent.art != "https://img.example/1/600x600bb.jpg" {
		t.Fatalf("kept entry = %q / %q / %q", ent.artist, ent.song, ent.art)
	}

	web.set("Zara Larsson - Lush Life", "Lush Life", "Zara Larsson")
	enricher.refresh("s1")

	if describes, searches := web.counts(); describes != 2 || searches != 2 {
		t.Fatalf("new title: %d Describe, %d searches; want 2 and 2", describes, searches)
	}

	ent = enricher.cache["s1"]
	if ent.artist != "Zara Larsson" || ent.song != "Lush Life" ||
		ent.art != "https://img.example/2/600x600bb.jpg" {
		t.Fatalf("new entry = %q / %q / %q", ent.artist, ent.song, ent.art)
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

	if describes, searches := web.counts(); describes != 2 || searches != 1 {
		t.Fatalf("same song twice: %d Describe, %d searches; want 2 and 1", describes, searches)
	}

	if ent := enricher.cache["s2"]; ent.song != "Lush Life" || ent.art != "https://img.example/1/600x600bb.jpg" {
		t.Fatalf("entry = %q / %q", ent.song, ent.art)
	}

	web.set("", "Blue Moon", "Zara Larsson")
	enricher.refresh("s2")

	if _, searches := web.counts(); searches != 2 {
		t.Fatalf("new song: %d searches, want 2", searches)
	}
}
