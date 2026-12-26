// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package web

import (
	"cmp"
	"context"
	"fmt"
	"maps"
	"slices"
	"time"

	"github.com/stein155/soundtap/app/internal/safego"
	"github.com/stein155/soundtap/app/internal/settings"
	"github.com/stein155/soundtap/app/internal/speaker"
)

const (
	// firstPlausibleYear is a year before which the clock has not been set since boot.
	firstPlausibleYear = 2020
	// alarmStartTimeout bounds starting the alarm's source, a radio stream included.
	alarmStartTimeout = 12 * time.Second
	// alarmFallbackTimeout bounds playing the fallback sound when the source stays silent.
	alarmFallbackTimeout = 10 * time.Second
)

// The wake-up alarms (ADR 0147). Like the sleep timer it runs on the speaker: an alarm that lives in
// a browser tab only goes off if somebody left a phone awake on the night stand with the
// page open, which is not an alarm.
//
// The check is a poll, not a timer aimed at the next alarm time. A 20-second tick is
// three chances inside every minute, it needs no rescheduling when the alarm, the town
// (and so the zone) or the system clock changes, and it costs one settings read. What
// it does need is a memory of the minute each alarm already acted on, or three ticks would mean
// three alarms.

// alarmEvery is the poll interval. It must stay well under a minute: a tick that lands
// on both sides of the alarm minute and never inside it misses the alarm.
const alarmEvery = 20 * time.Second

// runAlarm checks the alarm every interval until ctx ends.
func (s *Server) runAlarm(ctx context.Context, every time.Duration) {
	if s.settings == nil {
		return
	}

	ticker := time.NewTicker(every)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}

		s.checkAlarm(ctx, s.wallClock())
	}
}

func (s *Server) wallClock() time.Time {
	if s.clock != nil {
		return s.clock()
	}

	return time.Now()
}

// alarmZone is where an alarm's "07:00" is read: the zone of the town picked for the
// standby clock, else the zone of the browser that saved the alarm (a speaker without a
// display has no town), else the system zone (UTC on a rootfs that ships none).
// Loaded zones are cached by name: LoadLocation reads and parses a zoneinfo file, and
// this runs on every tick.
func (s *Server) alarmZone(alarm *settings.WakeAlarm) *time.Location {
	return s.alarmZoneIn(s.settings.Get().Display.Timezone, alarm)
}

// alarmZoneIn is alarmZone with town as the zone of the town picked for the clock.
func (s *Server) alarmZoneIn(town string, alarm *settings.WakeAlarm) *time.Location {
	zone := cmp.Or(town, alarm.Timezone)
	if zone == "" {
		return time.Local
	}

	if cached, ok := s.alarmZones.Load(zone); ok {
		if loc, isLoc := cached.(*time.Location); isLoc {
			return loc
		}
	}

	loc, err := time.LoadLocation(zone)
	if err != nil {
		return time.Local
	}

	s.alarmZones.Store(zone, loc)

	return loc
}

// alarmDue reports whether local -- a tick, in the alarm's zone -- is when the alarm for
// hhmm should go off: inside its minute, or, on the day a clock change skips that
// minute (an alarm at 02:30 on the night summer time starts at 02:00), inside the first
// minute after the jump. The second case is a tick whose minute lies past the alarm
// while the instant one minute earlier lay before it, which on a day without a jump
// cannot happen: consecutive minutes have no whole minute between them. On the night
// the clock goes back the alarm minute happens twice; alarmFired's key keeps that to
// one alarm.
func alarmDue(local time.Time, hhmm string) bool {
	if local.Format("15:04") == hhmm {
		return true
	}

	at := local.Format(time.DateOnly) + " " + hhmm
	prev := local.Add(-time.Minute).Format("2006-01-02 15:04")

	return prev < at && at < local.Format("2006-01-02 15:04")
}

// alarmSlot is the preset an alarm plays: the one it was set to or, once that was cleared,
// the first one stored. The settings page offers the same one.
func alarmSlot(slot int, presets []speaker.Preset) (int, bool) {
	first := 0

	for _, preset := range presets {
		if preset.Slot == slot {
			return slot, true
		}

		if first == 0 || preset.Slot < first {
			first = preset.Slot
		}
	}

	return first, first != 0
}

