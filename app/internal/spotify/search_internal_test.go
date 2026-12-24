// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package spotify

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"
)

const (
	daftPunk  = "spotify:artist:4tZwfgrHOc3mvqYlEYSvVi"
	discovery = "spotify:album:2noRn2Aes5aoNVsU6iWThc"
	mix       = "37i9dQZF1DX4UtSsGT1Sbe"
)

// num and str write one protobuf field, a number or a string (or a message inside it).
func num(field, value uint64) string {
	return string(binary.AppendUvarint(binary.AppendUvarint(nil, field<<3), value))
}

func str(field uint64, parts ...string) string {
	body := strings.Join(parts, "")

	return string(binary.AppendUvarint(binary.AppendUvarint(nil, field<<3|2), uint64(len(body)))) + body
}

func entity(uri, name string, rest ...string) string {
	return str(1, str(1, uri), str(2, name), strings.Join(rest, ""))
}

// answers gives each kind of search its own answer.
func answers(byKind map[string]string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(byKind[searched(r.URL.Query().Get("path")).Get("entity_types")]))
	}
}

// searched is the query of a search path.
func searched(path string) url.Values {
	_, query, _ := strings.Cut(path, "?")

	values, err := url.ParseQuery(query)
	if err != nil {
		return nil
	}

	return values
}

func refuse(kind string) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusBadGateway)
		_, _ = w.Write([]byte(`{"error":"search_failed","kind":"` + kind + `","message":"Response status code"}`))
	}
}

func searchCtl(search http.HandlerFunc) *fakeCtl {
	ctl := newCtl("connected", "listener", nil)
	ctl.search = search

	return ctl
}

func TestSearchNormalizes(t *testing.T) {
	t.Parallel()

	track := entity("spotify:track:"+trackB62, "One More Time", str(3, "spotify:image:"+cover),
		str(5, str(3, str(1, discovery), str(2, "Discovery")), str(4, str(1, daftPunk), str(2, "Daft Punk")),
			str(18, num(1, 320), num(2, 357_000_000))))
	ctl := searchCtl(answers(map[string]string{
		// A field of each wire type nobody knows yet, a repeat and another kind are skipped.
		"track": num(9, 1) + string([]byte{10<<3 | 1, 0, 0, 0, 0, 0, 0, 0, 0, 10<<3 | 5, 0, 0, 0, 0}) +
			track + track + entity("spotify:episode:"+trackB62, "a podcast") + entity("spotify:track:"+trackB62, ""),
		"artist": entity(daftPunk, "Daft Punk", str(3, "https://evil.example/x.jpg")),
		"album": entity(discovery, "Discovery", str(6, str(1, "Daft Punk"), num(2, 1), num(3, 2001))) +
			entity("spotify:album:"+trackB62, "Read aloud", str(6, num(2, 5))),
		"playlist": entity("spotify:user:spotify:playlist:"+mix, "Mix", str(3, "spotify:mosaic:a:b"),
			str(7, num(3, 50), str(5, "Spotify"))),
	}))

	res, err := newTest(t, ctl).Search(t.Context(), "  daft punk ")
	if err != nil {
		t.Fatal(err)
	}

	got, err := json.Marshal(res)
	if err != nil {
		t.Fatal(err)
	}

	want := `{"tracks":[{"uri":"spotify:track:` + trackB62 + `","name":"One More Time",` +
		`"artists":[{"uri":"` + daftPunk + `","name":"Daft Punk"}],` +
		`"album":{"uri":"` + discovery + `","name":"Discovery"},` +
		`"artwork":"/api/spotify/images/` + cover + `","durationMs":320357}],` +
		`"artists":[{"uri":"` + daftPunk + `","name":"Daft Punk"}],` +
		`"albums":[{"uri":"` + discovery + `","name":"Discovery",` +
		`"artists":[{"uri":"","name":"Daft Punk"}],"releaseDate":"2001"}],` +
		`"playlists":[{"uri":"spotify:playlist:` + mix + `","name":"Mix","owner":"Spotify","total":50}],` +
		`"shows":[],"episodes":[]}`
	if string(got) != want {
		t.Fatalf("got\n%s\nwant\n%s", got, want)
	}
}

