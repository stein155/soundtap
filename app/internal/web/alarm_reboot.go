// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package web

import (
	"cmp"
	"context"
	"encoding/json"
	"time"

	"github.com/stein155/soundtap/app/internal/safego"
	"github.com/stein155/soundtap/app/internal/speaker"
)

// The SoundTouch 300 sometimes restarts its bar by itself, which cuts the module's power
// (lpm.Link, the refusal path). What played is started again after it, but an alarm is more
// than what it plays: the level it has reached on its way up, the owner's level to give
// back, the tone that wakes when the music does not. All of that lives in this process. So
// the alarm that rings is written into the reboot's intent (AlarmRun) and goes on from
// there in the next run (ResumeAlarm), and an alarm whose minute came while the bar was
// away goes off late (MissedAlarms).

// alarmToneWithin is how long after it went off an alarm still wakes with the tone when its
// source is gone after a bar reboot. An alarm counts as ringing until standby, which can be
// hours later: by then the owner is up, and beeps at alarmToneVolume would wake nobody.
const alarmToneWithin = time.Hour

// alarmPlays notes of the run that just started what a bar reboot has to know: the source it
// plays, and the soft start it is on if any.
func (s *Server) alarmPlays(ctx context.Context, level alarmLevel) {
	source := ""

	playing, err := s.backend.NowPlaying(ctx)
	if err == nil {
		source = playing.Source
	}

	if level.from >= level.to {
		level = alarmLevel{}
	}

	s.alarmMu.Lock()
	s.alarmPlaying, s.alarmFading = source, level
	s.alarmMu.Unlock()
}

// alarmRun is a ringing alarm as it crosses a bar reboot, in lpm-resume's "alarm".
type alarmRun struct {
	ID      string    `json:"id"`
	Fired   string    `json:"fired,omitempty"` // alarmFired's key: the minute it went off for
	Started time.Time `json:"started"`
	// Raised and From are alarmRaised and alarmRaisedFrom, the level dismissing gives back;
	// Level is alarmLevel, the alarm's own level, and Volume the speaker's at that moment,
	// which differs once somebody set it.
	Raised bool `json:"raised,omitempty"`
	From   int  `json:"from"`
	Level  int  `json:"level"`
	Volume int  `json:"volume"`
	// Plays says the speaker still played Source, the source the alarm started, or that the
	// alarm started none and wakes with the tone alone (ToneOnly). Without it the owner went
	// on to something else, and what plays then is no business of the alarm's tone. Source
	// and ToneOnly go along so the run that goes on can say the same at the next bar reboot.
	Plays    bool   `json:"plays,omitempty"`
	Source   string `json:"source,omitempty"`
	ToneOnly bool   `json:"toneOnly,omitempty"`
	// To and Step are the soft start still to go; To is 0 without one.
	To   int           `json:"to,omitempty"`
	Step time.Duration `json:"step,omitempty"`
}

// AlarmRun is the alarm that rings now, for the intent of a bar reboot; nil when none does.
// It holds alarmMu as a step of the soft start does, so the level and the speaker's volume
// are of one moment.
func (s *Server) AlarmRun(ctx context.Context) json.RawMessage {
	s.alarmMu.Lock()
	defer s.alarmMu.Unlock()

	if s.alarmStop == nil {
		return nil
	}

	volume, err := s.backend.Volume(ctx)
	if err != nil {
		return nil
	}

	playing, err := s.backend.NowPlaying(ctx)
	if err != nil {
		return nil
	}

	run, err := json.Marshal(alarmRun{
		ID: s.alarmRinging, Fired: s.alarmFired[s.alarmRinging], Started: s.alarmStarted,
		Raised: s.alarmRaised, From: s.alarmRaisedFrom, Level: s.alarmLevel, Volume: volume,
		Plays:  s.alarmToneOnly || (s.alarmPlaying != "" && playing.Source == s.alarmPlaying),
		Source: s.alarmPlaying, ToneOnly: s.alarmToneOnly,
		To: s.alarmFading.to, Step: s.alarmFading.step,
	})
	if err != nil {
		return nil
	}

	return run
}

