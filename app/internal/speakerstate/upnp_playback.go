// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package speakerstate

import (
	"context"
	"time"

	"github.com/stein155/soundtap/app/internal/upnp"
)

// localUPnPPlayback tracks a selection from the media browser's own queue.
// Controller-selected tracks keep their AVTransport clock.
type localUPnPPlayback struct {
	active    bool
	ended     bool
	duration  time.Duration
	startedAt time.Time
}

// SelectUPnP starts a track from the media browser and returns the selection generation
// so a later browse result can attach duration to the same track.
func (s *Speaker) SelectUPnP(ctx context.Context, location, name, art string, duration time.Duration) (uint64, error) {
	err := live(ctx)
	if err != nil {
		return 0, err
	}

	s.lock()
	defer s.unlock()

	s.applySourceLocked(sourceUPnP, location, name, art)
	s.upnp = localUPnPPlayback{active: true, ended: false, duration: duration, startedAt: time.Time{}}

	return s.selectionGen, nil
}

// SetUPnPDuration applies the folder's duration if its selected track is still current.
func (s *Speaker) SetUPnPDuration(gen uint64, duration time.Duration) {
	s.lock()
	defer s.unlock()

	if s.source == sourceUPnP && s.upnp.active && s.selectionGen == gen {
		s.upnp.duration = duration
	}
}

// SeekLocalUPnP handles a seek for the browser's current track. If it is a controller
// track, the caller still needs to ask the renderer.
func (s *Speaker) SeekLocalUPnP(ctx context.Context, target time.Duration) (bool, error) {
	err := live(ctx)
	if err != nil {
		return true, err
	}

	s.lock()
	defer s.unlock()

	if s.source != sourceUPnP {
		return true, upnp.ErrNoSeek
	}

	if !s.upnp.active {
		return false, nil
	}

	if s.upnp.duration == 0 {
		return true, upnp.ErrNoSeek
	}

	if target < 0 || target >= s.upnp.duration {
		return true, upnp.ErrSeekTarget
	}

	s.startAt = target
	s.upnp.ended = false
	s.playGen++
	s.selectionGen++

	if s.playStatus != statePause {
		s.playStatus = stateBuffering
	}

	return true, nil
}

// captureUPnPPauseLocked keeps the offset for the decoder when the track resumes.
func (s *Speaker) captureUPnPPauseLocked() {
	if s.source == sourceUPnP && s.upnp.active && s.upnp.duration > 0 {
		s.startAt = s.localUPnPPositionLocked()
	}
}

func (s *Speaker) localUPnPPositionLocked() time.Duration {
	if s.upnp.ended {
		return s.upnp.duration
	}

	position := s.startAt
	if s.playStatus == statePlay {
		position += time.Since(s.upnp.startedAt)
	}

	if s.upnp.duration > 0 {
		position = min(position, s.upnp.duration)
	}

	return position
}
