// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package speakerstate

import (
	"context"
	"strconv"
	"strings"
	"time"

	"github.com/stein155/soundtap/app/internal/podcasts"
	"github.com/stein155/soundtap/app/internal/safego"
	"github.com/stein155/soundtap/app/internal/speaker"
)

// ApplyKey applies a press of a key on the speaker or its remote (e.g. "POWER", "PRESET_3").
func (s *Speaker) ApplyKey(key string) {
	s.pressKey(key, speaker.Origin{Name: "key"}, nil)
}

// WithOrigin is speaker.WithOrigin, for a caller whose speakerstate.Speaker is named speaker.
func WithOrigin(ctx context.Context, name, client string) context.Context {
	return speaker.WithOrigin(ctx, name, client)
}

// ApplyKeyFrom is ApplyKey for a key that comes from elsewhere, origin: the soundbar's
// processor or the adapter's host.
func (s *Speaker) ApplyKeyFrom(origin, key string) {
	s.pressKey(key, speaker.Origin{Name: origin}, nil)
}

// OnForwardKey registers the hook that sends a follower's keys to its leader; standby says
// the key was pressed in standby.
func (s *Speaker) OnForwardKey(fn func(key string, standby bool) bool) {
	s.lock()
	defer s.unlock()

	s.forwardKey = fn
}

// OnForwardStore registers how a follower has its leader store a preset: forwards says
// whether it does now, store asks the leader to store what plays on key and reports
// whether it did. Half of a stereo pair does (ADR 0107): what the pair plays is its
// leader's.
func (s *Speaker) OnForwardStore(forwards func() bool, store func(key string) (bool, error)) {
	s.lock()
	defer s.unlock()

	s.storesOnLeader, s.storeOnLeader = forwards, store
}

// leaderStores is the hook that stores a preset on the leader while this speaker plays
// the group's stream and the leader stores for it, nil otherwise. The check runs outside
// the lock: it reads the settings.
func (s *Speaker) leaderStores() func(key string) (bool, error) {
	s.lock()
	forwards, store, following := s.storesOnLeader, s.storeOnLeader, s.source == sourceMultiroom
	s.unlock()

	if !following || forwards == nil || store == nil || !forwards() {
		return nil
	}

	return store
}

// forwardsKey hands key to the leader while this speaker plays the group's stream, or sits
// in standby, where half of a stereo pair wakes the pair through its leader (the hook
// decides which keys go). The hook runs outside the lock: it is a network call.
func (s *Speaker) forwardsKey(key string) bool {
	s.lock()
	fn, source := s.forwardKey, s.source
	s.unlock()

	standby := source == sourceStandby

	return fn != nil && (source == sourceMultiroom || standby) && fn(key, standby)
}

// TransportAckWindow is how long TransportAck stays true: the length of the single
// blink stock plays, 250 ms dark and 250 ms lit.
const TransportAckWindow = 500 * time.Millisecond

// transportKey reports the keys stock acknowledges on the lamp. Volume and the presets
// are deliberately absent -- they have their own states, and on a box with two lamps
// those states do nothing.
func transportKey(key string) bool {
	switch key {
	case keyPlay, keyPause, keyStop, keyPlayPause, "NEXT_TRACK", "PREV_TRACK", keyMute:
		return true
	}

	return false
}

// Press timing: an empty preset blinks for emptyPresetWindow; transportQueue presses wait
// for a source that is slow to answer.
const (
	emptyPresetWindow = 2 * time.Second
	transportQueue    = 16
)

// pressedOutside does what a key does outside the state lock, and says whether that was
// all: a follower's key goes to the leader (only when forward is set), a transport key
// gets its blink, and a skip goes to the source.
//
//nolint:revive // flag-parameter: forward is whether the press may leave the speaker
func (s *Speaker) pressedOutside(key string, forward bool) bool {
	if forward && s.forwardsKey(key) {
		return true
	}

	if transportKey(key) {
		s.lock()
		s.transportAckUntil = time.Now().Add(TransportAckWindow)
		s.unlock()
	}

	if key == "NEXT_TRACK" || key == "PREV_TRACK" {
		s.skipTrack(key)

		return true
	}

	return false
}

