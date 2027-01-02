// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package web

import (
	"cmp"
	"container/list"
	"context"
	"errors"
	"io"
	"net/http"
	"sync"
	"time"

	"github.com/stein155/soundtap/app/internal/safego"
	"github.com/stein155/soundtap/app/internal/speaker"
	"github.com/stein155/soundtap/app/internal/spotify"
)

const (
	// spotifyStatusTimeout bounds reading librespot's status.
	spotifyStatusTimeout = 3 * time.Second
	// spotifyPollEvery is how often a Spotify command is checked for taking effect.
	spotifyPollEvery = 50 * time.Millisecond
	// spotifyImageTimeout bounds fetching a cover image.
	spotifyImageTimeout = 10 * time.Second
)

// SpotifyAccount is what soundtapd does to the Spotify login itself; the browser can
// only ask for it to be forgotten, never see it.
type SpotifyAccount interface {
	// Forget deletes the stored Connect credentials and restarts the receiver, which
	// comes back unpaired.
	Forget() error
}

func (s *Server) spotifyRoutes(mux *routeMux) {
	mux.HandleFunc("GET /api/spotify/status", s.spotifyStatus)
	// Deprecated since 1.0.1 (ADR 0108): Soloist has no search, catalogue or library. The
	// routes answer as documented until a release with a new API level removes them.
	mux.HandleFunc("GET /api/spotify/search", spotifyGone("spotify_search_unavailable"))

	for _, route := range []string{
		"GET /api/spotify/artists/{id}", "GET /api/spotify/albums/{id}", "GET /api/spotify/playlists/{id}",
		"GET /api/spotify/me/playlists", "GET /api/spotify/me/tracks", "GET /api/spotify/me/recent",
		"GET /api/spotify/me/following", "GET /api/spotify/me/shows", "GET /api/spotify/shows/{id}",
		"GET /api/spotify/episodes/{id}", "POST /api/spotify/liked", "POST /api/spotify/repeat",
	} {
		mux.HandleFunc(route, spotifyGone("spotify_browse_unavailable"))
	}

	mux.HandleFunc("GET /api/spotify/liked", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, map[string]bool{"available": false, "liked": false})
	})
	mux.HandleFunc("GET /api/spotify/player", s.spotifyPlayer)
	mux.HandleFunc("GET /api/spotify/images/{id}", s.spotifyImage)
	mux.HandleFunc("POST /api/spotify/play", s.spotifyPlay)
	mux.HandleFunc("POST /api/spotify/pause", s.spotifyCommand("pause"))
	mux.HandleFunc("POST /api/spotify/resume", s.spotifyCommand("play"))
	mux.HandleFunc("POST /api/spotify/next", s.spotifyCommand("next"))
	mux.HandleFunc("POST /api/spotify/previous", s.spotifyCommand("prev"))
	mux.HandleFunc("POST /api/spotify/seek", s.spotifySeek)
	mux.HandleFunc("POST /api/spotify/shuffle", s.spotifyShuffle)
	mux.HandleFunc("POST /api/spotify/disconnect", s.spotifyDisconnect)
}

// spotifyGone answers a deprecated Spotify route with 503 and code.
func spotifyGone(code string) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		apiError(w, http.StatusServiceUnavailable, code)
	}
}

// spotifyError answers with the stable error code for err. Details stay in the log.
func (s *Server) spotifyError(w http.ResponseWriter, what string, err error) {
	code, status := "spotify_playback_failed", http.StatusBadGateway

	switch {
	case errors.Is(err, spotify.ErrNotAuthenticated):
		code, status = "spotify_not_authenticated", http.StatusConflict
	case errors.Is(err, spotify.ErrNotConnected):
		code, status = "spotify_not_connected", http.StatusServiceUnavailable
	case errors.Is(err, spotify.ErrUnavailable):
		code, status = "spotify_content_unavailable", http.StatusNotFound
	case errors.Is(err, spotify.ErrInvalid):
		code, status = "spotify_invalid_request", http.StatusBadRequest
	case errors.Is(err, context.DeadlineExceeded):
		code = "spotify_not_connected"
	default:
		// Anything else needs nothing here.
	}

	if status >= 500 && !errors.Is(err, spotify.ErrNotConnected) {
		s.log.Warn("spotify "+what, "err", err.Error())
	}

	apiError(w, status, code)
}

func (s *Server) spotifyReady(w http.ResponseWriter) bool {
	if s.spotify == nil {
		apiError(w, http.StatusServiceUnavailable, "spotify_not_connected")

		return false
	}

	return true
}

func (s *Server) spotifyStatus(w http.ResponseWriter, r *http.Request) {
	if s.spotify == nil {
		writeJSON(w, http.StatusOK, spotify.Status{
			State:     "unavailable",
			Discovery: "unavailable",
		})

		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), spotifyStatusTimeout)
	defer cancel()

	writeJSON(w, http.StatusOK, s.spotify.Status(ctx))
}

