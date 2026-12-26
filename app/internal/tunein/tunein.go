// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

// Package tunein is a tiny client for TuneIn's public OPML API
// (opml.radiotime.com): search for stations, resolve a station id to its
// playable stream URLs, and describe the track currently playing. No key, no
// account. Now-playing is read primarily from the standard ICY stream metadata
// (internal/icy); NowPlaying here is the fallback for streams that carry none.
package tunein

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/stein155/soundtap/app/internal/icy"
	"github.com/stein155/soundtap/app/internal/safehttp"
)

// base is the TuneIn OPML API root. A Client keeps its own copy, so in-package tests
// can point one at a local httptest server.
const base = "https://opml.radiotime.com"

// timeout bounds every TuneIn request.
const timeout = 10 * time.Second

// playlistWait bounds the read of one playlist TuneIn lists for a station.
const playlistWait = 4 * time.Second

// maxBody caps how much of a TuneIn answer is read.
const maxBody = 256 * 1024

// Errors a request can end in; the text after them names the station or status.
var (
	ErrNoPlayable  = errors.New("tunein: no playable stream")
	errForeignHost = errors.New("refusing non-TuneIn host")
	errStatus      = errors.New("tunein status")
)

// Formats is the codec list we ask TuneIn for. Some stations answer only with HLS.
const Formats = "mp3,aac,hls"

// Station is a search result.
type Station struct {
	ID         string `json:"id"`         // TuneIn guide id, e.g. s6712
	Name       string `json:"name"`       // display name
	Logo       string `json:"logo"`       // station logo URL
	Bitrate    string `json:"bitrate"`    // kbit/s as reported, may be ""
	NowPlaying string `json:"nowPlaying"` // current track, may be ""
}

// Client talks to the TuneIn OPML API.
type Client struct {
	http *http.Client
	root string // the API root: base, or a test server
}

// New returns a Client with a sane timeout.
func New() *Client {
	return &Client{
		http: &http.Client{Timeout: timeout, Transport: safehttp.SafeTransport()},
		root: base,
	}
}

// searchResp mirrors the Search.ashx render=json shape (all fields are strings).
type searchResp struct {
	Body []searchItem `json:"body"`
}

// searchItem is one outline of a search answer.
type searchItem struct {
	Element string `json:"element"`
	Type    string `json:"type"`
	Item    string `json:"item"`
	Text    string `json:"text"`
	GuideID string `json:"guide_id"`
	Image   string `json:"image"`
	Bitrate string `json:"bitrate"`
	Subtext string `json:"subtext"`
}

// describeResp mirrors the parts of the Describe.ashx render=json shape Describe reads.
type describeResp struct {
	Body []describeItem `json:"body"`
}

// describeItem is a station as Describe.ashx names it.
type describeItem struct {
	Name string `json:"name"`
	Logo string `json:"logo"`
}

// nowPlayingResp mirrors the parts of the Describe.ashx render=json shape NowPlaying reads.
type nowPlayingResp struct {
	Body []nowPlayingItem `json:"body"`
}

// nowPlayingItem is a station's current track as Describe.ashx reports it.
type nowPlayingItem struct {
	IsMusic     boolish `json:"is_music"`
	HasSong     boolish `json:"has_song"`
	Logo        string  `json:"logo"`
	CurrentSong string  `json:"current_song"`
	Artist      string  `json:"current_artist"`
	Album       string  `json:"current_album"`
	AlbumArt    string  `json:"current_album_art"`
	ArtistArt   string  `json:"current_artist_art"`
}

// Search returns matching radio stations for a free-text query.
func (c *Client) Search(ctx context.Context, query string) ([]Station, error) {
	u := fmt.Sprintf("%s/Search.ashx?query=%s&types=station&formats=%s&render=json",
		c.root, url.QueryEscape(query), Formats)

	body, err := c.get(ctx, u)
	if err != nil {
		return nil, err
	}

	var result searchResp

	err = json.Unmarshal(body, &result)
	if err != nil {
		return nil, fmt.Errorf("tunein search decode: %w", err)
	}

	out := make([]Station, 0, len(result.Body))
	for index := range result.Body {
		item := &result.Body[index]
		// Keep only playable stations (skip "link" browse categories).
		if item.Item != "station" || !strings.HasPrefix(item.GuideID, "s") {
			continue
		}

		out = append(out, Station{
			ID:         item.GuideID,
			Name:       item.Text,
			Logo:       item.Image,
			Bitrate:    item.Bitrate,
			NowPlaying: item.Subtext,
		})
	}

	return out, nil
}

