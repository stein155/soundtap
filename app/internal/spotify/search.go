// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package spotify

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/stein155/soundtap/app/internal/safego"
)

// ErrSearchUnavailable means Spotify does not answer searches for this session now.
var ErrSearchUnavailable = errors.New("spotify_search_unavailable")

// errSearchPaused is a search not sent, because Spotify refused one a moment ago.
var errSearchPaused = errors.New("paused after a refusal")

const (
	// maxQuery is the longest search query passed on.
	maxQuery = 200
	// searchLimit is how many results of each kind a search asks for.
	searchLimit = 10
	// searchPause is how long no search goes out after one that failed for every kind, and
	// searchPauseLimited the same after Spotify said of any kind that there were too many. Someone typing
	// would otherwise send a refused request with every word.
	searchPause        = 10 * time.Second
	searchPauseLimited = time.Minute
)

// Search returns up to searchLimit of each kind. Spotify makes no promise about this
// interface: an answer that no longer reads as results is ErrSearchUnavailable, and nothing
// else the package does depends on it. No error names the query, since errors are logged.
func (c *Client) Search(ctx context.Context, query string) (SearchResult, error) {
	query = strings.TrimSpace(query)
	if query == "" || len(query) > maxQuery {
		return SearchResult{}, ErrInvalid
	}

	status, err := c.ctlStatus(ctx)
	if err != nil {
		return SearchResult{}, ErrNotConnected
	}

	if status.State != "connected" {
		return SearchResult{}, errFromState(status.State)
	}

	if time.Now().UnixNano() < c.searchAfter.Load() {
		return SearchResult{}, fmt.Errorf("%w: %w", ErrSearchUnavailable, errSearchPaused)
	}

	found, err := c.searchKinds(ctx, query)
	if err == nil {
		return found, nil
	}

	if errors.Is(err, ErrNotConnected) || errors.Is(err, ErrNotAuthenticated) {
		return SearchResult{}, err
	}
	// The browser left: that says nothing about Spotify.
	if ctx.Err() == nil && !errors.Is(err, errLimited) {
		c.pauseSearch(searchPause)
	}

	return SearchResult{}, fmt.Errorf("%w: %w", ErrSearchUnavailable, err)
}

func (c *Client) pauseSearch(pause time.Duration) {
	c.searchAfter.Store(time.Now().Add(pause).UnixNano())
}

// searchKinds asks for every kind at once, each on its own so that one kind does not crowd
// out the rest. A kind that fails stays empty; only when all fail is it an error. Too many
// requests for one kind is too many for all: the next search waits either way.
func (c *Client) searchKinds(ctx context.Context, query string) (SearchResult, error) {
	out := SearchResult{
		Tracks: []Track{}, Artists: []Artist{}, Albums: []Album{}, Playlists: []Playlist{},
		Shows: []Show{}, Episodes: []Episode{},
	}
	// entity is what Spotify calls the kind in a search; kind is the kind in the URIs it finds.
	kinds := []struct {
		entity, kind string
		keep         func(*searchHit)
	}{
		{kindTrack, kindTrack, func(hit *searchHit) { out.Tracks = append(out.Tracks, hit.asTrack()) }},
		{kindArtist, kindArtist, func(hit *searchHit) {
			out.Artists = append(out.Artists, Artist{URI: hit.uri, Name: hit.name, Artwork: hit.artwork})
		}},
		{kindAlbum, kindAlbum, func(hit *searchHit) { out.Albums = append(out.Albums, hit.asAlbum()) }},
		{kindPlaylist, kindPlaylist, func(hit *searchHit) { out.Playlists = append(out.Playlists, hit.asPlaylist()) }},
		{kindShow, kindShow, func(hit *searchHit) { out.Shows = append(out.Shows, hit.asShow()) }},
		{"audio_episode", kindEpisode, func(hit *searchHit) { out.Episodes = append(out.Episodes, hit.asEpisode()) }},
	}
	errs := make([]error, len(kinds))

	var wait sync.WaitGroup

	for index, kind := range kinds {
		wait.Add(1)

		safego.Go("spotify.search", func() {
			defer wait.Done()

			hits, err := c.searchKind(ctx, query, kind.entity, kind.kind)
			errs[index] = err

			for i := range hits {
				kind.keep(&hits[i])
			}
		})
	}

	wait.Wait()

	failed := errors.Join(errs...)
	if errors.Is(failed, errLimited) {
		c.pauseSearch(searchPauseLimited)
	}

	for _, err := range errs {
		if err == nil {
			return out, nil
		}
	}

	return SearchResult{}, failed
}

// searchKind asks for one entity type and returns what of the answer is of its kind.
func (c *Client) searchKind(ctx context.Context, query, entity, kind string) ([]searchHit, error) {
	params := url.Values{
		"query": {query}, "entity_types": {entity}, "limit": {strconv.Itoa(searchLimit)},
		"timestamp": {strconv.FormatInt(time.Now().UnixMilli(), 10)}, "request_id": {requestID()},
	}
	// A space as %20: a + is only a space where a server reads the query as a form.
	path := "/searchview/v3/search?" + strings.ReplaceAll(params.Encode(), "+", "%20")

	body, err := c.ctl(ctx, http.MethodGet, "/search", url.Values{"path": {path}})
	if err != nil {
		return nil, err
	}

	return readHits(body, kind)
}

// requestID is a random UUID, which Spotify wants with every search.
func requestID() string {
	const (
		version, versionMask = 0x40, 0x0f
		variant, variantMask = 0x80, 0x3f
	)

	var raw [16]byte

	_, _ = rand.Read(raw[:]) // never fails (crypto/rand)
	raw[6] = raw[6]&versionMask | version
	raw[8] = raw[8]&variantMask | variant

	return fmt.Sprintf("%x-%x-%x-%x-%x", raw[:4], raw[4:6], raw[6:8], raw[8:10], raw[10:])
}