// pressKey presses key. A guard, when there is one, must approve the state the key acts on,
// read under the lock the press holds, and a guarded key is never forwarded to a group's
// leader; it says whether the key was pressed.
func (s *Speaker) pressKey(key string, origin speaker.Origin, guard func(*StatusSnapshot) bool) bool {
	if s.pressedOutside(key, guard == nil) {
		return true
	}

	return s.change(origin, guard, func() func() { return s.keyLocked(key) })
}

// change runs apply, which changes what plays, under the lock, and afterwards the hooks that
// follow from the change. A guard, when there is one, must approve the state first; change
// says whether it did. What apply returns is fired after the lock is released, never under it.
func (s *Speaker) change(origin speaker.Origin, guard func(*StatusSnapshot) bool, apply func() func()) bool {
	var notify func()

	s.lock()

	if status := s.statusLocked(); guard != nil && !guard(&status) {
		s.unlock()

		return false
	}

	s.origin = origin

	volBefore, wasStandby, before := s.outputLocked(), s.source == sourceStandby, s.nowPlayingLocked()
	defer func() {
		volChanged := s.volumeHookLocked(volBefore)
		standby := s.standbyHookLocked(wasStandby)

		leave := s.onLeave
		if s.source == before.Source && s.location == before.Location {
			leave = nil // still on what played: a pause, a volume step, the same preset again
		}

		s.unlock()

		if volChanged != nil {
			volChanged()
		}

		if notify != nil {
			notify()
		}

		if standby != nil {
			standby()
		}

		if leave != nil {
			leave(before) // last: it writes the recent list to flash, which must not hold the key back
		}
	}()

	notify = apply()

	return true
}

// keyLocked does what a key does; the caller holds the lock and fires what it returns
// afterwards.
func (s *Speaker) keyLocked(key string) func() {
	switch key {
	case keyMute, keyVolumeUp, "VOLUME_DOWN":
		return s.volumeKeyLocked(key)
	case keyPause, keyPlay, keyPlayPause, keyStop:
		return s.transportKeyLocked(key)
	case "POWER":
		return s.powerKeyLocked()
	case keyAux, sourceBT, "SOURCE_TOGGLE":
		s.sourceKeyLocked(key)

		return nil
	}

	return s.presetKeyLocked(key)
}

// skipTrack forwards NEXT_TRACK/PREV_TRACK to the transport hook.
// Skips leave the lock: the hook shells out to the source's own control channel,
// and holding the state mutex across that would stall every reader.
func (s *Speaker) skipTrack(key string) {
	s.lock()
	fn, standby := s.transport, s.source == sourceStandby
	s.unlock()

	if fn != nil && !standby {
		_ = fn(key) // the hook logs; a source that cannot skip is not an error here
	}
}

// volumeKeyLocked handles MUTE and the volume buttons; the caller holds the lock.
func (s *Speaker) volumeKeyLocked(key string) func() {
	switch {
	case key == keyMute:
		s.muted = !s.muted
		// Unlike the volume ramp (which repeats while a button is held) this is one
		// discrete event, so pushing it costs nothing and the UI stays honest.
		return s.onPlayChange
	case s.muted && key == keyVolumeUp:
		// Up on a muted speaker only unmutes, back at the level it had: a step from a
		// level the user cannot hear would be a guess. The ramp repeats while a button is
		// held, so only the unmute, one discrete event, is pushed. Down steps the level
		// and stays muted, as SetVolume does for a lower level.
		s.muted = false

		return s.onPlayChange
	case key == keyVolumeUp:
		s.volumeKeys++
		s.volume = clamp(s.volume+1, 0, s.topLocked())
	default:
		s.volumeKeys++
		s.volume = clamp(s.volume-1, 0, s.topLocked())
	}

	return nil
}