func TestSearchAsksForEachKindOnce(t *testing.T) {
	t.Parallel()

	ctl := searchCtl(answers(nil))

	res, err := newTest(t, ctl).Search(t.Context(), "a+b & c/d?")
	if err != nil {
		t.Fatal(err)
	}

	if len(res.Tracks)+len(res.Artists)+len(res.Albums)+len(res.Playlists)+len(res.Shows)+len(res.Episodes) != 0 ||
		res.Tracks == nil || res.Episodes == nil {
		t.Fatalf("an empty answer is no results: %+v", res)
	}

	uuid := regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$`)
	kinds := make([]string, 0, len(ctl.calls))

	for _, call := range ctl.calls {
		asked := searched(call)
		kinds = append(kinds, asked.Get("entity_types"))

		if !strings.HasPrefix(call, "/searchview/v3/search?") || strings.Contains(call, "+") ||
			asked.Get("query") != "a+b & c/d?" || asked.Get("limit") != "10" ||
			asked.Get("timestamp") == "" || !uuid.MatchString(asked.Get("request_id")) {
			t.Errorf("asked %s", call)
		}
	}

	slices.Sort(kinds)

	if !slices.Equal(kinds, []string{"album", "artist", "audio_episode", "playlist", "show", "track"}) {
		t.Fatalf("kinds = %v", kinds)
	}
}

func TestSearchKeepsTheKindsThatAnswer(t *testing.T) {
	t.Parallel()

	client := newTest(t, searchCtl(func(w http.ResponseWriter, r *http.Request) {
		if searched(r.URL.Query().Get("path")).Get("entity_types") != "artist" {
			refuse("Unavailable")(w, r)

			return
		}

		_, _ = w.Write([]byte(entity(daftPunk, "Daft Punk")))
	}))

	res, err := client.Search(t.Context(), "daft punk")
	if err != nil || len(res.Artists) != 1 || len(res.Tracks) != 0 {
		t.Fatalf("got %+v, %v", res, err)
	}
}

func TestSearchWaitsWhenOneKindIsLimited(t *testing.T) {
	t.Parallel()

	client := newTest(t, searchCtl(func(w http.ResponseWriter, r *http.Request) {
		if searched(r.URL.Query().Get("path")).Get("entity_types") == "track" {
			refuse("ResourceExhausted")(w, r)

			return
		}

		_, _ = w.Write([]byte(entity(daftPunk, "Daft Punk")))
	}))

	res, err := client.Search(t.Context(), "daft punk")
	if err != nil || len(res.Artists) != 1 {
		t.Fatalf("got %+v, %v", res, err)
	}

	left := time.Until(time.Unix(0, client.searchAfter.Load()))
	if left < searchPauseLimited-5*time.Second {
		t.Errorf("paused for %v, want %v", left, searchPauseLimited)
	}
}

func TestSearchUnavailable(t *testing.T) {
	t.Parallel()

	garbage := func(body string) http.HandlerFunc {
		return func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(body)) }
	}
	for name, test := range map[string]struct {
		search http.HandlerFunc
		pause  time.Duration
	}{
		"refused":                {refuse("PermissionDenied"), searchPause},
		"bad request":            {refuse("InvalidArgument"), searchPause},
		"too many":               {refuse("ResourceExhausted"), searchPauseLimited},
		"receiver without it":    {nil, searchPause},
		"another format":         {garbage(`{"results":[]}`), searchPause},
		"cut off":                {garbage(entity(daftPunk, "Daft Punk")[:20]), searchPause},
		"a length past the end":  {garbage("\x0a" + strings.Repeat("\xff", 9) + "\x01"), searchPause},
		"a number without end":   {garbage(strings.Repeat("\xff", 12)), searchPause},
		"a field with no number": {garbage("\x00\x01"), searchPause},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			ctl := searchCtl(test.search)
			client := newTest(t, ctl)

			_, err := client.Search(t.Context(), "secret words")
			if !errors.Is(err, ErrSearchUnavailable) || strings.Contains(err.Error(), "secret") {
				t.Fatalf("err = %v", err)
			}

			left := time.Until(time.Unix(0, client.searchAfter.Load()))
			if left > test.pause || left < test.pause-5*time.Second {
				t.Errorf("paused for %v, want %v", left, test.pause)
			}
			// The next one is not sent, so typing on does not repeat a refusal.
			sent := len(ctl.calls)

			_, err = client.Search(t.Context(), "secret words again")
			if !errors.Is(err, ErrSearchUnavailable) || len(ctl.calls) != sent {
				t.Fatalf("err = %v after %d calls, now %d", err, sent, len(ctl.calls))
			}

			client.searchAfter.Store(time.Now().UnixNano())

			_, _ = client.Search(t.Context(), "later")
			if len(ctl.calls) == sent {
				t.Error("no search after the pause")
			}
		})
	}
}

func TestSearchThatTheBrowserLeftDoesNotPause(t *testing.T) {
	t.Parallel()

	ctx, cancel := context.WithCancel(t.Context())
	client := newTest(t, searchCtl(func(w http.ResponseWriter, r *http.Request) {
		cancel()
		refuse("Unavailable")(w, r)
	}))

	_, err := client.Search(ctx, "daft punk")
	if err == nil || client.searchAfter.Load() != 0 {
		t.Fatalf("err = %v, pause until %d", err, client.searchAfter.Load())
	}
}

func TestSearchRefusesAQueryItCannotSend(t *testing.T) {
	t.Parallel()

	ctl := searchCtl(answers(nil))
	client := newTest(t, ctl)

	for _, query := range []string{"", "  ", strings.Repeat("a", maxQuery+1)} {
		_, err := client.Search(t.Context(), query)
		if !errors.Is(err, ErrInvalid) {
			t.Errorf("%d characters: %v", len(query), err)
		}
	}

	if len(ctl.calls) != 0 {
		t.Fatalf("asked %v", ctl.calls)
	}
}