// Describe returns a station's display name and logo URL for a guide id, via
// Describe.ashx. Best-effort: returns empty strings (no error) when unavailable.
func (c *Client) Describe(ctx context.Context, stationID string) (string, string) {
	u := fmt.Sprintf("%s/Describe.ashx?id=%s&render=json", c.root, url.QueryEscape(stationID))

	body, err := c.get(ctx, u)
	if err != nil {
		return "", ""
	}

	var described describeResp

	err = json.Unmarshal(body, &described)
	if err != nil || len(described.Body) == 0 {
		return "", ""
	}

	return described.Body[0].Name, described.Body[0].Logo
}

// boolish decodes a TuneIn flag that may arrive as a JSON bool (is_music) or a
// quoted string ("true"). Anything truthy decodes to true.
type boolish bool

func (b *boolish) UnmarshalJSON(data []byte) error {
	text := strings.Trim(strings.TrimSpace(string(data)), `"`)
	*b = boolish(text == "true" || text == "1")

	return nil
}

// Track is the song currently playing on a station, as TuneIn reports it. Any
// field may be empty; Song+Artist are the useful pair for a "now playing" line.
type Track struct {
	Song   string `json:"song"`   // current track title
	Artist string `json:"artist"` // current artist
	Album  string `json:"album"`  // current album, often empty
	Art    string `json:"art"`    // album/artist cover URL, often empty
	Logo   string `json:"logo"`   // station logo (fallback cover)
	IsLive bool   `json:"isLive"` // station carries live song metadata
}

// NowPlaying returns the track currently playing on a station via Describe.ashx.
// It is the fallback for the ICY stream reader (internal/icy): many stations
// carry no in-stream metadata, and TuneIn sometimes still knows the song.
// Best-effort: returns a zero Track (no error) when nothing is available.
func (c *Client) NowPlaying(ctx context.Context, stationID string) (Track, error) {
	u := fmt.Sprintf("%s/Describe.ashx?id=%s&render=json", c.root, url.QueryEscape(stationID))

	body, err := c.get(ctx, u)
	if err != nil {
		return Track{}, err
	}

	current, ok := decodeNowPlaying(body)
	if !ok {
		return Track{}, nil
	}

	art := current.AlbumArt
	if art == "" {
		art = current.ArtistArt
	}

	return Track{
		Song:   strings.TrimSpace(icy.DecodeText(current.CurrentSong)),
		Artist: strings.TrimSpace(icy.DecodeText(current.Artist)),
		Album:  strings.TrimSpace(icy.DecodeText(current.Album)),
		Art:    art,
		Logo:   current.Logo,
		IsLive: bool(current.IsMusic) || bool(current.HasSong),
	}, nil
}

// decodeNowPlaying reads the station of a Describe.ashx answer; false when the answer
// is malformed or names no station.
func decodeNowPlaying(body []byte) (nowPlayingItem, bool) {
	var described nowPlayingResp

	err := json.Unmarshal(body, &described)
	if err != nil || len(described.Body) == 0 {
		return nowPlayingItem{}, false
	}

	return described.Body[0], true
}

// Resolve returns the stream URLs for a station id, in TuneIn's order.
func (c *Client) Resolve(ctx context.Context, stationID string) ([]string, error) {
	u := fmt.Sprintf("%s/Tune.ashx?id=%s&formats=%s", c.root, url.QueryEscape(stationID), Formats)

	body, err := c.get(ctx, u)
	if err != nil {
		return nil, err
	}

	var urls []string

	scanner := bufio.NewScanner(bytes.NewReader(body))
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if strings.HasPrefix(line, "http://") || strings.HasPrefix(line, "https://") {
			urls = append(urls, line)
		}
	}

	err = scanner.Err()
	if err != nil {
		return nil, fmt.Errorf("tunein: read streams for %s: %w", stationID, err)
	}

	if len(urls) == 0 {
		return nil, fmt.Errorf("%w for %s", ErrNoStreams, stationID)
	}

	return urls, nil
}

