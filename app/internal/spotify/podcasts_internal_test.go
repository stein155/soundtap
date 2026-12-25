// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package spotify

import (
	"context"
	"encoding/hex"
	"errors"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

// The fixtures in testdata/ are answers a Wireless Link's session got from Spotify on
// 2026-12-24 (testdata/README.md): a public show and its newest episode over the session's
// channel, a search for shows and one for episodes, and a page of followed shows.
const (
	lexShow     = "2MAi0BvDc6GTFvKFPXnkCL"
	lexShowHex  = "5b76230d4f8546c1ba93fb470055978b"
	lexEpisode  = "0t3NFoql3jFVlFW5iTWfIN"
	lexEpHex    = "0f66a93428255ab5b94b19ef157648b5"
	lexEpisodes = 508
	// The show's default-size cover (600 px), not its first (128 px).
	lexCover = "/api/spotify/images/ab67656300005f1f563ebb538d297875b10114b7"
)

func fixture(t *testing.T, name string) string {
	t.Helper()

	data, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatal(err)
	}

	return string(data)
}

func podcastCtl(t *testing.T) *fakeCtl {
	t.Helper()

	ctl := newCtl("connected", "listener", nil)
	ctl.mercury = map[string]string{
		"hm://metadata/4/show/" + lexShowHex:  fixture(t, "show.pb"),
		"hm://metadata/4/episode/" + lexEpHex: fixture(t, "episode.pb"),
	}

	return ctl
}

func TestIDsOfTheFixtures(t *testing.T) {
	t.Parallel()

	if hexID(lexShow) != lexShowHex || hexID(lexEpisode) != lexEpHex {
		t.Fatal(hexID(lexShow), hexID(lexEpisode))
	}
}

func TestShowFromTheSession(t *testing.T) {
	t.Parallel()

	show, next, err := newTest(t, podcastCtl(t)).Show(t.Context(), lexShow, 0)
	if err != nil {
		t.Fatal(err)
	}

	if show.URI != "spotify:show:"+lexShow || show.Name != "Lex Fridman Podcast" || show.Publisher != "Lex Fridman" ||
		show.Artwork != lexCover || !strings.HasPrefix(show.Description, "Conversations that explore") {
		t.Fatalf("show = %+v", show)
	}

	if show.Total != lexEpisodes || next != pageSize {
		t.Fatalf("total %d, next %d", show.Total, next)
	}
	// Only the newest episode has an answer here; the rest of the page is left out, as a
	// withdrawn track is from an album.
	if len(show.Episodes) != 1 {
		t.Fatalf("episodes = %+v", show.Episodes)
	}

	episode := show.Episodes[0]
	if episode.URI != "spotify:episode:"+lexEpisode || episode.Description != "" ||
		episode.Show == nil || episode.Show.URI != show.URI {
		t.Fatalf("episode in a list = %+v", episode)
	}
}

func TestEpisodeFromTheSession(t *testing.T) {
	t.Parallel()

	episode, err := newTest(t, podcastCtl(t)).Episode(t.Context(), lexEpisode)
	if err != nil {
		t.Fatal(err)
	}

	want := Episode{
		URI:  "spotify:episode:" + lexEpisode,
		Name: "#507 – Anthropic, Claude, Claude Code, AI Agents & the Future of Programming",
		Show: &Ref{URI: "spotify:show:" + lexShow, Name: "Lex Fridman Podcast"},
		// The episode's own cover, here the show's.
		Artwork:     lexCover,
		ReleaseDate: "2026-12-20",
		DurationMs:  9_604_862,
	}

	description := episode.Description
	episode.Description = ""

	if episode.URI != want.URI || episode.Name != want.Name || *episode.Show != *want.Show ||
		episode.Artwork != want.Artwork || episode.ReleaseDate != want.ReleaseDate ||
		episode.DurationMs != want.DurationMs || episode.Explicit {
		t.Fatalf("episode = %+v, want %+v", episode, want)
	}

	if !strings.HasPrefix(description, "Boris Cherny is the creator") {
		t.Fatalf("description = %q", description)
	}
}

func TestShowPages(t *testing.T) {
	t.Parallel()

	client := newTest(t, podcastCtl(t))

	show, next, err := client.Show(t.Context(), lexShow, 500)
	if err != nil || next != 0 || show.Total != lexEpisodes {
		t.Fatalf("last page: next %d, total %d, %v", next, show.Total, err)
	}
	// An offset from the query string near MaxInt is an empty page, not a panic.
	show, next, err = client.Show(t.Context(), lexShow, math.MaxInt)
	if err != nil || len(show.Episodes) != 0 || next != 0 {
		t.Fatalf("offset MaxInt: %d episodes, next %d, %v", len(show.Episodes), next, err)
	}
}