// alarmToday reports whether alarm goes off on local's day at all: one of its days, or for an
// alarm without days its date. One switched on before the clock was set has no date and goes
// off the first time its time comes round.
func alarmToday(alarm *settings.WakeAlarm, local time.Time) bool {
	if len(alarm.Days) == 0 {
		return alarm.Date == "" || alarm.Date == local.Format(time.DateOnly)
	}

	return slices.Contains(alarm.Days, settings.AlarmDay(local.Weekday()))
}

// alarmsAt sorts out the alarms that are on: the ones to go off now, and the ones for one day
// that is over, which a speaker without power slept through.
func (s *Server) alarmsAt(now time.Time) ([]settings.WakeAlarm, []settings.WakeAlarm) {
	var due, missed []settings.WakeAlarm

	alarms := s.settings.Get().WakeAlarms()
	for i := range alarms {
		alarm := &alarms[i]
		if !alarm.Enabled {
			continue
		}

		local := now.In(s.alarmZone(alarm))

		switch {
		case alarm.Date != "" && alarm.Date < local.Format(time.DateOnly):
			missed = append(missed, *alarm)
		case alarmDue(local, alarm.Time) && alarmToday(alarm, local):
			due = append(due, *alarm)
		default:
		}
	}

	return due, missed
}

// checkAlarm starts the alarm whose minute, in its zone, now is, when that minute has not
// been acted on yet. It reports whether it played. Of several alarms at one time the first
// plays; the others have gone off with it.
//
// The minute is claimed before the presets are read and the alarm played, and the
// lock is not held across that I/O: a tick that comes along meanwhile sees the claim
// and leaves it alone. A failure to read the presets or to play gives the claim back, so
// the next tick inside the same minute tries again; having no presets keeps it, because
// trying again will not store one and the log would only repeat itself.
func (s *Server) checkAlarm(ctx context.Context, now time.Time) bool {
	due, missed := s.alarmsAt(now)
	if len(due) == 0 && len(missed) == 0 {
		return false
	}
	// On a clock NTP has not set, 07:00 is not the owner's, so the alarm would go off at a
	// random hour. Better silent and logged; the app says so at the alarm (clockSet).
	if !s.clockSet(now) {
		// Only for an alarm that is due: one whose day went by stays in the list until the
		// clock is set, and a line for it on every tick would fill the logs.
		if len(due) > 0 {
			s.log.Warn("alarm: the clock is not set; skipped", "now", now)
		}

		return false
	}

	if len(missed) > 0 {
		s.alarmsOff(missed)
	}

	due, unclaim := s.claimAlarms(due, now)
	if len(due) == 0 {
		return false
	}

	started, played := s.ringAlarm(ctx, &due[0])
	if !started {
		unclaim()

		return false
	}

	s.alarmsOff(slices.DeleteFunc(due, func(alarm settings.WakeAlarm) bool { return len(alarm.Days) > 0 }))

	return played
}

// startAlarm starts what alarm plays, at its volume, and keeps the fallback tone ready.
// started is false when it did not get that far and may be tried again; played is false when
// there was nothing to play and the tone wakes instead.
func (s *Server) startAlarm(run context.Context, alarm *settings.WakeAlarm) (bool, bool) {
	// What an alarm plays is no pick of the owner's: a follower in its group's standby
	// stays in the group.
	run = speaker.WithOrigin(run, "alarm", "")

	ctx, cancel := context.WithTimeout(run, alarmStartTimeout)
	defer cancel()

	play, err := s.alarmSource(ctx, alarm)
	if err != nil {
		s.log.Warn("alarm: presets unavailable", "err", err)

		return false, false
	}

	// From the first sound on, until alarmPlays names what it started (AlarmSounds).
	s.alarmStarting.Store(true)
	defer s.alarmStarting.Store(false)

	level := s.alarmVolume(ctx, alarm)

	if play == nil {
		s.log.Warn("alarm: no presets left; the fallback tone wakes instead", "slot", alarm.Slot)
		actx := s.newAlarmRun(run, alarm.ID)

		safego.Go("alarm.fallback", func() {
			if s.alarmSilent(actx, 0) {
				s.alarmToneAlone(actx)
				s.alarmBeep(actx)
			}
		})

		return true, false
	}

	err = play(ctx)
	if err != nil {
		s.log.Warn("alarm: play failed", "slot", alarm.Slot, "err", err)

		return false, false
	}

	s.log.Info("alarm", "time", alarm.Time, "slot", alarm.Slot, "volume", alarm.Volume, "fade", alarm.FadeMinutes)
	s.hub.nudge()
	// What it plays started, which is not the same as the stream playing: without internet
	// it buffers and stays silent. The fallback tone checks after a while.
	actx, wait := s.newAlarmRun(run, alarm.ID), cmp.Or(s.waits.alarmFallback, alarmFallbackAfter)

	safego.Go("alarm.fallback", func() { s.alarmFallback(actx, wait) })

	s.alarmPlays(ctx, level)

	if level.from < level.to {
		safego.Go("alarm.fade", func() { s.alarmFade(actx, level) })
	}

	return true, true
}

