// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package web

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"time"

	"github.com/stein155/soundtap/app/internal/scenes"
)

// scenesEvery is how often a speaker looks whether another one has yet to hear its scenes: one
// that was off, or that joined the household. It asks nothing of the ones that did.
const scenesEvery = 30 * time.Second

// scenesBody is the whole list on its way between two speakers.
type scenesBody struct {
	Scenes []scenes.Record `json:"scenes"`
}

// postScenesSync takes over what another speaker has newer and answers the list that came of
// it, so one request brings both up to date.
func (s *Server) postScenesSync(w http.ResponseWriter, r *http.Request) {
	var body scenesBody

	err := decodeJSON(w, r, scenesMaxBytes, &body)
	if err != nil {
		s.badRequest(w, "valid scenes required", err)

		return
	}

	err = s.takeScenes(r.Context(), body.Scenes)
	if err != nil {
		s.fail(w, "scenes not saved", err)

		return
	}

	writeJSON(w, http.StatusOK, scenesBody{Scenes: s.scenes.Records()})
}

// takeScenes merges another speaker's scenes into the ones here. One this speaker could not
// play, from a newer SoundTap, stays with the speakers that can.
func (s *Server) takeScenes(ctx context.Context, theirs []scenes.Record) error {
	theirs = slices.DeleteFunc(theirs, func(record scenes.Record) bool {
		return record.Scene != nil && checkScene(record.Scene) != nil
	})

	changed, err := s.scenes.Merge(theirs)
	if err != nil {
		return err //nolint:wrapcheck // the store says what failed
	}

	if len(changed) > 0 {
		s.followScenes(context.WithoutCancel(ctx), changed)
	}

	return nil
}

// followScenes brings what depends on the scenes in step after changed: the presets here that
// hold one, and the other speakers.
func (s *Server) followScenes(ctx context.Context, changed []scenes.Record) {
	s.followScenePresets(ctx, changed)
	s.hub.nudge()

	select {
	case s.scenesNews <- struct{}{}:
	default: // the exchange that is waiting takes this change along
	}
}

// runScenes exchanges the scenes with the other speakers until ctx ends.
func (s *Server) runScenes(ctx context.Context, every time.Duration) {
	if s.scenes == nil {
		return
	}

	ticker := time.NewTicker(every)
	defer ticker.Stop()

	told := map[string]uint64{}

	for {
		s.syncScenes(ctx, told)

		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		case <-s.scenesNews:
		}
	}
}

// syncScenes exchanges the scenes with every speaker that has yet to hear them as they are
// now. told is what each was told last; a speaker that went away is told again when it is
// back, which is also how it hears what was deleted meanwhile.
func (s *Server) syncScenes(ctx context.Context, told map[string]uint64) {
	peers := s.peerAddresses(maxDevices)

	for deviceID := range told {
		if peers[deviceID] == "" {
			delete(told, deviceID)
		}
	}

	for deviceID, base := range peers {
		ours := s.scenes.Records()

		now := scenes.Digest(ours)
		if held, heard := told[deviceID]; heard && held == now {
			continue
		}

		err := s.exchangeScenes(ctx, deviceID, base, ours)

		var answered *peerAnswerError
		if err != nil && !errors.As(err, &answered) {
			s.log.Debug("scenes: not exchanged", "device", deviceID, "err", err)

			continue // not there; the next round asks again
		}
		// One on an older SoundTap has no scenes, and is not asked again until these change.
		told[deviceID] = now
	}
}

// exchangeScenes sends the scenes to one speaker and takes over what it has newer.
func (s *Server) exchangeScenes(ctx context.Context, id, base string, ours []scenes.Record) error {
	err := s.peerVerified(ctx, id, base)
	if err != nil {
		return err
	}

	peer := sceneSpeaker{base: base}

	var theirs scenesBody

	err = s.ask(ctx, &peer, http.MethodPost, scenesSyncPath, scenesBody{Scenes: ours}, &theirs)
	if err != nil {
		return err
	}

	return s.takeScenes(ctx, theirs.Scenes)
}