// spotifyPlayer is the now-playing state when Spotify owns the speaker. The receiver's
// event hook already reports track changes, so this reuses that rather than asking
// Spotify a second time.
func (s *Server) spotifyPlayer(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), backendCallTimeout)
	defer cancel()

	playing, err := s.backend.NowPlaying(ctx)
	if err != nil {
		s.fail(w, "now failed", err)

		return
	}

	if playing.Source != sourceSpotify {
		writeJSON(w, http.StatusOK, map[string]any{keyActive: false})

		return
	}

	s.np.Enrich(playing) //nolint:contextcheck // the metadata refresh runs on its own, past this request

	shuffle := s.spotify != nil && s.spotify.PlayModes(ctx).Shuffle

	// repeat stays for 1.0.0 clients (ADR 0108); nothing sets it any more.
	writeJSON(w, http.StatusOK, map[string]any{
		keyActive: true, "nowPlaying": playing, "shuffle": shuffle, "repeat": "off",
	})
}

// spotifyPlayItem names what is playing, so a held preset key can store it.
type spotifyPlayItem struct {
	URI  string `json:"uri"`
	Name string `json:"name"`
	Art  string `json:"art"`
}

func (s *Server) spotifyPlay(w http.ResponseWriter, r *http.Request) {
	if !s.spotifyReady(w) {
		return
	}

	var body struct {
		URI     string           `json:"uri"`
		Context string           `json:"context"`
		Item    *spotifyPlayItem `json:"item"`
	}

	err := decodeJSON(w, r, smallBody, &body)
	if err != nil {
		s.badRequest(w, "spotify_invalid_request", err)

		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), spotifyDeadline)
	defer cancel()

	// What a held preset key stores while this plays. What no preset can hold, such as a
	// podcast episode, is named but has no URI: a held key then stores nothing, rather than
	// the list that played before it.
	item := speaker.Item{Source: sourceSpotify}
	if body.Item != nil {
		item.Location, item.Name, item.Art = body.Item.URI, body.Item.Name, body.Item.Art
		if !validSpotifyPreset(item.Location) {
			item.Location = ""
		}
	}

	if s.spotifyStart != nil {
		// librespot's /load only queues it: the start is checked as a preset's is.
		err = s.spotifyStart(ctx, body.URI, body.Context, &item)
	} else {
		err = s.spotify.Play(ctx, body.URI, body.Context)
	}

	if err != nil {
		s.spotifyError(w, "play", err)

		return
	}
	// Spotify takes the speaker under its own name, as from a phone; picked here, in the
	// app, it ends a group kept through standby as any pick in the app does.
	if host, id := s.Follow(); host != "" && !s.Paired() {
		//nolint:contextcheck // leaving runs on past this request
		safego.Go("spotify.leave", func() { s.LeaveFollow(host, id) })
	}

	rememberer, ok := s.backend.(interface{ RememberSpotify(uri, name, art string) })
	if ok && body.Item != nil && s.spotifyStart == nil {
		rememberer.RememberSpotify(item.Location, item.Name, item.Art)
	}

	s.hub.nudge()
	writeOK(w)
}

func (s *Server) spotifyCommand(name string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !s.spotifyReady(w) {
			return
		}

		ctx, cancel := context.WithTimeout(r.Context(), spotifyDeadline)
		defer cancel()

		err := s.spotify.Command(ctx, name)
		if err != nil {
			s.spotifyError(w, name, err)

			return
		}
		// librespot accepts every command, then drops it while its Connect session is
		// not active ("will be ignored while Not Active"), and the UI showed a pause or
		// a resume that never happened. Its hook reports both transitions, so
		// wait for that report rather than record the command's hopes.
		if (name == "pause" || name == "play") && !s.spotifyConfirmed(r.Context(), name) {
			apiError(w, http.StatusConflict, "spotify_command_ignored")

			return
		}

		s.hub.nudge()
		writeOK(w)
	}
}

// spotifyAckWait bounds how long a pause or resume may take to be reported by
// librespot's hook. Tests shorten it (Server.waits).
const spotifyAckWait = 3 * time.Second

// spotifyConfirmed waits for /api/now to show Spotify paused after the "pause" command, or
// not paused after "play". It answers true when Spotify does not own the amp: then there is
// no status to confirm.
func (s *Server) spotifyConfirmed(ctx context.Context, command string) bool {
	paused := command == "pause"

	ctx, cancel := context.WithTimeout(ctx, cmp.Or(s.waits.spotifyAck, spotifyAckWait))
	defer cancel()

	tick := time.NewTicker(spotifyPollEvery)
	defer tick.Stop()

	for {
		np, err := s.backend.NowPlaying(ctx)
		if err == nil && (np.Source != sourceSpotify || (np.PlayStatus == playPaused) == paused) {
			return true
		}

		select {
		case <-ctx.Done():
			return false
		case <-tick.C:
		}
	}
}