// alarmSource is how to start what alarm plays; nil when it is on a preset and there are none.
func (s *Server) alarmSource(ctx context.Context, alarm *settings.WakeAlarm) (func(context.Context) error, error) {
	if alarm.Item != nil {
		return func(ctx context.Context) error {
			return s.backend.PlayItem(ctx, alarm.Item)
		}, nil
	}

	presets, err := s.backend.Presets(ctx)
	if err != nil {
		return nil, fmt.Errorf("read presets: %w", err)
	}

	slot, ok := alarmSlot(alarm.Slot, presets)
	if !ok {
		return nil, nil //nolint:nilnil // no presets is not a failure: the tone wakes
	}

	// An alarm wakes this speaker and no other, at its own volume: of a scene it takes the
	// music.
	if scene, held := s.presetScene(slot, presets); held {
		return func(ctx context.Context) error {
			return s.backend.PlayItem(ctx, &scene.Item)
		}, nil
	}

	return func(ctx context.Context) error {
		return s.backend.PlayPreset(ctx, slot)
	}, nil
}

// claimAlarms marks alarms as gone off at now and returns the ones that had not already,
// with what gives those claims back when the alarm did not start.
func (s *Server) claimAlarms(alarms []settings.WakeAlarm, now time.Time) ([]settings.WakeAlarm, func()) {
	s.alarmMu.Lock()
	defer s.alarmMu.Unlock()

	if s.alarmFired == nil {
		s.alarmFired = map[string]string{}
	}

	before := maps.Clone(s.alarmFired)

	claimed := slices.DeleteFunc(slices.Clone(alarms), func(alarm settings.WakeAlarm) bool {
		// The key carries the alarm's time as well as the date: moving the alarm to later the
		// same morning is a new alarm, not one that already went off.
		key := now.In(s.alarmZone(&alarm)).Format(time.DateOnly) + " " + alarm.Time
		if s.alarmFired[alarm.ID] == key {
			return true
		}

		s.alarmFired[alarm.ID] = key

		return false
	})

	return claimed, func() {
		s.alarmMu.Lock()
		defer s.alarmMu.Unlock()

		for i := range claimed {
			s.alarmFired[claimed[i].ID] = before[claimed[i].ID]
		}
	}
}

// alarmsOff switches off alarms that go off once, after they did or their day went by. One
// the owner changed meanwhile stays as they left it.
func (s *Server) alarmsOff(alarms []settings.WakeAlarm) {
	if len(alarms) == 0 {
		return
	}

	err := s.settings.Update(func(next *settings.Settings) error {
		stored := next.KeptAlarms()

		for i := range stored {
			if slices.ContainsFunc(alarms, func(gone settings.WakeAlarm) bool {
				return gone.ID == stored[i].ID && gone.Time == stored[i].Time && gone.Date == stored[i].Date &&
					len(stored[i].Days) == 0
			}) {
				stored[i].Enabled, stored[i].Date = false, ""
			}
		}

		settings.SetWakeAlarms(next, stored)

		return nil
	})
	if err != nil {
		s.log.Warn("alarm: could not switch off an alarm that goes off once", "err", err)
	}
}