func TestShowAndEpisodeRefusals(t *testing.T) {
	t.Parallel()

	client := newTest(t, podcastCtl(t))

	_, _, err := client.Show(t.Context(), "not-an-id", 0)
	if !errors.Is(err, ErrInvalid) {
		t.Errorf("bad show id: %v", err)
	}

	_, _, err = client.Show(t.Context(), lexShow, -1)
	if !errors.Is(err, ErrInvalid) {
		t.Errorf("negative offset: %v", err)
	}

	_, err = client.Episode(t.Context(), "../x")
	if !errors.Is(err, ErrInvalid) {
		t.Errorf("bad episode id: %v", err)
	}
	// Spotify has no such show: the session's channel answers 404.
	_, _, err = client.Show(t.Context(), trackB62, 0)
	if !errors.Is(err, ErrUnavailable) {
		t.Errorf("unknown show: %v", err)
	}
}

// showProto is a minimal metadata Show: a gid, a name and episodes.
func showProto(gid, name string, episodes ...string) string {
	raw, _ := hex.DecodeString(gid)

	var body strings.Builder

	body.WriteString(str(1, string(raw)) + str(2, name))

	for _, episode := range episodes {
		ep, _ := hex.DecodeString(episode)
		body.WriteString(str(showEpisode, str(1, string(ep))))
	}

	return body.String()
}

func TestFollowedShowsFromTheCollection(t *testing.T) {
	t.Parallel()

	ctl := podcastCtl(t)
	ctl.shows = map[string]string{"": fixture(t, "followed-shows.pb")}

	shows, err := newTest(t, ctl).FollowedShows(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	// Eleven followed; only the one show with metadata here comes back, without the
	// description or episodes a list does not show.
	if len(shows) != 1 || shows[0].URI != "spotify:show:"+lexShow || shows[0].Name != "Lex Fridman Podcast" ||
		shows[0].Description != "" || shows[0].Episodes != nil || shows[0].Total != lexEpisodes {
		t.Fatalf("shows = %+v", shows)
	}
}

// A collection page may name something that is no show; its whole URI was kept as a show's
// id and asked of Spotify.
func TestFollowedShowsPageKeepsOnlyShows(t *testing.T) {
	t.Parallel()

	page := str(pageItem, str(itemURI, "spotify:episode:"+lexShow)) +
		str(pageItem, str(itemURI, "spotify:show:not-an-id")) +
		str(pageItem, str(itemURI, "spotify:show:"+lexShow), num(itemAddedAt, 7))

	shows, _, err := readShowsPage([]byte(page))
	if err != nil || len(shows) != 1 || shows[0] != (followedShow{id: lexShow, addedAt: 7}) {
		t.Fatalf("shows = %+v, %v", shows, err)
	}
}

func TestFollowedShowsLatestFirstAcrossPages(t *testing.T) {
	t.Parallel()

	const (
		older = "00000000000000000000000000000001"
		newer = "00000000000000000000000000000002"
		gone  = "00000000000000000000000000000003"
	)

	item := func(gid string, added uint64, rest ...string) string {
		return str(1, str(1, "spotify:show:"+b62ID(gid)), num(2, added), strings.Join(rest, ""))
	}
	ctl := newCtl("connected", "listener", nil)
	ctl.shows = map[string]string{
		"": item(older, 100) + str(2, "p2"),
		// Older again, and its own token as the next: listed once, and asked no further.
		"p2": item(newer, 200) + item(gone, 300, num(3, 1)) + str(1, str(1, "spotify:track:"+trackB62)) +
			item(older, 100) + str(2, "p2"),
	}
	ctl.mercury = map[string]string{
		"hm://metadata/4/show/" + older: showProto(older, "Older"),
		"hm://metadata/4/show/" + newer: showProto(newer, "Newer", lexEpHex),
	}

	shows, err := newTest(t, ctl).FollowedShows(t.Context())
	if err != nil {
		t.Fatal(err)
	}

	if len(shows) != 2 || shows[0].Name != "Newer" || shows[1].Name != "Older" || shows[0].Total != 1 {
		t.Fatalf("shows = %+v", shows)
	}

	if len(ctl.calls) != 2 || ctl.calls[1] != "/shows?token=p2" {
		t.Fatalf("calls = %v", ctl.calls)
	}
}

// One show's metadata that does not come before the deadline fails the list: the shows read
// by then are not all the user follows, and the page would show them as that.
func TestFollowedShowsCutShortIsAnError(t *testing.T) {
	t.Parallel()

	const (
		quick   = "00000000000000000000000000000001"
		stalled = "00000000000000000000000000000002"
	)

	page := str(pageItem, str(itemURI, "spotify:show:"+b62ID(quick)), num(itemAddedAt, 2)) +
		str(pageItem, str(itemURI, "spotify:show:"+b62ID(stalled)), num(itemAddedAt, 1))
	release := make(chan struct{})

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/shows":
			_, _ = w.Write([]byte(page))
		case r.URL.Query().Get("uri") == "hm://metadata/4/show/"+quick:
			_, _ = w.Write([]byte(showProto(quick, "Quick")))
		default:
			<-release
		}
	}))

	t.Cleanup(srv.Close)
	t.Cleanup(func() { close(release) })

	client := New()
	client.Ctl = srv.URL

	ctx, cancel := context.WithTimeout(t.Context(), 300*time.Millisecond)
	defer cancel()

	// On a slow machine the quick show may miss the deadline too; it is cut short all the same.
	shows, err := client.FollowedShows(ctx)
	if !errors.Is(err, ErrCutShort) || shows != nil {
		t.Fatalf("shows = %+v, err = %v; want none and ErrCutShort", shows, err)
	}
}

