// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package web

import (
	"context"
	"errors"
	"net/http"

	"github.com/stein155/soundtap/app/internal/speaker"
	"github.com/stein155/soundtap/app/internal/web/apierror"
)

// factoryReset returns the speaker to a fresh state: presets, preferences and the
// speaker's name go here, and on hardware the callback clears accounts, Bluetooth
// pairings and Wi-Fi as well and restarts into the setup AP. Nothing formats
// persistent storage — the contract in CONTRIBUTING.md forbids it.
//
// Without the callback — the simulator, and the tests — this clears everything that
// lives in the store, which is what "reset" can mean off a speaker.
//
// The body must carry {"confirm":true}. The UI asks first; the flag makes a stray
// POST — a bookmarked URL, a curl with the wrong path — inert.
func (s *Server) factoryReset(w http.ResponseWriter, r *http.Request) {
	// A reset rewrites what an install or update is reading (ADR 0052).
	if !s.fw.TryLock() {
		s.log.Info("factory reset refused", "err", "another speaker operation is in progress")
		apiErrorCode(w, http.StatusConflict, apierror.Busy, "another speaker operation is in progress")

		return
	}
	defer s.fw.Unlock()

	var body struct {
		Confirm bool `json:"confirm"`
	}

	err := decodeJSON(w, r, smallBody, &body)
	if err != nil {
		s.badRequest(w, "bad body", err)

		return
	}

	if !body.Confirm {
		s.badRequest(w, "confirm must be true", nil)

		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), resetDeadline)
	defer cancel()

	for slot := 1; slot <= speaker.PresetSlots; slot++ {
		removeErr := s.backend.RemovePreset(ctx, slot)
		if removeErr != nil {
			s.fail(w, "clear preset failed", removeErr)

			return
		}
	}

	err = s.settings.Reset()
	if err != nil {
		s.fail(w, "clear settings failed", err)

		return
	}

	// A paired client was the previous owner's choice.
	err = s.pairs.clear()
	if err != nil {
		s.fail(w, "clear paired clients failed", err)

		return
	}

	if s.mqtt != nil {
		s.mqtt.Reload() // the bridge was just switched off with everything else
	}

	if s.hardwareReset != nil {
		// The reset removes the history files and restarts the daemon; a save still in
		// flight (a source change, a picture found for an entry, an output's volume, a
		// paired client's lastUsed) must not write the previous owner's back.
		_ = s.CloseHistory()

		err := s.hardwareReset()
		if err != nil {
			s.fail(w, "factory reset failed", err)

			return
		}
	}

	s.log.Warn("factory reset")
	s.hub.nudge()
	writeJSON(w, http.StatusOK, map[string]any{"status": "reset"})
}

// CloseHistory closes the recent list, the favorites, the podcasts, the scenes, the paired
// clients and the outputs, which a factory reset removes: a write after it is refused
// instead of bringing their files back.
func (s *Server) CloseHistory() error {
	if s == nil {
		return nil
	}

	var errs []error
	if s.recentStore != nil {
		errs = append(errs, s.recentStore.Close())
	}

	if s.favoritesStore != nil {
		errs = append(errs, s.favoritesStore.Close())
	}

	if s.podcasts != nil {
		errs = append(errs, s.podcasts.Store().Close())
	}

	if s.scenes != nil {
		errs = append(errs, s.scenes.Close())
	}

	if s.outputs != nil {
		errs = append(errs, s.outputs.Close())
	}

	errs = append(errs, s.pairs.close())

	return errors.Join(errs...)
}