// WithTransport sends the client's requests through rt, for tests that must not go out.
func (c *Client) WithTransport(rt http.RoundTripper) *Client {
	c.http = &http.Client{Transport: rt}

	return c
}

// ErrNoStreams is TuneIn answering that a station has no stream: it will not play.
var ErrNoStreams = errors.New("tunein: no streams")

// PlayableURL picks the best stream URL for the SoundTouch renderer: a plain
// http:// stream is preferred because the speaker's renderer is unreliable with
// modern HTTPS. Falls back to the first URL.
func PlayableURL(urls []string) string {
	for _, u := range urls {
		if strings.HasPrefix(u, "http://") {
			return u
		}
	}

	if len(urls) > 0 {
		return urls[0]
	}

	return ""
}

// PlayableURLs orders the resolved URLs the way a decoder should try them: MP3 first
// because it costs less CPU on the ST10, then plain HTTP before HTTPS within each codec
// group.
//
// It returns the whole list rather than one entry because TuneIn's order is a fallback
// chain, not a single answer. Stations routinely publish a primary that is dead, geo-
// blocked, or black-holed, and a caller that only ever looks at the first entry will
// retry that same dead stream forever.
func PlayableURLs(urls []string) []string {
	out := make([]string, 0, len(urls))

	for _, mp3 := range []bool{true, false} {
		for _, plain := range []bool{true, false} {
			for _, u := range urls {
				isMP3 := strings.Contains(strings.ToLower(u), "mp3")

				isHTTP := strings.HasPrefix(u, "http://")
				if isMP3 == mp3 && isHTTP == plain {
					out = append(out, u)
				}
			}
		}
	}

	return out
}

// StreamURLs resolves a TuneIn station ID to its playable stream URLs, best first.
//
// Some stations list only a .pls or .m3u (KINK, Cream): ffmpeg opens neither, so the
// streams such a playlist names take its place. A playlist that cannot be read is passed
// over like a dead stream; when nothing is left, its error says why.
func (c *Client) StreamURLs(ctx context.Context, stationID string) ([]string, error) {
	resolved, err := c.Resolve(ctx, stationID)
	if err != nil {
		return nil, err
	}

	// Read beside each other, each within playlistWait: a playlist host that hangs must not
	// use up the resolve for the ones after it.
	lists, errs := make([][]string, len(resolved)), make([]error, len(resolved))

	var wg sync.WaitGroup

	for i, u := range resolved {
		wg.Go(func() {
			listCtx, cancel := context.WithTimeout(ctx, playlistWait)
			defer cancel()

			lists[i], errs[i] = PlaylistStreams(listCtx, c.http, u)
		})
	}

	wg.Wait()

	var (
		urls    []string
		listErr error
	)

	for i, listed := range lists {
		if errs[i] != nil {
			listErr = errs[i]

			continue
		}

		for _, l := range listed {
			if !slices.Contains(urls, l) {
				urls = append(urls, l)
			}
		}
	}

	if len(urls) == 0 && listErr != nil {
		return nil, fmt.Errorf("tunein: streams for %s: %w", stationID, listErr)
	}

	out := PlayableURLs(urls)
	if len(out) == 0 {
		return nil, fmt.Errorf("%w for %s", ErrNoPlayable, stationID)
	}

	return out, nil
}

func (c *Client) get(ctx context.Context, u string) ([]byte, error) {
	if !strings.HasPrefix(u, c.root+"/") {
		return nil, fmt.Errorf("%w: %s", errForeignHost, u)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, http.NoBody)
	if err != nil {
		return nil, fmt.Errorf("tunein: build request: %w", err)
	}

	req.Header.Set("User-Agent", "SoundTap/1.0")

	resp, err := safehttp.Do(ctx, c.http, req)
	if err != nil {
		return nil, fmt.Errorf("tunein: request: %w", err)
	}

	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%w %d", errStatus, resp.StatusCode)
	}

	body, err := io.ReadAll(io.LimitReader(resp.Body, maxBody))
	if err != nil {
		return nil, fmt.Errorf("tunein: read answer: %w", err)
	}

	return body, nil
}
