// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package speakerstate

import (
	"log/slog"

	"github.com/stein155/soundtap/app/internal/speaker"
)

// Loops that follow the speaker's state (the player, source routing, amp ownership) used
// to poll it every 20 to 50 ms, in standby too: over 200 wakeups a second on a single
// core, each taking the lock (ADR 0056). They now wait on Changed instead.

// playKey is the state those loops act on. Anything else they read either changes
// with one of these fields or they poll for it themselves.
type playKey struct {
	source, playStatus, location, ip string
	volume, bass                     int
	muted                            bool
	selection, playGen               uint64
	transportAck                     int64 // the Wireless Link lamp blinks on a transport key
}

func (s *Speaker) stateKey() playKey {
	return playKey{
		source: s.source, playStatus: s.playStatus, location: s.location, ip: s.IP,
		volume: s.volume, bass: s.bassTarget, muted: s.muted,
		selection: s.selectionGen, playGen: s.playGen, transportAck: s.transportAckUntil.UnixNano(),
	}
}

func (s *Speaker) lock() {
	s.mu.Lock()
	s.lockedKey, s.lockedPodcast = s.stateKey(), s.podcastLocked()
}

func (s *Speaker) unlock() {
	if s.source != s.lockedKey.source {
		s.sourceEpoch++
	}

	was, now, origin, log := s.lockedKey, s.stateKey(), s.origin, s.log
	s.origin = speaker.Origin{}
	volumeMoved := now.volume != was.volume || now.muted != was.muted

	if volumeMoved {
		s.volumeOrigin = origin.Name
	}

	if now.source != was.source || now.selection != was.selection {
		s.sourceOrigin = origin.Name
	}

	moved := now != was
	podcastLeft := s.leftPodcastLocked(&s.lockedPodcast)
	s.mu.Unlock()

	if moved {
		s.sigMu.Lock()
		if s.changed != nil {
			close(s.changed)
			s.changed = nil
		}
		s.sigMu.Unlock()
	}

	if podcastLeft != nil {
		podcastLeft()
	}

	// Last: a log write that stalls must not hold up the loops waiting on Changed.
	if volumeMoved {
		logVolumeChange(log, &was, &now, origin)
	}
}

// Changed returns a channel that is closed at the next change of source, play status,
// location, volume, bass, selection, playback attempt or IP. Take it before reading the
// state, so a change between the read and the wait is not missed.
func (s *Speaker) Changed() <-chan struct{} {
	s.sigMu.Lock()
	defer s.sigMu.Unlock()

	if s.changed == nil {
		s.changed = make(chan struct{})
	}

	return s.changed
}

// logVolumeChange logs one volume or mute change with what it came from, so a jump can be
// traced to the app, a controller, a key or SoundTap itself. Every change of the two
// passes unlock, so none goes unlogged; one without a tagged origin is "internal".
func logVolumeChange(log *slog.Logger, was, now *playKey, origin speaker.Origin) {
	if log == nil {
		log = slog.Default()
	}

	if origin.Name == "" {
		origin.Name = "internal"
	}

	attrs := []any{"from", was.volume, "to", now.volume, "muted", now.muted, "origin", origin.Name}
	if now.muted != was.muted {
		attrs = append(attrs, "was_muted", was.muted)
	}

	if origin.Client != "" {
		attrs = append(attrs, "client", origin.Client)
	}

	log.Info("volume change", attrs...)
}

// SetLog sets the logger volume and mute changes go to; nil is slog.Default.
func (s *Speaker) SetLog(log *slog.Logger) {
	s.lock()
	s.log = log
	s.unlock()
}
