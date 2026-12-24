// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package settings

import (
	"cmp"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/stein155/soundtap/app/internal/speaker"
)

// WakeAlarm is one of the speaker's alarms (ADR 0147). At Time (24-hour "HH:MM", in the zone
// Alarm describes) on each of Days it plays preset Slot, or Item when it has one.
type WakeAlarm struct {
	ID      string `json:"id"`
	Enabled bool   `json:"enabled"`
	Time    string `json:"time"`
	// Days are the days it goes off, 1 for Monday to 7 for Sunday. None is an alarm that
	// goes off once, on Date, and then switches itself off.
	Days []int `json:"days"`
	// Date is the day ("2006-01-02") an alarm without days goes off. The speaker sets it when
	// the alarm is switched on, so one missed in a power cut does not go off a day late.
	Date string        `json:"date,omitempty"`
	Slot int           `json:"slot,omitempty"`
	Item *speaker.Item `json:"item,omitempty"`
	// Volume is what it plays at; 0 leaves the speaker's own level, raised when that is too
	// low to wake anybody.
	Volume int `json:"volume,omitempty"`
	// FadeMinutes is how long it takes to get to Volume; 0 starts there.
	FadeMinutes int    `json:"fadeMinutes,omitempty"`
	Name        string `json:"name,omitempty"`
	Timezone    string `json:"timezone,omitempty"`
}

// The bounds of an alarm and of the list.
const (
	MaxAlarms       = 32
	MaxAlarmFade    = 60 // minutes
	maxAlarmVolume  = 100
	maxAlarmIDBytes = 32
	daysPerWeek     = 7
	dateLayout      = "2006-01-02"
)

// legacyAlarmID is the id of the one alarm a speaker had before it could hold more.
const legacyAlarmID = "1"

// Why an alarm is refused; the text is what the web UI shows.
var (
	// ErrTooManyAlarms refuses an alarm more than MaxAlarms.
	ErrTooManyAlarms = errors.New("too many alarms")
	// ErrNoAlarm is an id no alarm has.
	ErrNoAlarm = errors.New("no such alarm")

	errAlarmID     = errors.New("bad alarm id")
	errAlarmDays   = errors.New("alarm days must be 1..7, each once")
	errAlarmDate   = errors.New("alarm date must be YYYY-MM-DD")
	errAlarmPlays  = errors.New("an alarm plays a preset or an item, not both")
	errAlarmVolume = errors.New("alarm volume must be 0..100")
	errAlarmFade   = errors.New("alarm fadeMinutes must be 0..60")
	errAlarmName   = errors.New("alarm name must be at most 64 characters, without control characters")
)

// maxAlarmNameRunes is the longest alarm name, as for a preset.
const maxAlarmNameRunes = 64

// Normalize puts an alarm in its stored form: the days in order and never null, the text
// trimmed, and no date on an alarm that has days.
func (a WakeAlarm) Normalize() WakeAlarm { //nolint:gocritic // hugeParam: returns a changed copy
	a.Time, a.Name, a.Timezone = strings.TrimSpace(a.Time), strings.TrimSpace(a.Name), strings.TrimSpace(a.Timezone)

	a.Days = append([]int{}, a.Days...)
	slices.Sort(a.Days)

	if len(a.Days) > 0 {
		a.Date = ""
	}

	return a
}

// Validate reports whether a, in its stored form, is an alarm the scheduler can act on. What
// its Item names is the web server's to check: that knows what the speaker plays.
func (a WakeAlarm) Validate() error { //nolint:gocritic // hugeParam: a value receiver, like Alarm's
	slot := a.Slot
	if a.Item != nil {
		if a.Slot != 0 {
			return errAlarmPlays
		}

		slot = 1 // none to check
	}

	err := Alarm{Enabled: a.Enabled, Time: a.Time, Slot: slot, Timezone: a.Timezone}.Validate()
	if err != nil {
		return err
	}

	for i, day := range a.Days {
		if day < 1 || day > daysPerWeek || i > 0 && a.Days[i-1] == day {
			return errAlarmDays
		}
	}

	if a.Date != "" {
		_, err = time.Parse(dateLayout, a.Date)
		if err != nil {
			return errAlarmDate
		}
	}

	return validateAlarmSound(&a)
}

// validateAlarmSound checks an alarm's volume, fade, name and id.
func validateAlarmSound(alarm *WakeAlarm) error {
	switch {
	case alarm.Volume < 0 || alarm.Volume > maxAlarmVolume:
		return errAlarmVolume
	case alarm.FadeMinutes < 0 || alarm.FadeMinutes > MaxAlarmFade:
		return errAlarmFade
	case !utf8.ValidString(alarm.Name) || utf8.RuneCountInString(alarm.Name) > maxAlarmNameRunes ||
		strings.IndexFunc(alarm.Name, unicode.IsControl) >= 0:
		return errAlarmName
	case alarm.ID == "" || len(alarm.ID) > maxAlarmIDBytes || strings.IndexFunc(alarm.ID, notIDRune) >= 0:
		return errAlarmID
	}

	return nil
}

