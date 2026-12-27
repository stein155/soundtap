// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package speakerstate

import (
	"context"
	"strconv"

	"github.com/stein155/soundtap/app/internal/podcasts"
	"github.com/stein155/soundtap/app/internal/speaker"
)

func (s *Speaker) StorePreset(ctx context.Context, slot int, source, itemType, location, name, art string) error {
	err := live(ctx)
	if err != nil {
		return err
	}

	if slot < 1 || slot > speaker.PresetSlots {
		return errPresetSlot
	}

	err = speaker.CheckPreset(name, art)
	if err != nil {
		return err //nolint:wrapcheck // CheckPreset words it for the client, which shows it as it is.
	}

	return s.savePreset(slot, &Preset{Source: source, Type: itemType, Location: location, Name: name, Art: art})
}

// StorePresetIfEmpty is StorePreset for a slot that holds nothing: it reports false and
// changes nothing when the slot holds a preset, and the check and the write hold presetMu
// together, so a preset the owner stores meanwhile is never replaced.
func (s *Speaker) StorePresetIfEmpty(
	ctx context.Context, slot int, source, itemType, location, name, art string,
) (bool, error) {
	err := live(ctx)
	if err != nil {
		return false, err
	}

	if slot < 1 || slot > speaker.PresetSlots {
		return false, errPresetSlot
	}

	err = speaker.CheckPreset(name, art)
	if err != nil {
		return false, err //nolint:wrapcheck // CheckPreset words it for the caller, which logs it as it is.
	}

	s.presetMu.Lock()
	defer s.presetMu.Unlock()

	s.lock()
	held := s.presets[slot].Location != ""
	s.unlock()

	if held {
		return false, nil
	}

	err = s.savePresetLocked(slot, &Preset{Source: source, Type: itemType, Location: location, Name: name, Art: art})
	if err != nil {
		return false, err
	}

	return true, nil
}

// SetPresetArt gives the preset in slot its artwork while the slot still holds location,
// so a preset the owner changed meanwhile keeps what they chose. It reports whether it did.
func (s *Speaker) SetPresetArt(ctx context.Context, slot int, location, art string) (bool, error) {
	err := live(ctx)
	if err != nil {
		return false, err
	}

	s.presetMu.Lock()
	defer s.presetMu.Unlock()

	s.lock()
	preset, held := s.presets[slot]
	s.unlock()

	if !held || preset.Location != location || preset.Art == art {
		return false, nil
	}

	err = speaker.CheckPreset(preset.Name, art)
	if err != nil {
		return false, err //nolint:wrapcheck // CheckPreset words it for the caller, which logs it as it is.
	}

	preset.Art = art

	err = s.savePresetLocked(slot, &preset)
	if err != nil {
		return false, err
	}

	return true, nil
}

// stationID is the TuneIn id or stream address a preset plays, "" for what is no station. A
// scene's id reads like a TuneIn one.
func (p *Preset) stationID() string {
	if p.Source == speaker.SourceScene {
		return ""
	}

	return stationIDFromLocation(p.Location)
}

// savePreset persists a preset change (nil removes the slot) and only then applies it
// in memory.
func (s *Speaker) savePreset(slot int, preset *Preset) error {
	s.presetMu.Lock()
	defer s.presetMu.Unlock()

	return s.savePresetLocked(slot, preset)
}

// savePresetLocked is savePreset for a caller that holds presetMu.
func (s *Speaker) savePresetLocked(slot int, preset *Preset) error {
	s.lock()
	persist := s.presetChange
	s.unlock()

	if persist != nil {
		var stored *speaker.Preset
		if preset != nil {
			stored = &speaker.Preset{
				Slot: slot, StationID: preset.stationID(), Source: preset.Source, Type: preset.Type,
				Location: preset.Location, Name: preset.Name, Logo: preset.Art,
			}
		}

		err := persist(slot, stored)
		if err != nil {
			return err
		}
	}

	s.lock()

	if preset == nil {
		delete(s.presets, slot)
	} else {
		s.presets[slot] = *preset
	}

	notify := s.onPlayChange
	s.unlock()

	if notify != nil {
		notify()
	}

	return nil
}

// SwapPresets exchanges what two slots hold; an empty slot swaps too, which moves the
// other one. It holds presetMu from the read to the write and persists once, so neither
// an interruption nor another preset writer (a second swap, a held preset key) can lose
// or duplicate a preset. A failed write changes nothing.
func (s *Speaker) SwapPresets(ctx context.Context, slotA, slotB int) error {
	err := live(ctx)
	if err != nil {
		return err
	}

	if slotA < 1 || slotA > speaker.PresetSlots || slotB < 1 || slotB > speaker.PresetSlots {
		return errPresetSlot
	}

	if slotA == slotB {
		return nil
	}

	s.presetMu.Lock()
	defer s.presetMu.Unlock()

	s.lock()
	persist := s.presetSwap
	_, hasA := s.presets[slotA]
	_, hasB := s.presets[slotB]
	s.unlock()

	if !hasA && !hasB {
		return nil
	}

	if persist != nil {
		err := persist(slotA, slotB)
		if err != nil {
			return err
		}
	}

	s.lock()
	first, hasA := s.presets[slotA]
	second, hasB := s.presets[slotB]
	delete(s.presets, slotA)
	delete(s.presets, slotB)

	if hasA {
		s.presets[slotB] = first
	}

	if hasB {
		s.presets[slotA] = second
	}

	notify := s.onPlayChange
	s.unlock()

	if notify != nil {
		notify()
	}

	return nil
}