// alarmToneVolume is the fallback tone's level: the tone has one job, which is to wake
// somebody whose music did not start, so it does not depend on the volume left behind.
const alarmToneVolume = 70

// alarmFallbackAfter is how long a started preset gets to reach PLAY_STATE. alarmBeeps
// beeps, alarmBeepEvery apart, then stop: an alarm that never ends is worse than one
// that gives up after a minute.
const alarmFallbackAfter = 45 * time.Second

const alarmBeepEvery = 3 * time.Second

const (
	alarmBeeps = 20
	// AlarmClip is the built-in clip the fallback plays; soundtapd registers it with
	// SetBuiltinClip. Without it there is no fallback, only the log line.
	AlarmClip = "alarm.wav"
)

// newAlarmRun gives one alarm its own lifetime: standby or disabling the alarm ends
// it through dismissAlarm, so a fallback still waiting cannot wake a speaker the user
// already turned off. A newer alarm replaces an older run.
func (s *Server) newAlarmRun(parent context.Context, alarmID string) context.Context {
	ctx, cancel := context.WithCancel(parent)

	s.alarmMu.Lock()
	if s.alarmStop != nil {
		s.alarmStop()
	}

	s.alarmStop, s.alarmRinging = cancel, alarmID
	s.alarmStarted, s.alarmPlaying, s.alarmFading, s.alarmToneOnly = s.wallClock(), "", alarmLevel{}, false
	s.alarmMu.Unlock()

	return ctx
}

// dismissAlarm ends the running alarm's fallback, if any, and gives back the volume
// it changed.
func (s *Server) dismissAlarm(ctx context.Context) {
	s.alarmMu.Lock()
	if s.alarmStop != nil {
		s.alarmStop()
		s.alarmStop = nil
	}

	s.alarmRinging = ""
	raised, from, level := s.alarmRaised, s.alarmRaisedFrom, s.alarmLevel
	s.alarmRaised = false
	s.alarmMu.Unlock()

	if raised {
		// The restore outlives the request or hook that dismissed the alarm.
		restoreCtx := context.WithoutCancel(ctx)

		safego.Go("alarm.restoreVolume", func() { s.restoreAlarmVolume(restoreCtx, from, level) })
	}
}

// dismissAlarmID is dismissAlarm for when the ringing alarm is id: the owner switched it off
// or deleted it. On the second half of a stereo pair it ends there too what it handed the
// leader.
func (s *Server) dismissAlarmID(ctx context.Context, id string) {
	s.dismissOnLeader(ctx, id)

	s.alarmMu.Lock()
	ringing := s.alarmStop != nil && s.alarmRinging == id
	s.alarmMu.Unlock()

	if ringing {
		s.dismissAlarm(ctx)
	}
}

// dismissAlarmGone dismisses the ringing alarm unless it is still one that is on.
func (s *Server) dismissAlarmGone(ctx context.Context) {
	s.alarmMu.Lock()
	ringing := s.alarmRinging
	s.alarmMu.Unlock()

	if !slices.ContainsFunc(s.settings.Get().WakeAlarms(), func(alarm settings.WakeAlarm) bool {
		return alarm.ID == ringing && alarm.Enabled
	}) {
		s.dismissAlarm(ctx)
	}
}

// silentAfter reports whether, after wait, the speaker is still not playing and the alarm
// still runs.
func (s *Server) silentAfter(ctx context.Context, wait time.Duration) bool {
	if wait > 0 {
		timer := time.NewTimer(wait)
		defer timer.Stop()

		select {
		case <-ctx.Done():
			return false
		case <-timer.C:
		}
	}

	playing, err := s.backend.NowPlaying(ctx)
	if err == nil && playing.PlayStatus == "PLAY_STATE" {
		return false
	}

	return ctx.Err() == nil
}

// alarmFallback beeps when, after wait, the speaker is not playing. Pressing power
// (standby) dismisses the alarm and so stops it.
func (s *Server) alarmFallback(ctx context.Context, wait time.Duration) {
	if s.alarmSilent(ctx, wait) {
		s.alarmBeep(ctx)
	}
}

