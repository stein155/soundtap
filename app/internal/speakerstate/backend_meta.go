// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package speakerstate

import (
	"context"
	"strings"
	"time"

	"github.com/stein155/soundtap/app/internal/safego"
	"github.com/stein155/soundtap/app/internal/speaker"
)

// SetTrackMeta updates the now-playing track/artist/cover for an external source that
// carries metadata (Spotify via librespot, later AirPlay). Ignored in standby, or when
// a source is named and no longer owns the amp, so a late metadata event can't paint
// over a source that already switched. Empty fields are left untouched.
func (s *Speaker) SetTrackMeta(ctx context.Context, source, track, artist, art string) error {
	err := live(ctx)
	if err != nil {
		return err
	}

	s.lock()
	defer s.unlock()

	if source == "AIRPLAY" { //nolint:goconst // moved unchanged
		// Latch even if the source hasn't flipped to AIRPLAY yet, so applySourceLocked
		// can restore it the moment it does (F25 first-track race).
		s.pendTrack, s.pendArtist, s.pendArt, s.pendAlbum = track, artist, art, ""
	}

	if source == sourceSpotify && s.source != sourceSpotify {
		s.spotifyPendTrack, s.spotifyPendArtist, s.spotifyPendArt, s.spotifyPendAlbum = track, artist, art, ""
	}

	if s.source == sourceStandby || (source != "" && s.source != source) {
		return nil
	}

	s.track, s.artist, s.album = track, artist, ""
	if art != "" {
		s.art = art
	}
	// Metadata says what plays, not that it plays: Spotify sends it on a track change
	// while paused too, and only a resume (SetPaused) lifts a pause.
	if s.playStatus != statePause && s.source != sourceUPnP && s.source != sourceTuneIn {
		s.playStatus = statePlay
		s.unheard = false
	}

	return nil
}

// SetArt sets the cover of the track source plays, "" for none. Unlike SetTrackMeta, an
// empty art clears the cover: AirPlay sends the artwork apart from the title, and a new
// track without one must not keep the last track's. Ignored in standby or when source no
// longer owns the amp; AirPlay's is latched for the source flip, as SetTrackMeta's is.
func (s *Speaker) SetArt(source, art string) {
	s.lock()
	defer s.unlock()

	if source == "AIRPLAY" {
		s.pendArt = art
	}

	if s.source != sourceStandby && s.source == source {
		s.art = art
	}
}

// SetBluetoothTrack shows the connected phone, as the station, and what it says is playing.
// Unlike SetTrackMeta it leaves the play status alone: a phone keeps naming its track while
// stopped or paused. player is whether the phone offers an AVRCP player, which the transport
// keys need: now playing then says the phone can skip.
func (s *Speaker) SetBluetoothTrack(phone, track, artist, album string, player bool) {
	s.lock()
	defer s.unlock()

	if s.source == sourceBT {
		s.station, s.track, s.artist, s.album, s.phonePlayer = phone, track, artist, album, player
	}
}

// BluetoothStatusChanged handles an AVRCP Status change, never a polled value.
// A local pause waits for the phone to acknowledge it before accepting a resume;
// phones that do not acknowledge can resume after the short stale-event window.
func (s *Speaker) BluetoothStatusChanged(status string) {
	s.lock()

	if s.source != sourceBT {
		s.unlock()

		return
	}

	changed := false

	switch status {
	case "paused", "stopped":
		s.btWaitingForPausedAck = false
	case "playing":
		if s.playStatus == statePause && (!s.btWaitingForPausedAck || time.Since(s.btPausedAt) > 2*time.Second) {
			s.btWaitingForPausedAck = false
			s.playStatus = startStatus(s.source)
			s.positionAt = time.Now()
			changed = true
		}
	default:
	}

	notify := s.onPlayChange
	s.unlock()

	if changed && notify != nil {
		notify()
	}
}

