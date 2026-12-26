// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package web

import (
	"context"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"time"

	"github.com/stein155/soundtap/app/internal/podcasts"
	"github.com/stein155/soundtap/app/internal/safego"
	"github.com/stein155/soundtap/app/internal/safehttp"
	"github.com/stein155/soundtap/app/internal/speaker"
	"github.com/stein155/soundtap/app/internal/spotify"
	"github.com/stein155/soundtap/app/internal/store"
)

const (
	// presetsTimeout bounds reading the presets.
	presetsTimeout = 5 * time.Second
	// presetWriteTimeout bounds storing or deleting a preset.
	presetWriteTimeout = 8 * time.Second
)

// The speaker's source names.
const (
	sourceTuneIn  = "TUNEIN"
	sourceSpotify = "SPOTIFY"
)

// presets returns the speaker's presets. speakerstate is their one source of truth: the
// store under it is only where it persists them.
func (s *Server) presets(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), presetsTimeout)
	defer cancel()

	stored, err := s.backend.Presets(ctx)
	if err != nil {
		s.fail(w, "read presets", err)

		return
	}
	// A preset stored by a stock app carries the speaker's display icon, a file:// path a
	// browser cannot load.
	for i := range stored {
		if stored[i].Logo == speaker.InternetRadioIcon {
			stored[i].Logo = ""
		}
	}

	s.fillPresetLogos(ctx, stored)
	writeJSON(w, http.StatusOK, stored)
}

// presetArtSetter is a Backend that can give a preset its logo without replacing a preset
// stored meanwhile (speakerstate.Speaker.SetPresetArt).
type presetArtSetter interface {
	SetPresetArt(ctx context.Context, slot int, location, art string) (bool, error)
}

// fillPresetLogos looks up the logo of each TuneIn preset that has none a browser can load
// (stock's presets carry none, or the speaker's display icon) and stores it. Like the
// recent list it runs in the background, once per station per boot: the next read has it.
func (s *Server) fillPresetLogos(ctx context.Context, stored []speaker.Preset) {
	setter, ok := s.backend.(presetArtSetter)
	if !ok || s.tunein == nil {
		return
	}

	for _, preset := range stored {
		if preset.Source != sourceTuneIn || preset.StationID == "" || speaker.OwnStream(preset.StationID) ||
			browserArt(preset.Logo) != "" {
			continue
		}

		if _, tried := s.presetArtTried.LoadOrStore(preset.StationID, true); tried {
			continue
		}

		// The lookup outlives this request: its answer is for the next read.
		lookupCtx := context.WithoutCancel(ctx)

		safego.Go("preset.logo", func() { s.lookUpPresetLogo(lookupCtx, setter, &preset) })
	}
}

func (s *Server) lookUpPresetLogo(ctx context.Context, setter presetArtSetter, preset *speaker.Preset) {
	ctx, done := context.WithTimeout(ctx, recentArtTimeout)
	defer done()

	_, logo := s.tunein.Describe(ctx, preset.StationID)
	if browserArt(logo) == "" {
		return
	}

	_, err := setter.SetPresetArt(ctx, preset.Slot, preset.Location, logo)
	if err != nil {
		s.log.Warn("preset logo not saved", "slot", preset.Slot, "err", err)
	}
}

// presetList is the speaker's presets in the preset-move shape.
func (s *Server) presetList(ctx context.Context) ([]store.Preset, error) {
	presets, err := s.backend.Presets(ctx)
	if err != nil {
		return nil, fmt.Errorf("presets: %w", err)
	}

	out := make([]store.Preset, 0, len(presets))
	for _, p := range presets {
		out = append(out, store.Preset{
			Slot: p.Slot, StationID: p.StationID, Source: p.Source,
			Type: p.Type, Location: p.Location, Name: p.Name, Logo: p.Logo,
		})
	}

	return out, nil
}

// setSpotifyPreset stores a Spotify URI, which is all a Spotify preset holds: no account
// data, no token. The stock cloud mirror has no way to play it, so it is not mirrored.
func (s *Server) setSpotifyPreset(ctx context.Context, w http.ResponseWriter, preset *store.Preset) {
	if !validSpotifyPreset(preset.Location) {
		s.badRequest(w, "valid spotify uri required", nil)

		return
	}

	preset.StationID, preset.Type = "", "uri"

	err := s.backend.StorePreset(ctx, preset.Slot, sourceSpotify, "uri", preset.Location, preset.Name, preset.Logo)
	if err != nil {
		s.fail(w, "save failed", err)

		return
	}

	s.log.Info("store preset", "slot", preset.Slot, "spotify", preset.Location, "name", preset.Name)
	s.hub.nudge()
	writeJSON(w, http.StatusOK, preset)
}