// transportKeyLocked handles PLAY/PAUSE/PLAY_PAUSE/STOP; the caller holds the lock.
func (s *Speaker) transportKeyLocked(key string) func() {
	if s.source == sourceStandby {
		return nil
	}

	if again := s.failedAgainLocked(key); again != nil {
		return again
	}

	pause := key == keyPause || key == keyStop || (key == keyPlayPause && s.playStatus != statePause)
	// Radio has nothing to pause: the player stops the stream on PAUSE_STATE and
	// tunes in again on play. Spotify and Bluetooth pause in their own daemon.
	// STOP is the same transition: a stop that only relabelled the state left the
	// stream playing and PLAY unable to undo it.
	switch {
	case pause:
		s.markBluetoothTransportLocked(keyPause)
		s.captureUPnPPauseLocked()
		s.playStatus = statePause
	case s.playStatus == statePause:
		s.markBluetoothTransportLocked(keyPlay)
		s.playStatus = startStatus(s.source)
	case s.playStatus == stateStop && s.failedGen == s.playGen && startStatus(s.source) == stateBuffering:
		// The player gave up on a dropped stream: PLAY tunes in again, as a new selection.
		s.playStatus = stateBuffering
		s.selectionGen++
	default: // already playing or buffering
	}

	action := keyPlay
	if pause {
		action = keyPause
	}

	callback, changed := s.transport, s.onPlayChange

	return func() {
		if changed != nil {
			changed()
		}

		if callback != nil {
			s.queueTransport(func() { _ = callback(action) })
		}
	}
}

func (s *Speaker) markBluetoothTransportLocked(action string) {
	if s.source != sourceBT {
		return
	}

	s.btWaitingForPausedAck = action == keyPause

	if s.btWaitingForPausedAck {
		s.btPausedAt = time.Now()
	}
}

// powerKeyLocked handles POWER; the caller holds the lock.
func (s *Speaker) powerKeyLocked() func() {
	resume := s.powerToggleLocked(true) // same as the CLI `sys power`
	if resume == nil {
		return nil
	}

	changed := s.onPlayChange

	return func() {
		if changed != nil {
			changed()
		}

		resume()
	}
}

// sourceKeyLocked handles the AUX/Bluetooth source keys; the caller holds the lock.
func (s *Speaker) sourceKeyLocked(key string) {
	if s.btPresent != nil && !s.btPresent() {
		key = keyAux // no radio: a tap or a hold of the source key picks AUX
	}

	switch {
	case key == keyAux:
		s.applySourceLocked(sourceAUX, "", sourceAUX, "")
	case key == sourceBT:
		s.applySourceLocked(sourceBT, "", sourceBT, "")
		s.playStatus = stateStop // until bt-source.sh reports A2DP, as below
	case s.source == sourceAUX: // SOURCE_TOGGLE
		s.applySourceLocked(sourceBT, "", sourceBT, "")
		// Picking Bluetooth from the front panel is not a daemon claiming the
		// amp — no phone need be connected yet — so the startStatus reasoning
		// ("push sources are playing by definition") does not apply here. Stay
		// out of PLAY_STATE until bt-source.sh reports a real A2DP connection,
		// which is what lets the panel show "discoverable, waiting for a
		// device" instead of pretending to play silence.
		s.playStatus = stateStop
	default:
		s.applySourceLocked(sourceAUX, "", sourceAUX, "")
	}
}

// presetKeyLocked handles PRESET_1..PRESET_6 and ignores any other key; the caller
// holds the lock.
func (s *Speaker) presetKeyLocked(key string) func() {
	// Play the station stored on that slot, like the firmware does when a preset
	// button is pressed.
	slot, ok := presetSlot(key)
	if !ok {
		return nil
	}

	preset, exists := s.presets[slot]
	if !exists {
		// Empty slot: set a short window so the LED loop can blink amber
		// as visual feedback, matching the stock speaker's behaviour.
		s.emptyPresetUntil, s.emptySlot = time.Now().Add(emptyPresetWindow), slot

		return nil
	}

	return s.playLocked(&preset, slot)
}