// BluetoothPhoneChanged forgets the pause guard of the phone that played before: the
// guard waits for that phone's acknowledgment, and another phone starts ungated.
func (s *Speaker) BluetoothPhoneChanged() {
	s.lock()
	defer s.unlock()

	s.btPausedAt = time.Time{}
	s.btWaitingForPausedAck = false
}

// SetAlbum names the album of the track SetTrackMeta just set, which cleared the last one.
func (s *Speaker) SetAlbum(source, album string) {
	s.lock()
	defer s.unlock()

	if source == "AIRPLAY" {
		s.pendAlbum = album
	}

	if source == sourceSpotify && s.source != sourceSpotify {
		s.spotifyPendAlbum = album
	}

	if s.source == source {
		s.album = album
	}
}

// SetPaused records that source paused or resumed in its own daemon, after a command
// that the daemon already acknowledged (the web UI's Spotify pause/resume). It is the
// bookkeeping half of the PAUSE/PLAY keys without their transport hook: the command
// has been sent, and sending it a second time from here would only race the first.
// Ignored in standby or when source no longer owns the amp, like SetTrackMeta, and a
// resume only lifts a pause -- it never promotes BUFFERING_STATE to playing.
func (s *Speaker) SetPaused(source string, paused bool) {
	s.setPaused(source, paused, false)
}

// BluetoothDisconnected pauses the source and forgets the previous phone's pause guard.
func (s *Speaker) BluetoothDisconnected() {
	s.setPaused(sourceBT, true, true)
}

//nolint:revive // paused and disconnected describe the two independent source events.
func (s *Speaker) setPaused(source string, paused, disconnected bool) {
	s.lock()

	if source == sourceBT {
		// Only bt-source.sh says a phone's stream plays or ended; a pairing waits paused, with none.
		// The sound heard was that stream's.
		s.btStreaming = !paused
		if paused {
			s.btHeardAt = time.Time{}
		}
	}

	if s.source == sourceStandby || s.source != source {
		s.unlock()

		return
	}

	if disconnected {
		s.btPausedAt = time.Time{}
		s.btWaitingForPausedAck = false
	}

	changed := false

	switch {
	case paused && s.playStatus != statePause:
		// The position stops where the pause found it, not at the last report.
		if s.playStatus == statePlay {
			s.positionMs += int(time.Since(s.positionAt).Milliseconds())
		}

		s.playStatus, changed = statePause, true
	case !paused && s.playStatus == statePause:
		s.playStatus, changed = startStatus(s.source), true

		s.positionAt = time.Now()
		if s.source == sourceBT {
			s.btPausedAt = time.Time{}
			s.btWaitingForPausedAck = false
		}
	default: // already in the state asked for
	}

	notify := s.onPlayChange
	s.unlock()

	if changed && notify != nil {
		notify()
	}
}

// FailSource shows src at location as failed, with why in a few words: a Spotify preset that
// cannot start, paused while it loaded or not. Unlike ReleaseSource it keeps the speaker on,
// as a station or a podcast that does not start does: standby says nothing, and it dismisses
// a ringing alarm before its fallback tone. Another selection since is left alone.
func (s *Speaker) FailSource(src, location, reason string) {
	s.lock()

	if s.source != src || s.location != location {
		s.unlock()

		return
	}

	s.playStatus, s.failedGen, s.failReason = stateStop, s.playGen, reason
	notify := s.onPlayChange
	s.unlock()

	if notify != nil {
		notify()
	}
}

