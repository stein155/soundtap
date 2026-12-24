// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package web

import (
	"context"
	"errors"
	"net/http"

	"github.com/stein155/soundtap/app/internal/scenes"
	"github.com/stein155/soundtap/app/internal/speaker"
	"github.com/stein155/soundtap/app/internal/store"
)

// A scene on a preset is a preset of its own source: its location is the scene's id, and its
// name and picture are the scene's, for the panel, Home Assistant and a page that knows no
// scenes. The key starts what the scene is at that moment.
const (
	sourceScene = speaker.SourceScene
	sceneType   = "scene"
)

// errNoSuchScene refuses a preset for a scene this speaker does not have.
var errNoSuchScene = errors.New("no such scene")

// storeScenePreset puts a scene on a preset; what the client sent as name and picture gives
// way to the scene's.
func (s *Server) storeScenePreset(ctx context.Context, preset *store.Preset) error {
	scene, held := s.scenes.Get(preset.Location)
	if !held {
		return errNoSuchScene
	}

	preset.StationID, preset.Type, preset.Name, preset.Logo = "", sceneType, scene.Name, scene.Item.Art

	//nolint:wrapcheck // the caller says what it was for
	return s.backend.StorePreset(ctx, preset.Slot, sourceScene, sceneType, scene.ID, scene.Name, scene.Item.Art)
}

// setScenePreset is setPreset for a scene.
func (s *Server) setScenePreset(ctx context.Context, w http.ResponseWriter, preset *store.Preset) {
	err := s.storeScenePreset(ctx, preset)

	switch {
	case errors.Is(err, errNoSuchScene):
		s.badRequest(w, err.Error(), nil)
	case err != nil:
		s.fail(w, "save failed", err)
	default:
		s.log.Info("store preset", "slot", preset.Slot, "scene", preset.Location, "name", preset.Name)
		s.hub.nudge()
		writeJSON(w, http.StatusOK, preset)
	}
}

// followScenePresets gives the presets that hold a changed scene its new name and picture,
// and takes a deleted scene off them.
func (s *Server) followScenePresets(ctx context.Context, changed []scenes.Record) {
	ctx, cancel := context.WithTimeout(ctx, presetWriteTimeout)
	defer cancel()

	presets, err := s.presetList(ctx)
	if err != nil {
		s.log.Warn("scenes: presets not read", "err", err)

		return
	}

	byID := map[string]*scenes.Scene{}
	for i := range changed {
		byID[changed[i].ID] = changed[i].Scene
	}

	for i := range presets {
		preset := &presets[i]

		scene, isChanged := byID[preset.Location]
		if preset.Source != sourceScene || !isChanged {
			continue
		}

		switch {
		case scene == nil:
			err = s.backend.RemovePreset(ctx, preset.Slot)
		case scene.Name != preset.Name || scene.Item.Art != preset.Logo:
			err = s.storeScenePreset(ctx, preset)
		default:
			err = nil
		}

		if err != nil {
			s.log.Warn("scenes: preset not changed", "slot", preset.Slot, "err", err)
		}
	}
}

// restoreScenes puts a backup's scenes back, for the household.
func (s *Server) restoreScenes(ctx context.Context, list []scenes.Scene) error {
	err := s.scenes.Restore(list)
	if err != nil {
		return err //nolint:wrapcheck // the store says what failed
	}

	s.followScenes(ctx, nil)

	return nil
}

// presetScene is the scene a preset in presets holds on slot; false when that slot holds
// something else.
func (s *Server) presetScene(slot int, presets []speaker.Preset) (scenes.Scene, bool) {
	for i := range presets {
		if presets[i].Slot == slot && presets[i].Source == sourceScene {
			return s.scenes.Get(presets[i].Location)
		}
	}

	return scenes.Scene{}, false
}
