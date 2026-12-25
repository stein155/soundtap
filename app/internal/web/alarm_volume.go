// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package web

import (
	"context"
	"time"

	"github.com/stein155/soundtap/app/internal/settings"
	"github.com/stein155/soundtap/app/internal/speaker"
)

const (
	// alarmMinVolume is the least an alarm without a volume of its own plays at: a speaker
	// left at 0 must still wake.
	alarmMinVolume = 20
	// alarmFadeStart is where an alarm that starts softly begins.
	alarmFadeStart = 3
	// alarmRestoreTimeout bounds giving back the volume the alarm changed.
	alarmRestoreTimeout = 5 * time.Second
)

// alarmLevel is the volume an alarm starts at, the one it ends at, and how long each step
// between them takes.
type alarmLevel struct {
	from, to int
	step     time.Duration
}

// setUnmuted sets a level that is heard. Volume() keeps reporting the level a muted speaker
// returns to, and only a raise lifts the mute, so the mute is ended outright: not with the
// MUTE key, a toggle that would mute again a speaker someone unmuted in between.
func (s *Server) setUnmuted(ctx context.Context, volume int) error {
	if l, ok := s.backend.(MuteLifter); ok {
		return l.SetUnmutedVolume(ctx, volume) //nolint:wrapcheck // the caller says what it was for
	}

	return s.backend.SetVolume(ctx, volume) //nolint:wrapcheck // as above
}

// alarmVolume sets the volume alarm starts at: its own, or without one the speaker's, raised
// when that is too low to wake anybody. It lasts as long as the alarm: dismissing that puts
// the owner's level back.
func (s *Server) alarmVolume(ctx context.Context, alarm *settings.WakeAlarm) alarmLevel {
	ctx = speaker.WithOrigin(ctx, "alarm", "")

	volume, err := s.backend.Volume(ctx)
	if err != nil {
		return alarmLevel{}
	}

	level := alarmLevel{to: alarm.Volume}
	if level.to == 0 {
		level.to = max(volume, alarmMinVolume)
	}
	// The level it plays at (ADR 0156): the steps and the restore compare the speaker's
	// level with this one.
	level.to = min(level.to, s.volumeTop())

	level.from = level.to
	if alarm.FadeMinutes > 0 && level.to > alarmFadeStart {
		level.from = alarmFadeStart
		level.step = time.Duration(alarm.FadeMinutes) * time.Minute / time.Duration(level.to-level.from)
	}

	if s.waits.alarmFadeStep > 0 {
		level.step = s.waits.alarmFadeStep
	}

	if level.from != volume || muted(s.backend) {
		err = s.setUnmuted(ctx, level.from)
		if err != nil {
			s.log.Warn("alarm: could not set the volume", "err", err)

			return alarmLevel{}
		}
	}

	if level.to == volume && level.from == volume {
		return level
	}

	s.alarmMu.Lock()
	defer s.alarmMu.Unlock()

	// A level someone chose while an earlier alarm rang is the one to go back to.
	if !s.alarmRaised || volume != s.alarmLevel {
		s.alarmRaised, s.alarmRaisedFrom = true, volume
	}

	s.alarmLevel = level.from

	return level
}

// alarmFade turns the alarm up step by step until it is at its volume, is dismissed, or
// someone sets the volume themself.
func (s *Server) alarmFade(ctx context.Context, level alarmLevel) {
	ctx = speaker.WithOrigin(ctx, "alarm", "")

	ticker := time.NewTicker(level.step)
	defer ticker.Stop()

	for next := level.from + 1; next <= level.to; next++ {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}

		if !s.alarmStep(ctx, next) {
			return
		}
	}
}

// alarmStep turns the alarm up to volume and says whether to go on. It holds alarmMu, as
// dismissing does: a step after that would undo the volume dismissing puts back.
func (s *Server) alarmStep(ctx context.Context, volume int) bool {
	s.alarmMu.Lock()
	defer s.alarmMu.Unlock()

	current, err := s.backend.Volume(ctx) // fails once ctx is over
	if err != nil || current != s.alarmLevel || muted(s.backend) {
		return false
	}

	err = s.backend.SetVolume(ctx, volume)
	if err != nil {
		s.log.Warn("alarm: could not turn the volume up", "err", err)

		return false
	}

	s.alarmLevel = volume

	return true
}

// restoreAlarmVolume puts back the volume from before the alarm, unless someone turned the
// speaker up or down from the alarm's level while it rang: then theirs is the one they want.
// It runs on its own goroutine, because standby reaches dismissAlarm on the backend's.
func (s *Server) restoreAlarmVolume(ctx context.Context, from, level int) {
	ctx, cancel := context.WithTimeout(speaker.WithOrigin(ctx, "alarm", ""), alarmRestoreTimeout)
	defer cancel()

	v, err := s.backend.Volume(ctx)
	if err != nil || v != level {
		return
	}

	err = s.backend.SetVolume(ctx, from)
	if err != nil {
		s.log.Warn("alarm: could not restore the volume", "volume", from, "err", err)
	}
}