func (s *Server) spotifySeek(w http.ResponseWriter, r *http.Request) {
	if !s.spotifyReady(w) {
		return
	}

	var body struct {
		PositionMs int `json:"positionMs"`
	}

	err := decodeJSON(w, r, smallBody, &body)
	if err != nil {
		s.badRequest(w, "spotify_invalid_request", err)

		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), spotifyDeadline)
	defer cancel()

	err = s.spotify.Seek(ctx, body.PositionMs)
	if err != nil {
		s.spotifyError(w, "seek", err)

		return
	}

	writeOK(w)
}

func (s *Server) spotifyShuffle(w http.ResponseWriter, r *http.Request) {
	if !s.spotifyReady(w) {
		return
	}

	var body struct {
		On bool `json:"on"`
	}

	err := decodeJSON(w, r, smallBody, &body)
	if err != nil {
		s.badRequest(w, "spotify_invalid_request", err)

		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), spotifyDeadline)
	defer cancel()

	err = s.spotify.SetShuffle(ctx, body.On)
	if err != nil {
		s.spotifyError(w, "shuffle", err)

		return
	}

	writeOK(w)
}

func (s *Server) spotifyDisconnect(w http.ResponseWriter, r *http.Request) {
	if s.spotifyAccount == nil {
		apiError(w, http.StatusServiceUnavailable, "spotify_not_connected")

		return
	}

	err := s.spotifyAccount.Forget()
	if err != nil {
		s.fail(w, "spotify disconnect failed", err)

		return
	}

	// librespot is killed to forget the login and never says it stopped: release its
	// source here, or a speaker that played Spotify kept showing it playing until auto-off.
	// The login is gone already: a client that hangs up now must not stop the release.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), backendCallTimeout)
	defer cancel()

	s.releaseSource(ctx, sourceSpotify)
	s.log.Info("spotify account forgotten")
	writeOK(w)
}

// ---- artwork -----------------------------------------------------------------------

// Artwork goes through the speaker so the browser never talks to Spotify, and repeat
// views of the same list do not refetch. The cache is small on purpose: 128 MB of RAM.
const (
	imageCacheBytes = 4 << 20
	imageMaxBytes   = 512 << 10
)

type imageEntry struct {
	id   string
	typ  string
	data []byte
}

type imageCache struct {
	mu    sync.Mutex
	size  int
	order *list.List // front = most recently used
	byID  map[string]*list.Element
}

func (c *imageCache) get(imageID string) (imageEntry, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()

	if c.byID == nil {
		return imageEntry{}, false
	}

	elem, ok := c.byID[imageID]
	if !ok {
		return imageEntry{}, false
	}

	c.order.MoveToFront(elem)
	entry, ok := elem.Value.(imageEntry)

	return entry, ok
}

func (c *imageCache) put(entry imageEntry) {
	c.mu.Lock()
	defer c.mu.Unlock()

	if c.byID == nil {
		c.byID, c.order = map[string]*list.Element{}, list.New()
	}

	if _, ok := c.byID[entry.id]; ok {
		return
	}

	c.byID[entry.id] = c.order.PushFront(entry)

	c.size += len(entry.data)
	for c.size > imageCacheBytes {
		old := c.order.Back()
		oe, _ := old.Value.(imageEntry) // the list holds only imageEntry values
		c.order.Remove(old)
		delete(c.byID, oe.id)
		c.size -= len(oe.data)
	}
}

func (s *Server) spotifyImage(w http.ResponseWriter, r *http.Request) {
	imageID := r.PathValue("id")

	src, ok := spotify.ImageURL(imageID)
	if !ok {
		http.NotFound(w, r)

		return
	}

	entry, hit := s.spotifyImages.get(imageID)
	if !hit {
		ctx, cancel := context.WithTimeout(r.Context(), spotifyImageTimeout)
		defer cancel()

		req, err := http.NewRequestWithContext(ctx, http.MethodGet, src, http.NoBody)
		if err != nil {
			http.NotFound(w, r)

			return
		}

		resp, err := s.proxy.Do(req)
		if err != nil {
			apiError(w, http.StatusBadGateway, "image unavailable")

			return
		}
		defer resp.Body.Close()

		data, err := io.ReadAll(io.LimitReader(resp.Body, imageMaxBytes+1))

		typ := resp.Header.Get("Content-Type")
		if err != nil || resp.StatusCode != http.StatusOK || len(data) > imageMaxBytes ||
			(typ != "image/jpeg" && typ != "image/png" && typ != "image/webp") {
			apiError(w, http.StatusBadGateway, "image unavailable")

			return
		}

		entry = imageEntry{id: imageID, typ: typ, data: data}
		s.spotifyImages.put(entry)
	}

	w.Header().Set("Content-Type", entry.typ)
	// Spotify image ids are content hashes: the bytes behind one never change.
	w.Header().Set("Cache-Control", "public, max-age=604800, immutable")
	_, _ = w.Write(entry.data)
}