// alarmSilent says whether the fallback tone is due: there is a tone to play and, after
// wait, the speaker is not playing while the alarm still runs.
func (s *Server) alarmSilent(ctx context.Context, wait time.Duration) bool {
	s.audioMu.Lock()
	_, ok := s.builtinClips[AlarmClip]
	s.audioMu.Unlock()

	return ok && s.notifyBase != "" && s.silentAfter(ctx, wait)
}

// alarmToneAlone notes that the alarm of ctx, which started no source, wakes with the tone:
// a bar reboot then keeps the tone for it (alarmRun.ToneOnly). One that found the speaker
// playing never beeped, and has no tone to keep. A run a newer alarm replaced notes nothing.
func (s *Server) alarmToneAlone(ctx context.Context) {
	s.alarmMu.Lock()
	defer s.alarmMu.Unlock()

	if ctx.Err() == nil {
		s.alarmToneOnly = true
	}
}

// alarmBeep is the fallback tone itself.
func (s *Server) alarmBeep(ctx context.Context) {
	s.log.Warn("alarm: nothing is playing; fallback tone")
	// Out of standby first, so that standby during the beeps means somebody pressed power.
	s.backend.Wake(ctx)
	s.alarmWokeInto(ctx)

	for i := range alarmBeeps {
		if i > 0 {
			select {
			case <-ctx.Done():
				return
			case <-time.After(alarmBeepEvery):
			}
		}

		np, err := s.backend.NowPlaying(ctx)
		if err == nil && np.Source == "STANDBY" {
			return
		}

		bctx, cancel := context.WithTimeout(ctx, alarmFallbackTimeout)
		tone := speaker.Notification{
			URL:    s.notifyBase + "/api/speaker/audio/" + AlarmClip,
			Volume: alarmToneVolume,
		}
		err = s.backend.PlayNotification(bctx, tone)

		cancel()

		if err != nil {
			s.log.Warn("alarm: fallback tone failed", "err", err)

			return
		}
	}
}

// alarmWokeInto notes, for the tone of an alarm of ctx that started no source, the source
// Wake put the speaker in: that is the alarm's own while the tone sounds over it
// (AlarmSounds).
func (s *Server) alarmWokeInto(ctx context.Context) {
	playing, err := s.backend.NowPlaying(ctx)
	if err != nil || playing.Source == standbySource {
		return
	}

	s.alarmMu.Lock()
	defer s.alarmMu.Unlock()

	if ctx.Err() == nil && s.alarmToneOnly && s.alarmPlaying == "" {
		s.alarmPlaying = playing.Source
	}
}

// AlarmSounds reports whether the speaker plays what its ringing alarm started, or its tone
// over the source it woke into: an alarm wakes its own room only (ADR 0147). GET /api/now
// says so, which keeps followers parked in a kept group from joining it, and the outputs it
// plays along to hold meanwhile. Another source or standby ends it, also when that source
// comes back later. Another station on the alarm's own source does not.
func (s *Server) AlarmSounds(ctx context.Context) bool {
	ctx, cancel := context.WithTimeout(ctx, backendCallTimeout)
	defer cancel()

	playing, err := s.backend.NowPlaying(ctx)
	if err != nil {
		return s.alarmStarting.Load()
	}

	return s.alarmSoundsFor(playing.Source)
}

// alarmSoundsFor is AlarmSounds for a speaker that plays source.
func (s *Server) alarmSoundsFor(source string) bool {
	if s.alarmStarting.Load() {
		return true
	}

	s.alarmMu.Lock()
	defer s.alarmMu.Unlock()

	return s.alarmStop != nil && s.alarmSoundsLocked(source)
}

// alarmSoundsLocked is alarmSoundsFor with alarmMu held, for a ringing alarm. Once the
// speaker plays another source the alarm's sound is over for good, and a bar reboot no longer
// brings back its tone (AlarmRun). Standby is no other source: it dismisses the alarm, and
// the speaker passes it when a bar reboot resumes the alarm.
func (s *Server) alarmSoundsLocked(source string) bool {
	if s.alarmPlaying != "" && source != "" && source != standbySource && source != s.alarmPlaying {
		s.alarmPlaying, s.alarmToneOnly = "", false
	}

	return s.alarmPlaying != "" || s.alarmToneOnly
}