func (s *Speaker) RemovePreset(ctx context.Context, slot int) error {
	err := live(ctx)
	if err != nil {
		return err
	}

	return s.savePreset(slot, nil)
}

// RememberSpotify records what the web UI just started on Spotify, so the speaker can
// name it and a held preset key can store it. librespot claims the amp a moment later
// (SetSource); if Spotify already owns it, the item applies at once.
func (s *Speaker) RememberSpotify(uri, name, art string) {
	s.lock()

	if s.source == sourceSpotify {
		s.location, s.station, s.art = uri, name, art
		s.spotifyItem = Preset{}
	} else {
		s.spotifyItem = Preset{Source: sourceSpotify, Type: "uri", Location: uri, Name: name, Art: art}
	}

	notify := s.onPlayChange
	s.unlock()

	if notify != nil {
		notify()
	}
}

// FollowSpotify takes over what Spotify really plays after a phone picked something else on
// this speaker: a long press stores that, not what was started here. "" says it
// cannot be stored.
func (s *Speaker) FollowSpotify(uri string) {
	s.lock()
	defer s.unlock()

	if s.source == sourceSpotify && s.location != uri {
		s.location, s.station = uri, ""
	}
}

// SelectedSlot remembers which preset key started playback, even when several
// slots hold the same station. Callers must still match it against the current
// presets and now playing, since the owner can edit a slot during playback.
func (s *Speaker) SelectedSlot() int {
	s.lock()
	defer s.unlock()

	return s.selectedSlot
}

// CanStorePreset reports whether a held preset key would store what plays now. In
// standby nothing plays, so a held key there only plays its preset, as a tap does.
func (s *Speaker) CanStorePreset() bool {
	s.lock()
	storable := s.storableLocked()
	s.unlock()

	return storable || s.leaderStores() != nil
}

// storableLocked: a station, a UPnP item or Spotify with a locator plays. Standby,
// push-only/AUX sources and Spotify started from a phone have no recallable locator.
// Caller holds s.mu.
func (s *Speaker) storableLocked() bool {
	return (s.source == sourceTuneIn || s.source == sourceUPnP || s.source == sourceSpotify) && s.location != ""
}

// StoreCurrentAsPreset saves the currently-playing content to the slot named by key
// ("PRESET_1".."PRESET_6"), mirroring stock's press-and-hold "store". No-op unless a
// storable source (TuneIn or UPnP with a location) is playing. Returns true only
// after durable storage and the in-memory update both succeed.
func (s *Speaker) StoreCurrentAsPreset(key string) (bool, error) {
	slot, ok := presetSlot(key)
	if !ok {
		return false, nil
	}

	// Half of a stereo pair: the leader's preset, from what the pair plays (OnForwardStore).
	if store := s.leaderStores(); store != nil {
		return store(key)
	}

	s.lock()

	if !s.storableLocked() {
		s.unlock()

		return false, nil
	}

	itemType := "stationurl"

	switch s.source {
	case sourceUPnP:
		itemType = "audioItem"
	case sourceSpotify:
		itemType = "uri"
	default: // a station
	}
	// Spotify picked on a phone has no list name here: the track names it. Without either,
	// the station or the address does. The preset must load again at the next start, which
	// refuses a name or a logo CheckPreset refuses.
	name, art := speaker.FitPreset(s.art, s.station, s.track, stationIDFromLocation(s.location), s.location)
	preset := Preset{Source: s.source, Type: itemType, Location: s.location, Name: name, Art: art}

	if s.source == sourceUPnP && s.upnp.podcast != nil {
		// The show, not the file this episode is.
		preset.Source, preset.Type, preset.Location = podcasts.Source, "", s.upnp.ask
	}

	s.unlock()

	err := s.savePreset(slot, &preset)
	if err != nil {
		return false, err
	}

	return true, nil
}

func (s *Speaker) PlayPreset(ctx context.Context, slot int) error {
	err := live(ctx)
	if err != nil {
		return err
	}

	s.lock()
	scene := s.presets[slot].Source == speaker.SourceScene
	s.unlock()

	// A scene wakes the speakers it is for.
	if !scene {
		s.Wake(ctx)
	}

	return s.Key(ctx, "PRESET_"+strconv.Itoa(slot))
}

// StartSpotify wakes the speaker and claims the amp for item, which the app starts on
// Spotify itself, as a Spotify preset does: the speaker shows it loading until librespot
// plays it, and as failed if it never does. The caller sends the load.
func (s *Speaker) StartSpotify(ctx context.Context, item *speaker.Item) error {
	err := live(ctx)
	if err != nil {
		return err
	}

	s.Wake(ctx)

	preset := Preset{Source: sourceSpotify, Type: "", Location: item.Location, Name: item.Name, Art: item.Art}

	s.change(speaker.OriginOf(ctx), nil, func() func() {
		s.spotifyItem = Preset{} // what RememberSpotify kept for librespot's claim is older

		return s.claimSpotifyLocked(&preset, 0)
	})

	return nil
}

// PlayItem wakes the speaker and starts item, which is on no preset, as a preset key starts
// what it holds.
func (s *Speaker) PlayItem(ctx context.Context, item *speaker.Item) error {
	err := live(ctx)
	if err != nil {
		return err
	}

	s.Wake(ctx)

	location := item.Location
	if item.Source == sourceTuneIn {
		location = speaker.StationLocation(location)
	}

	preset := Preset{Source: item.Source, Type: "", Location: location, Name: item.Name, Art: item.Art}

	s.change(speaker.OriginOf(ctx), nil, func() func() { return s.playLocked(&preset, 0) })

	return nil
}