// playLocked starts preset; slot is the key it is on, 0 for none. The caller holds the lock.
func (s *Speaker) playLocked(preset *Preset, slot int) func() {
	s.emptyPresetUntil = time.Time{} // clear any pending empty-slot feedback

	if preset.Source == podcasts.Source {
		return s.askPodcastLocked(preset, slot)
	}

	if preset.Source == speaker.SourceScene {
		return s.sceneLocked(preset.Location)
	}

	if preset.Source != sourceSpotify {
		s.applySourceLocked(preset.Source, preset.Location, preset.Name, preset.Art)
		s.selectedSlot = slot

		return nil
	}

	callback := s.onSpotifyPreset
	if callback == nil {
		return nil
	}

	changed, uri := s.claimSpotifyLocked(preset, slot), preset.Location

	return func() {
		changed()
		safego.Go("speakerstate.spotifyPreset", func() { callback(uri) })
	}
}

// claimSpotifyLocked claims the amp for a Spotify load: the old source stops and the
// panel shows it at once, instead of after librespot's ~2 s round trip, and a load that
// never starts can be shown as failed (FailSource). It returns what tells of the change.
// The caller holds the lock.
func (s *Speaker) claimSpotifyLocked(preset *Preset, slot int) func() {
	s.applySourceLocked(sourceSpotify, preset.Location, preset.Name, preset.Art)
	s.selectedSlot = slot
	s.playStatus = stateBuffering // until librespot reports the first track
	changed := s.onPlayChange

	return func() {
		if changed != nil {
			changed()
		}
	}
}

// failedAgainLocked is a transport key on a podcast or a Spotify preset that stopped
// before it played; nil for anything else. The caller holds the lock.
func (s *Speaker) failedAgainLocked(key string) func() {
	if again := s.podcastAgainLocked(key); again != nil {
		return again
	}

	return s.spotifyAgainLocked(key)
}

// spotifyAgainLocked is a transport key on a Spotify preset that could not start: play loads
// it again, as a new selection; pause and stop leave it failed. Nothing plays, so a pause
// would only turn into Spotify playing in silence on the next play. Nil for anything else.
// The caller holds the lock.
func (s *Speaker) spotifyAgainLocked(key string) func() {
	if s.source != sourceSpotify || s.playStatus != stateStop || s.failedGen != s.playGen {
		return nil
	}

	if key == keyPause || key == keyStop {
		return func() {}
	}

	preset := Preset{Source: sourceSpotify, Location: s.location, Name: s.station, Art: s.art}

	return s.playLocked(&preset, s.selectedSlot)
}

// sceneLocked hands a scene to its hook, and has the lamp acknowledge the key: it takes the
// scene a moment to reach this speaker, if it does at all. The caller holds the lock.
func (s *Speaker) sceneLocked(sceneID string) func() {
	callback := s.onScenePreset
	if callback == nil {
		return nil
	}

	s.transportAckUntil = time.Now().Add(TransportAckWindow)

	return func() { safego.Go("speakerstate.scenePreset", func() { callback(sceneID) }) }
}

// presetSlot parses a "PRESET_<n>" key into its slot number.
func presetSlot(key string) (int, bool) {
	rest, ok := strings.CutPrefix(key, "PRESET_")
	if !ok {
		return 0, false
	}

	n, err := strconv.Atoi(rest)
	if err != nil || n < 1 || n > speaker.PresetSlots {
		return 0, false
	}

	return n, true
}

// queueTransport runs f, a play or pause for the source's own control, after the ones
// queued before it. A goroutine each ran a quick pause-then-play the other way round
// (the newest goroutine runs first), leaving the phone paused while the speaker said
// playing. Off the caller's goroutine still: the hook shells out or calls the network. A
// full queue means the source stopped answering; the press is dropped, not blocked on.
func (s *Speaker) queueTransport(task func()) {
	s.transportOnce.Do(func() {
		s.transportQ = make(chan func(), transportQueue)

		safego.Go("speakerstate.transport", func() {
			for f := range s.transportQ {
				f()
			}
		})
	})

	select {
	case s.transportQ <- task:
	default:
	}
}