// ResumeAlarm goes on with saved, the run AlarmRun wrote, after the bar reboot. The
// speaker's volume first: the settings file's level is behind an alarm that turns itself
// up. Then replay starts what the alarm played and says whether it did, and the run is as
// it was: the tone waits for what plays, or sounds at once when replay could not start it,
// the soft start climbs on from its level, and dismissing gives the owner's volume back.
// The tone is for an alarm that still played its own source, or had the tone alone, not
// long ago (alarmRun.tone).
// A run that does not read is only replayed, and an alarm that went off since the boot is
// left alone: it is the newer one.
func (s *Server) ResumeAlarm(ctx context.Context, saved json.RawMessage, replay func() bool) {
	run, ok := s.alarmRang(saved)
	if !ok {
		replay()

		return
	}

	s.alarmMu.Lock()
	ringing := s.alarmStop != nil
	s.alarmMu.Unlock()

	if ringing {
		return
	}

	err := s.setUnmuted(speaker.WithOrigin(ctx, "alarm", ""), run.Volume)
	if err != nil {
		s.log.Warn("alarm: could not set the volume after the bar reboot", "err", err)
	}

	fading := alarmLevel{from: run.Level, to: run.To, step: cmp.Or(s.waits.alarmFadeStep, run.Step)}
	actx := s.newAlarmRun(ctx, run.ID)

	s.alarmMu.Lock()
	s.alarmRaised, s.alarmRaisedFrom, s.alarmLevel = run.Raised, run.From, run.Level
	s.alarmStarted, s.alarmFading = run.Started, fading
	s.alarmPlaying, s.alarmToneOnly = run.Source, run.ToneOnly
	s.alarmMu.Unlock()

	// The tone waits for what plays, and not at all when nothing was started.
	wait := time.Duration(0)

	if replay() {
		wait = cmp.Or(s.waits.alarmFallback, alarmFallbackAfter)
	}

	s.log.Info("alarm: goes on after the bar reboot", "id", run.ID, "volume", run.Volume, "to", run.To)
	s.hub.nudge()

	if run.tone(s.wallClock()) {
		safego.Go("alarm.fallback", func() { s.alarmFallback(actx, wait) })
	}

	if fading.from < fading.to && fading.step > 0 {
		safego.Go("alarm.fade", func() { s.alarmFade(actx, fading) })
	}
}

// tone says whether the run still wakes with the tone at now, when what it played stays
// away: it played its own source or had the tone alone, and went off less than
// alarmToneWithin ago. A clock that NTP has not set yet is the one kept at the last boot, a
// little behind: that counts as not long ago.
func (r *alarmRun) tone(now time.Time) bool {
	return r.Plays && now.Sub(r.Started) < alarmToneWithin
}

// alarmRang reads saved, the run AlarmRun wrote, and keeps its claim on the minute it went
// off for, so that minute does not ring twice. It says whether the run reads.
func (s *Server) alarmRang(saved json.RawMessage) (alarmRun, bool) {
	var run alarmRun

	err := json.Unmarshal(saved, &run)
	if err != nil || run.ID == "" {
		s.log.Warn("alarm: the run from before the bar reboot does not read", "err", err)

		return run, false
	}

	if run.Fired != "" {
		s.alarmMu.Lock()
		if s.alarmFired == nil {
			s.alarmFired = map[string]string{}
		}

		s.alarmFired[run.ID] = run.Fired
		s.alarmMu.Unlock()
	}

	return run, true
}

// MissedAlarms lets the alarms go off whose minute came since, while the bar rebooted and
// until NTP had set the clock again: checkAlarm only looks at the minute it is called in.
// The minute of since counts too; an alarm that went off in it before the reboot was either
// one for once, which is off, or is rang, whose claim is kept here whether or not it went on.
func (s *Server) MissedAlarms(ctx context.Context, since time.Time, rang json.RawMessage) {
	if len(rang) > 0 {
		s.alarmRang(rang)
	}

	now := s.wallClock()
	if since.Before(now.Add(-alarmToneWithin)) {
		since = now.Add(-alarmToneWithin)
	}

	// ponytail: a minute at a time; the link asks for a few at most (lpm's lpmResumeWithin).
	for at := since.Truncate(time.Minute); !at.After(now); at = at.Add(time.Minute) {
		s.checkAlarm(ctx, at)
	}
}