// ReleaseSource is called when an external source stops (AirPlay/BT/Spotify session
// ends). It only acts if src still owns the amp; a late stop cannot clobber a newer source.
//
// Ending an external session goes to standby; it deliberately does not resume
// whatever that session interrupted. Restarting a radio station because someone's
// AirPlay ended is startling — the speaker starts playing on its own, in a room
// the user may have left — and it is what docs/hardware/hardware-test.md checks for.
func (s *Speaker) ReleaseSource(ctx context.Context, src string) error {
	err := live(ctx)
	if err != nil {
		return err
	}

	s.lock()

	if src == sourceSpotify {
		s.spotifyPendTrack, s.spotifyPendArtist, s.spotifyPendArt, s.spotifyPendAlbum = "", "", "", ""
	}

	if s.source != src {
		s.unlock()

		return nil // stale stop — a newer source owns the amp now
	}

	was := s.source == sourceStandby // a "stop" for STANDBY itself is not a transition
	defer func() {
		standby := s.standbyHookLocked(was)
		s.unlock()

		if standby != nil {
			standby()
		}
	}()

	s.source = sourceStandby
	s.releasedAt = time.Now()
	s.lastSource = "" // interrupted source is gone; wake defaults to TuneIn
	s.playStatus = stateStop
	// Leave nothing behind claiming to be playing. /api/now is served from these
	// fields, so a released source used to keep showing the last track, its station
	// name and its cover art next to a speaker that is off.
	s.location, s.station, s.art = "", "", ""
	s.track, s.artist, s.album = "", "", ""
	s.pendTrack, s.pendArtist, s.pendArt, s.pendAlbum = "", "", "", ""
	s.spotifyPendTrack, s.spotifyPendArtist, s.spotifyPendArt, s.spotifyPendAlbum = "", "", "", ""

	return nil
}

// replayableLocked reports whether the current source is one soundtapd can start
// again by itself — a TuneIn station (it has the location) or AUX (always there).
// Every other source needs a phone to push to us, so it cannot be woken into.
func (s *Speaker) replayableLocked() bool {
	return (s.source == sourceTuneIn && s.location != "") || s.source == sourceAUX
}

func (s *Speaker) EnterStandby(ctx context.Context) error {
	return s.enterStandbyIfSource(ctx, "")
}

// SourceSelectionToken identifies one source selection.
type SourceSelectionToken struct{ selection, epoch uint64 }

// SourceSelection captures the source and its selection generation together.
func (s *Speaker) SourceSelection() (string, SourceSelectionToken) {
	s.lock()
	defer s.unlock()

	return s.source, SourceSelectionToken{selection: s.selectionGen, epoch: s.sourceEpoch}
}

// EnterStandbyForSelection leaves a newer source selection untouched.
func (s *Speaker) EnterStandbyForSelection(ctx context.Context, source string, selection SourceSelectionToken) error {
	err := live(ctx)
	if err != nil {
		return err
	}

	s.lock()

	var standby func()

	if s.source == source && s.selectionGen == selection.selection &&
		s.sourceEpoch == selection.epoch && s.source != sourceStandby {
		s.powerToggleLocked(false)
		standby = s.standbyHookLocked(false)
	}

	s.unlock()

	if standby != nil {
		standby()
	}

	return nil
}

// EnterStandbyForSource enters standby only while source remains selected.
func (s *Speaker) EnterStandbyForSource(ctx context.Context, source string) error {
	return s.enterStandbyIfSource(ctx, source)
}

func (s *Speaker) enterStandbyIfSource(ctx context.Context, source string) error {
	err := live(ctx)
	if err != nil {
		return err
	}

	s.lock()

	var standby func()

	if s.source != sourceStandby && (source == "" || s.source == source) {
		s.powerToggleLocked(false)
		standby = s.standbyHookLocked(false)
	}

	s.unlock()

	if standby != nil {
		standby()
	}

	return nil
}

