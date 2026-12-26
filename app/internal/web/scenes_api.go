// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package web

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"github.com/stein155/soundtap/app/internal/scenes"
	"github.com/stein155/soundtap/app/internal/speaker"
	"github.com/stein155/soundtap/app/internal/web/apierror"
)

const (
	// scenesSyncPath is where another speaker sends its scenes.
	scenesSyncPath = "/api/scenes/sync"
	// sceneMaxBytes is the most one scene may take in a request.
	sceneMaxBytes = favoriteMaxBytes
	// scenesMaxBytes is the most the whole list may take, on its way to another speaker.
	scenesMaxBytes = scenes.MaxRecords * sceneMaxBytes
)

func (s *Server) getScenes(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"scenes": s.scenes.All()})
}

// addScene keeps a new scene and answers it, with the id the speaker gave it.
func (s *Server) addScene(w http.ResponseWriter, r *http.Request) {
	scene, ok := s.readScene(w, r)
	if !ok {
		return
	}

	kept, err := s.scenes.Add(&scene)
	if err != nil {
		s.sceneError(w, err)

		return
	}

	s.sceneSaved(r.Context(), kept.ID)
	writeJSON(w, http.StatusOK, kept)
}

// putScene replaces one scene whole.
func (s *Server) putScene(w http.ResponseWriter, r *http.Request) {
	scene, ok := s.readScene(w, r)
	if !ok {
		return
	}

	scene.ID = r.PathValue("id")

	err := s.scenes.Put(&scene)
	if err != nil {
		s.sceneError(w, err)

		return
	}

	s.sceneSaved(r.Context(), scene.ID)
	writeJSON(w, http.StatusOK, scene)
}

func (s *Server) delScene(w http.ResponseWriter, r *http.Request) {
	sceneID := r.PathValue("id")

	err := s.scenes.Remove(sceneID)
	if err != nil {
		s.sceneError(w, err)

		return
	}

	s.sceneSaved(r.Context(), sceneID)
	w.WriteHeader(http.StatusNoContent)
}

// readScene reads the scene in the request; on false it has answered.
func (s *Server) readScene(w http.ResponseWriter, r *http.Request) (scenes.Scene, bool) {
	var scene scenes.Scene

	err := decodeJSONStrict(w, r, sceneMaxBytes, &scene)
	if err != nil {
		s.badRequest(w, "valid scene required", err)

		return scene, false
	}

	scene.Name = strings.TrimSpace(scene.Name)

	err = checkScene(&scene)
	if err != nil {
		s.badRequest(w, err.Error(), nil)

		return scene, false
	}

	// What plays now comes without a picture; a preset with the scene shows one.
	if item := &scene.Item; item.Art == "" && item.Source == sourceTuneIn && !speaker.OwnStream(item.Location) {
		lookup, done := context.WithTimeout(r.Context(), logoLookupTimeout)
		_, item.Art = s.tunein.Describe(lookup, item.Location)

		done()
	}

	return scene, true
}

// checkScene checks a scene whole: its own fields, and that a speaker can play what it names.
func checkScene(scene *scenes.Scene) error {
	return errors.Join(scenes.Check(scene), checkItem(&scene.Item))
}

// sceneSaved has the presets here and the other speakers follow a change made here.
func (s *Server) sceneSaved(ctx context.Context, id string) {
	record := scenes.Record{ID: id}
	if scene, held := s.scenes.Get(id); held {
		record.Scene = &scene
	}

	s.followScenes(context.WithoutCancel(ctx), []scenes.Record{record})
}

// sceneError answers why a scene was not changed.
func (s *Server) sceneError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, scenes.ErrNoScene):
		apiError(w, http.StatusNotFound, err.Error())
	case errors.Is(err, scenes.ErrTooMany):
		s.badRequest(w, err.Error(), nil)
	default:
		s.fail(w, "scene not saved", err)
	}
}

// sceneStart is what became of one speaker of a scene that was started.
type sceneStart struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	State string `json:"state"`
	// Reason says why one that answered does not play, when that is known.
	Reason string `json:"reason,omitempty"`
}

// The states of a sceneStart: it plays, it did not answer, or it answered and does not play
// along.
const (
	sceneOffline = "offline"
	sceneFailed  = "failed"
)

// sceneNoSpotify is the Reason of each speaker of a Spotify scene when none of them is
// linked to Spotify: none can start it.
const sceneNoSpotify = "spotifyNotLinked"

// startScene starts a scene and answers what became of each of its speakers. A speaker that
// is not there is no error: the others play.
func (s *Server) startScene(w http.ResponseWriter, r *http.Request) {
	scene, held := s.scenes.Get(r.PathValue("id"))
	if !held {
		apiError(w, http.StatusNotFound, scenes.ErrNoScene.Error())

		return
	}

	// A page that closes must not leave the scene half started.
	rooms, err := s.runScene(context.WithoutCancel(r.Context()), &scene)
	if err != nil {
		apiErrorCode(w, http.StatusConflict, apierror.Conflict, err.Error())

		return
	}

	writeJSON(w, http.StatusOK, map[string]any{"rooms": rooms})
}

// PlayScene starts the scene with this id, for a preset key it is on.
func (s *Server) PlayScene(ctx context.Context, id string) {
	scene, held := s.scenes.Get(id)
	if !held {
		s.log.Warn("scene: the preset's scene is gone", "scene", id)

		return
	}

	_, err := s.runScene(ctx, &scene)
	if err != nil {
		s.log.Info("scene not started", "scene", scene.Name, "err", err)
	}
}

// sceneStartRoute reports whether route starts a scene, which takes longer than other writes.
func sceneStartRoute(route string) bool {
	return strings.HasPrefix(route, "/api/scenes/") && strings.HasSuffix(route, "/start")
}