// A collection that never ends is asked for maxShowPages pages, and what those hold is listed.
func TestFollowedShowsStopAtThePageBound(t *testing.T) {
	t.Parallel()

	const only = "00000000000000000000000000000001"

	ctl := newCtl("connected", "listener", nil)
	ctl.shows = map[string]string{}
	ctl.mercury = map[string]string{"hm://metadata/4/show/" + only: showProto(only, "Only")}

	for page := range 2 * maxShowPages {
		token := map[bool]string{true: "", false: "p" + strconv.Itoa(page)}[page == 0]
		ctl.shows[token] = str(pageItem, str(itemURI, "spotify:show:"+b62ID(only)), num(itemAddedAt, 1)) +
			str(pageNext, "p"+strconv.Itoa(page+1))
	}

	shows, err := newTest(t, ctl).FollowedShows(t.Context())
	if err != nil || len(shows) != 1 || shows[0].Name != "Only" {
		t.Fatalf("shows = %+v, err = %v", shows, err)
	}

	if len(ctl.calls) != maxShowPages || ctl.calls[maxShowPages-1] != "/shows?token=p"+strconv.Itoa(maxShowPages-1) {
		t.Fatalf("calls = %v, want %d pages", ctl.calls, maxShowPages)
	}
}

// A receiver without the /shows route (an older speaker) fails the list, not the library.
func TestFollowedShowsWithoutTheRoute(t *testing.T) {
	t.Parallel()

	_, err := newTest(t, podcastCtl(t)).FollowedShows(t.Context())
	if err == nil {
		t.Fatal("no error")
	}
}

func TestSearchFindsShowsAndEpisodes(t *testing.T) {
	t.Parallel()

	ctl := searchCtl(answers(map[string]string{
		"show":          fixture(t, "search-show.pb"),
		"audio_episode": fixture(t, "search-episode.pb"),
	}))

	res, err := newTest(t, ctl).Search(t.Context(), "lex fridman")
	if err != nil {
		t.Fatal(err)
	}

	if len(res.Shows) != searchLimit || len(res.Episodes) != searchLimit || len(res.Tracks) != 0 {
		t.Fatalf("%d shows, %d episodes, %d tracks", len(res.Shows), len(res.Episodes), len(res.Tracks))
	}

	show := res.Shows[0]
	if show.URI != "spotify:show:"+lexShow || show.Name != "Lex Fridman Podcast" || show.Publisher != "Lex Fridman" ||
		show.Artwork != "/api/spotify/images/ab6765630000f68d563ebb538d297875b10114b7" {
		t.Fatalf("show = %+v", show)
	}

	episode := res.Episodes[0]
	if episode.URI != "spotify:episode:7Cc2IgwpnRm2OS32OWIPqX" ||
		!strings.HasPrefix(episode.Name, "#506 – Threat of Superintelligent AI") ||
		episode.Show == nil || *episode.Show != (Ref{URI: "spotify:show:" + lexShow, Name: "Lex Fridman Podcast"}) ||
		episode.DurationMs != 13_660_000 || episode.ReleaseDate != "2026-12-01" ||
		episode.Artwork != "/api/spotify/images/ab6765630000f68d563ebb538d297875b10114b7" {
		t.Fatalf("episode = %+v", episode)
	}
}

func TestPlayAnEpisodeOnItsOwn(t *testing.T) {
	t.Parallel()

	ctl := newCtl("connected", "listener", nil)
	client := newTest(t, ctl)

	err := client.Play(t.Context(), "spotify:episode:"+lexEpisode, "")
	if err != nil {
		t.Fatal(err)
	}

	if len(ctl.calls) != 1 || ctl.calls[0] != "POST /load?uri=spotify%3Aepisode%3A"+lexEpisode {
		t.Fatalf("calls = %v", ctl.calls)
	}
	// An episode goes on in no list, and a show is no list to play.
	for _, refused := range [][2]string{
		{"spotify:episode:" + lexEpisode, discovery},
		{"", "spotify:show:" + lexShow},
		{"spotify:show:" + lexShow, ""},
		{"spotify:episode:short", ""},
	} {
		err := client.Play(t.Context(), refused[0], refused[1])
		if !errors.Is(err, ErrInvalid) {
			t.Errorf("Play(%q, %q) = %v", refused[0], refused[1], err)
		}
	}
}

// An old episode may have only a year, or a year and a month (sint32 fields: 2·n).
func TestReadDateKeepsWhatIsThere(t *testing.T) {
	t.Parallel()

	for body, want := range map[string]string{
		num(1, 4040) + num(2, 6) + num(3, 2): "2020-03-01",
		num(1, 4040) + num(2, 6):             "2020-03",
		num(1, 4040) + num(2, 26):            "2020",
		num(2, 6):                            "",
	} {
		got, err := readDate([]byte(body))
		if err != nil || got != want {
			t.Errorf("readDate = %q, %v; want %q", got, err, want)
		}
	}
}