func (s *Speaker) applySourceLocked(source, location, name, art string) {
	s.playGen++ // supersede any in-flight buffering confirmation from the old source
	s.selectionGen++
	s.startAt = 0
	s.upnp = localUPnPPlayback{}

	prev := s.source
	next := orDefault(source, sourceTuneIn)

	if prev != next && (prev == sourceBT || next == sourceBT) {
		s.btPausedAt = time.Time{}
		s.btWaitingForPausedAck = false
	}
	// Joining a group is not a user wake: a follower keeps its own volume (ADR 0013),
	// where the wake floor raised a follower left at 3 to 10 on every follow.
	if prev == sourceStandby && next != sourceMultiroom {
		s.boundWakeVolumeLocked(next)
	}

	s.selectedSlot = 0

	s.source = next
	if fn := s.onBluetoothSelect; fn != nil && s.source == sourceBT && prev != sourceBT {
		safego.Go("speakerstate.bluetoothSelect", func() { fn() })
	}

	s.lastSource = s.source
	s.location = location
	s.station = name
	s.art = art

	s.track, s.artist, s.album, s.phonePlayer = "", "", "", false
	if s.source == "AIRPLAY" && (s.pendTrack != "" || s.pendArtist != "") {
		// Apply metadata that shairport pushed just before this source flip (F25).
		s.track, s.artist, s.album = s.pendTrack, s.pendArtist, s.pendAlbum
		if s.pendArt != "" {
			s.art = s.pendArt
		}
	} else {
		s.pendTrack, s.pendArtist, s.pendArt, s.pendAlbum = "", "", "", "" // drop stale latch off AirPlay
	}

	s.applyPendingSpotifyLocked()

	s.playStatus = startStatus(s.source)
	s.unheard = s.playStatus == stateBuffering
}

// applyPendingSpotifyLocked consumes the first track once the source has been selected.
func (s *Speaker) applyPendingSpotifyLocked() {
	if s.source == sourceSpotify && (s.spotifyPendTrack != "" || s.spotifyPendArtist != "") {
		s.track, s.artist, s.album = s.spotifyPendTrack, s.spotifyPendArtist, s.spotifyPendAlbum
		if s.spotifyPendArt != "" {
			s.art = s.spotifyPendArt
		}
	}

	s.spotifyPendTrack, s.spotifyPendArtist, s.spotifyPendArt, s.spotifyPendAlbum = "", "", "", ""
}

// notifyWindow is how long a notification holds the speaker's state.
const notifyWindow = 8 * time.Second

func (s *Speaker) PlayNotification(ctx context.Context, notice speaker.Notification) error {
	err := live(ctx)
	if err != nil {
		return err
	}

	if strings.TrimSpace(notice.URL) == "" {
		return errNoNotifyURL
	}

	s.lock()
	// No floor: a chime at the listening volume must follow a listener below 10 too. The
	// web API sets its own floor for clips from outside.
	volume := s.volume
	if notice.Volume > 0 {
		volume = clamp(notice.Volume, 1, s.topLocked())
	}

	note := &Notification{
		URL:    notice.URL,
		Volume: volume,
		Artist: notice.Artist,
		Album:  notice.Album,
		Track:  notice.Track,
	}
	s.lastNotification = note
	s.notifyUntil = time.Now().Add(notifyWindow)
	fn := s.onNotify
	s.unlock()

	if fn != nil {
		fn(note) // hand off to the audio arbiter to duck + play the clip
	}

	return nil
}

// OnNotify registers a callback fired for each accepted audio notification, so the
// audio arbiter can duck the current source and play the clip. nil-safe.
func (s *Speaker) OnNotify(fn func(*Notification)) {
	s.lock()
	s.onNotify = fn
	s.unlock()
}

// SetIP updates the speaker's LAN IP (reported by /api/info and used for multiroom
// discovery/grouping). Safe to call concurrently as the network comes and goes.
func (s *Speaker) SetIP(ip string) {
	s.lock()
	s.IP = ip
	s.unlock()
}

// GetIP returns the current LAN IP.
func (s *Speaker) GetIP() string {
	s.lock()
	defer s.unlock()

	return s.IP
}

func stationIDFromLocation(location string) string {
	location = strings.TrimSpace(location)
	if location == "" || speaker.OwnStream(location) {
		return location
	}

	if i := strings.LastIndex(location, "/"); i >= 0 {
		return location[i+1:]
	}

	return location
}
