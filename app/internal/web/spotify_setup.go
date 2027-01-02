// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2027 SoundTap contributors

package web

import (
	"context"
	"errors"
	"net/http"

	"github.com/stein155/soundtap/app/internal/soloist"
)

// spotifyKeyBody bounds POST /api/spotify/setup: a key is up to 4096 characters.
const spotifyKeyBody = 8 << 10

// SpotifySetup is the setup of Spotify's own player, Soloist (soloist.Setup): the owner's
// key and the player downloaded from Spotify. The key goes in and never comes back out.
type SpotifySetup interface {
	Status() soloist.Status
	SetKey(ctx context.Context, key string) error
	Remove(ctx context.Context) error
}

func (s *Server) spotifySetupRoutes(mux *routeMux) {
	mux.HandleFunc("GET /api/spotify/setup", s.spotifySetupStatus)
	mux.HandleFunc("POST /api/spotify/setup", s.spotifySetKey)
	mux.HandleFunc("DELETE /api/spotify/setup", s.spotifyRemove)
}

func (s *Server) spotifySetupReady(w http.ResponseWriter) bool {
	if s.spotifySetup == nil {
		apiError(w, http.StatusServiceUnavailable, "spotify setup is not available")

		return false
	}

	return true
}

func (s *Server) spotifySetupStatus(w http.ResponseWriter, _ *http.Request) {
	if s.spotifySetupReady(w) {
		writeJSON(w, http.StatusOK, s.spotifySetup.Status())
	}
}

func (s *Server) spotifySetKey(w http.ResponseWriter, r *http.Request) {
	if !s.spotifySetupReady(w) {
		return
	}

	var body struct {
		Key string `json:"key"`
	}

	err := decodeJSON(w, r, spotifyKeyBody, &body)
	if err != nil {
		refuseBody(w, "body must be {\"key\": \"...\"}", err) // not logged: it may hold the key

		return
	}

	// The key is stored and handed on even when the client hangs up: a setup on several
	// speakers at once must not depend on one page staying open.
	err = s.spotifySetup.SetKey(context.WithoutCancel(r.Context()), body.Key)
	if errors.Is(err, soloist.ErrKey) {
		refuseBody(w, soloist.ErrKey.Error(), nil)

		return
	}

	if err != nil {
		s.fail(w, "spotify key not set", err)

		return
	}

	s.log.Info("spotify key set")
	writeJSON(w, http.StatusOK, s.spotifySetup.Status())
}

func (s *Server) spotifyRemove(w http.ResponseWriter, r *http.Request) {
	if !s.spotifySetupReady(w) {
		return
	}

	err := s.spotifySetup.Remove(context.WithoutCancel(r.Context()))
	if err != nil {
		s.fail(w, "spotify not removed", err)

		return
	}

	s.log.Info("spotify key, session and player removed")
	writeJSON(w, http.StatusOK, s.spotifySetup.Status())
}