// setPreset stores a NATIVE preset on the speaker (slot 1..6) via /storePreset, so
// it becomes a real preset button — not a disconnected local entry.
func (s *Server) setPreset(w http.ResponseWriter, r *http.Request) {
	slot, ok := slotOf(w, r)
	if !ok {
		return
	}

	var preset store.Preset

	err := decodeJSON(w, r, maxRequestBody, &preset)
	if err != nil {
		s.badRequest(w, "valid stationId required", err)

		return
	}

	preset.Slot = slot

	if preset.Source == podcasts.Source {
		preset.Name = fitShowName(preset.Name)
	}

	err = speaker.CheckPreset(preset.Name, preset.Logo)
	if err != nil {
		s.badRequest(w, err.Error(), nil)

		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), presetWriteTimeout)
	defer cancel()

	if preset.Source == podcasts.Source {
		s.setPodcastPreset(ctx, w, &preset)

		return
	}

	if preset.Source == sourceScene {
		s.setScenePreset(ctx, w, &preset)

		return
	}

	if preset.Source == sourceSpotify {
		s.setSpotifyPreset(ctx, w, &preset)

		return
	}

	if !validStation(r.Context(), preset.StationID) {
		if speaker.OwnStream(preset.StationID) {
			s.badRequest(w, "stream address is not usable", nil)

			return
		}

		s.badRequest(w, "valid stationId required", nil)

		return
	}

	if preset.Logo == "" && !speaker.OwnStream(preset.StationID) {
		lookup, done := context.WithTimeout(ctx, logoLookupTimeout)
		_, preset.Logo = s.tunein.Describe(lookup, preset.StationID) // no logo is fine: the row shows its name

		done()
	}

	loc := speaker.StationLocation(preset.StationID)

	err = s.backend.StorePreset(ctx, slot, sourceTuneIn, "stationurl", loc, preset.Name, preset.Logo)
	if err != nil {
		s.fail(w, "save failed", err)

		return
	}

	s.log.Info("store preset", "slot", slot, "station", safehttp.LogURL(preset.StationID), "name", preset.Name)
	s.hub.nudge()
	writeJSON(w, http.StatusOK, preset)
}

// validSpotifyPreset accepts what a preset key can start: a track, album, artist or
// playlist URI, or Liked Songs.
func validSpotifyPreset(uri string) bool {
	_, _, ok := spotify.ParseURI(uri)

	return ok || uri == spotify.LikedContext
}

// delPreset clears a native preset slot on the speaker.
func (s *Server) delPreset(w http.ResponseWriter, r *http.Request) {
	slot, ok := slotOf(w, r)
	if !ok {
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), presetWriteTimeout)
	defer cancel()

	err := s.backend.RemovePreset(ctx, slot)
	if err != nil {
		s.fail(w, "delete failed", err)

		return
	}

	s.hub.nudge()
	w.WriteHeader(http.StatusNoContent)
}

// playPreset plays the speaker's NATIVE preset for the slot by pressing the
// physical preset key (PRESET_1..6). The speaker stores its own presets (shown via
// GET /api/presets), so this plays exactly what the speaker has — no dependency on the
// local store.
func (s *Server) playPreset(w http.ResponseWriter, r *http.Request) {
	slot, ok := slotOf(w, r)
	if !ok {
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), writeDeadline)
	defer cancel()
	// An empty slot used to answer 200 {"playing":n} while the old source played on. Half of
	// a stereo pair plays its leader's preset, so the leader's list says (once read, which
	// never waits here).
	ps, err := s.backend.Presets(ctx)
	if lead, ok := s.LeaderPresets(ctx); ok {
		ps, err = lead, nil
	}

	if err == nil && !slices.ContainsFunc(ps, func(p speaker.Preset) bool { return p.Slot == slot }) {
		apiError(w, http.StatusNotFound, "preset is empty")

		return
	}

	// The station it replaces goes on the recent list by the preset key itself
	// (speakerstate.Speaker.OnLeave), as when the key is pressed on the speaker. Half of a
	// stereo pair presses only the key, which it hands to its leader from standby as well
	// (ADR 0107): woken first, it played the preset alone on its one side.
	if s.StoresOnLeader() {
		err = s.backend.Key(ctx, "PRESET_"+strconv.Itoa(slot))
	} else {
		err = s.backend.PlayPreset(ctx, slot)
	}

	if err != nil {
		s.fail(w, "play failed", err)

		return
	}

	s.log.Info("play preset", "slot", slot)
	s.hub.nudge() // push the new playback state to browsers at once
	writeJSON(w, http.StatusOK, map[string]int{"playing": slot})
}

func slotOf(w http.ResponseWriter, r *http.Request) (int, bool) {
	slot, err := strconv.Atoi(r.PathValue("slot"))
	if err != nil || slot < 1 || slot > speaker.PresetSlots {
		apiError(w, http.StatusBadRequest, fmt.Sprintf("slot must be 1..%d", speaker.PresetSlots))

		return 0, false
	}

	return slot, true
}

// movePreset swaps two preset slots, which is all "reorder" needs on a six-slot
// grid: the front panel's buttons are physical and fixed, so ordering is only ever
// "put this one where that one is". The swap goes through the backend, as a normal
// store does, so the front panel, the API and the persisted file cannot disagree about
// what is on a button.
func (s *Server) movePreset(w http.ResponseWriter, r *http.Request) {
	var body struct {
		From int `json:"from"`
		To   int `json:"to"`
	}

	err := decodeJSON(w, r, maxRequestBody, &body)
	if err != nil {
		s.badRequest(w, "bad body", err)

		return
	}

	if body.From < 1 || body.From > speaker.PresetSlots || body.To < 1 || body.To > speaker.PresetSlots {
		s.badRequest(w, fmt.Sprintf("slots must be 1..%d", speaker.PresetSlots), nil)

		return
	}

	if body.From == body.To {
		writeJSON(w, http.StatusOK, map[string]any{"status": "ok"})

		return
	}

	presets, err := s.presetList(r.Context())
	if err != nil {
		s.fail(w, "read presets", err)

		return
	}

	occupied := func(p store.Preset) bool { return p.Slot == body.From || p.Slot == body.To }
	if !slices.ContainsFunc(presets, occupied) {
		s.badRequest(w, "both slots are empty", nil)

		return
	}
	// One backend call: both slots change under one lock and in one write.
	err = s.backend.SwapPresets(r.Context(), body.From, body.To)
	if err != nil {
		s.fail(w, "move failed", err)

		return
	}

	s.hub.nudge()
	writeJSON(w, http.StatusOK, map[string]any{"status": "ok"})
}
