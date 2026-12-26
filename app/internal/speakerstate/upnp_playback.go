// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package speakerstate

import (
	"context"
	"time"

	"github.com/stein155/soundtap/app/internal/podcasts"
	"github.com/stein155/soundtap/app/internal/speaker"
	"github.com/stein155/soundtap/app/internal/upnp"
)

// localUPnPPlayback tracks a selection from the media browser's own queue.
// Controller-selected tracks keep their AVTransport clock.
type localUPnPPlayback struct {
	active    bool
	ended     bool
	brokeOff  bool // ended by a connection that gave out (EndPlayback)
	duration  time.Duration
	startedAt time.Time
	// podcast is the episode this file is, nil for one from a media server; ask is what was
	// asked for to get it (podcast.go).
	podcast *podcasts.Track
	ask     string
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

	s.origin = speaker.OriginOf(ctx)
	s.applySourceLocked(sourceUPnP, location, name, art)
	s.upnp = localUPnPPlayback{active: true, duration: duration}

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

	err = s.checkSeekLocked(target)
	if err != nil {
		return true, err
	}

	s.startAt = target
	s.upnp.ended, s.upnp.brokeOff = false, false
	s.playGen++
	s.selectionGen++

	if s.playStatus != statePause {
		s.playStatus = stateBuffering
	}

	return true, nil
}

func (s *Speaker) checkSeekLocked(target time.Duration) error {
	if s.upnp.podcast != nil {
		return s.checkPodcastSeekLocked(target)
	}

	if s.upnp.duration == 0 {
		return upnp.ErrNoSeek
	}

	if target < 0 || target >= s.upnp.duration {
		return upnp.ErrSeekTarget
	}

	return nil
}

// captureUPnPPauseLocked keeps the offset for the decoder when the track resumes.
func (s *Speaker) captureUPnPPauseLocked() {
	if s.source == sourceUPnP && s.upnp.active && (s.upnp.duration > 0 || s.upnp.podcast != nil) {
		s.startAt = s.localUPnPPositionLocked()
	}
}

func (s *Speaker) localUPnPPositionLocked() time.Duration {
	if s.upnp.ended && s.upnp.podcast == nil {
		return s.upnp.duration
	}

	position := s.startAt
	if s.playStatus == statePlay {
		position += time.Since(s.upnp.startedAt)
	}

	if s.upnp.duration > 0 && s.upnp.podcast == nil {
		position = min(position, s.upnp.duration)
	}

	return position
}