// notIDRune reports a rune an alarm id does not hold.
func notIDRune(r rune) bool {
	return (r < '0' || r > '9') && (r < 'a' || r > 'z')
}

// ValidateAlarms checks a whole list, as a backup carries it.
func ValidateAlarms(alarms []WakeAlarm) error {
	if len(alarms) > MaxAlarms {
		return fmt.Errorf("%w: at most %d", ErrTooManyAlarms, MaxAlarms)
	}

	seen := map[string]bool{}

	for index := range alarms {
		err := alarms[index].Validate()
		if err != nil {
			return err
		}

		if seen[alarms[index].ID] {
			return errAlarmID
		}

		seen[alarms[index].ID] = true
	}

	return nil
}

// AlarmDay is day as WakeAlarm.Days counts it: Monday is 1 and Sunday 7.
func AlarmDay(day time.Weekday) int {
	if day == time.Sunday {
		return daysPerWeek
	}

	return int(day)
}

// everyDay is all of WakeAlarm.Days.
func everyDay() []int { return []int{1, 2, 3, 4, 5, 6, 7} }

// WakeAlarms are the speaker's alarms, earliest first. Settings from before there could be
// more than one hold a single alarm, which went off every day.
//
//nolint:gocritic // hugeParam: a value receiver, as callers read it off the copy Get returns
func (s Settings) WakeAlarms() []WakeAlarm {
	out := cloneAlarms(s.Alarms)
	if s.Alarms == nil {
		out = []WakeAlarm{}

		if s.Alarm.Time != "" {
			old := s.AlarmConfig()
			out = append(out, WakeAlarm{
				ID: legacyAlarmID, Enabled: old.Enabled, Time: old.Time, Days: everyDay(), Slot: old.Slot,
				Timezone: old.Timezone,
			})
		}
	}

	slices.SortStableFunc(out, func(a, b WakeAlarm) int { return cmp.Compare(a.Time, b.Time) })

	return out
}

// KeptAlarms are the speaker's alarms in the order they are stored, which decides the one
// Alarm mirrors: a list saved in that order leaves an older app the alarm it set.
//
//nolint:gocritic // hugeParam: as WakeAlarms
func (s Settings) KeptAlarms() []WakeAlarm {
	if s.Alarms == nil {
		return s.WakeAlarms()
	}

	return cloneAlarms(s.Alarms)
}

// FirstAlarm is the alarm Alarm mirrors, the one an app from before the list shows.
//
//nolint:gocritic // hugeParam: as WakeAlarms
func (s Settings) FirstAlarm() (WakeAlarm, bool) {
	alarms := s.KeptAlarms()

	i := slices.IndexFunc(alarms, onPreset)
	if i < 0 {
		return WakeAlarm{}, false
	}

	return alarms[i], true
}

// SetWakeAlarms replaces the list in next. The first alarm on a preset also stays in Alarm: that is
// what an app from before the list shows and sets, and what an older build reads after a
// rollback.
func SetWakeAlarms(next *Settings, alarms []WakeAlarm) {
	next.Alarms = append([]WakeAlarm{}, alarms...)
	next.Alarm.Enabled = false

	if i := slices.IndexFunc(next.Alarms, onPreset); i >= 0 {
		first := &next.Alarms[i]
		next.Alarm = Alarm{Enabled: first.Enabled, Time: first.Time, Slot: first.Slot, Timezone: first.Timezone}
	}
}

func onPreset(a WakeAlarm) bool { return a.Item == nil } //nolint:gocritic // hugeParam: slices.IndexFunc's shape

// SetFirstAlarm is how an app from before the list saves its one alarm: over the first alarm on
// a preset, whose days and volume it does not know and leaves, or as a new one for every day.
// That is the one Alarm shows, so the list keeps the order it is stored in, not the times'.
func SetFirstAlarm(next *Settings, alarm Alarm) {
	alarms := next.KeptAlarms()

	index := slices.IndexFunc(alarms, onPreset)
	if index < 0 {
		id := legacyAlarmID
		for slices.ContainsFunc(alarms, func(a WakeAlarm) bool { return a.ID == id }) {
			id += legacyAlarmID
		}

		alarms, index = append(alarms, WakeAlarm{ID: id, Days: everyDay()}), len(alarms)
	}

	first := &alarms[index]
	first.Date = "" // the next time its time comes round
	first.Enabled, first.Time, first.Slot, first.Timezone = alarm.Enabled, alarm.Time, alarm.Slot, alarm.Timezone

	SetWakeAlarms(next, alarms)
}

// cloneAlarms is a copy that shares nothing with alarms; nil stays nil.
func cloneAlarms(alarms []WakeAlarm) []WakeAlarm {
	out := slices.Clone(alarms)
	for i := range out {
		out[i].Days = append([]int{}, out[i].Days...)

		if item := out[i].Item; item != nil {
			copied := *item
			out[i].Item = &copied
		}
	}

	return out
}
