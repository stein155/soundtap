// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package web

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"time"

	"github.com/stein155/soundtap/app/internal/favorites"
	"github.com/stein155/soundtap/app/internal/podcasts"
	"github.com/stein155/soundtap/app/internal/settings"
	"github.com/stein155/soundtap/app/internal/speaker"
)

// alarmIDBytes is how much randomness an alarm's id holds.
const alarmIDBytes = 4

// errBadAlarm is an alarm this speaker cannot act on; its text is the 400's message.
var errBadAlarm = errors.New("invalid alarm")

func (s *Server) getAlarms(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"alarms": s.settings.Get().WakeAlarms(), "clockSet": s.clockSet(s.wallClock()),
	})
}

// addAlarm stores a new alarm and answers it, with the id and date the speaker gave it.
func (s *Server) addAlarm(w http.ResponseWriter, r *http.Request) {
	s.saveAlarm(w, r, func(alarms []settings.WakeAlarm, alarm *settings.WakeAlarm) ([]settings.WakeAlarm, error) {
		var id [alarmIDBytes]byte

		_, _ = rand.Read(id[:]) // crypto/rand.Read never returns an error

		alarm.ID = hex.EncodeToString(id[:])

		if len(alarms) >= settings.MaxAlarms {
			return nil, settings.ErrTooManyAlarms
		}

		return append(alarms, *alarm), nil
	})
}

// putAlarm replaces one alarm whole.
func (s *Server) putAlarm(w http.ResponseWriter, r *http.Request) {
	alarmID := r.PathValue("id")

	s.saveAlarm(w, r, func(alarms []settings.WakeAlarm, alarm *settings.WakeAlarm) ([]settings.WakeAlarm, error) {
		alarm.ID = alarmID

		i := slices.IndexFunc(alarms, func(a settings.WakeAlarm) bool { return a.ID == alarmID })
		if i < 0 {
			return nil, settings.ErrNoAlarm
		}

		alarms[i] = *alarm

		return alarms, nil
	})
}

// saveAlarm reads the alarm in the request, has put place it in the list, and answers it.
func (s *Server) saveAlarm(
	w http.ResponseWriter, r *http.Request,
	put func([]settings.WakeAlarm, *settings.WakeAlarm) ([]settings.WakeAlarm, error),
) {
	var alarm settings.WakeAlarm

	err := decodeJSONStrict(w, r, favoriteMaxBytes, &alarm)
	if err != nil {
		s.badRequest(w, "valid alarm required", err)

		return
	}

	alarm = alarm.Normalize()
	alarm.Date = s.alarmDate(&alarm)

	err = s.settings.Update(func(next *settings.Settings) error {
		alarms, putErr := put(next.KeptAlarms(), &alarm)
		if putErr != nil {
			return putErr
		}

		checkErr := checkWakeAlarm(&alarm)
		if checkErr != nil {
			return fmt.Errorf("%w: %w", errBadAlarm, checkErr)
		}

		settings.SetWakeAlarms(next, alarms)

		return nil
	})
	if err != nil {
		s.alarmError(w, err)

		return
	}

	if !alarm.Enabled {
		s.dismissAlarmID(r.Context(), alarm.ID)
	}

	writeJSON(w, http.StatusOK, alarm)
}

func (s *Server) delAlarm(w http.ResponseWriter, r *http.Request) {
	alarmID := r.PathValue("id")

	err := s.settings.Update(func(next *settings.Settings) error {
		alarms := next.KeptAlarms()

		kept := slices.DeleteFunc(slices.Clone(alarms), func(a settings.WakeAlarm) bool { return a.ID == alarmID })
		if len(kept) == len(alarms) {
			return settings.ErrNoAlarm
		}

		settings.SetWakeAlarms(next, kept)

		return nil
	})
	if err != nil {
		s.alarmError(w, err)

		return
	}

	s.dismissAlarmID(r.Context(), alarmID)
	w.WriteHeader(http.StatusNoContent)
}

// alarmError answers why an alarm was not changed.
func (s *Server) alarmError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, settings.ErrNoAlarm):
		apiError(w, http.StatusNotFound, err.Error())
	case errors.Is(err, errBadAlarm), errors.Is(err, settings.ErrTooManyAlarms):
		s.badRequest(w, err.Error(), nil)
	default:
		s.fail(w, "alarm not saved", err)
	}
}

// alarmDate is the day an alarm without days goes off: today, or tomorrow once its time has
// passed. Empty for an alarm with days, one that is off, and while the clock is not set.
func (s *Server) alarmDate(alarm *settings.WakeAlarm) string {
	return s.alarmDateIn(s.alarmZone(alarm), alarm)
}

// alarmDateIn is alarmDate with the zone the alarm's time is read in.
func (s *Server) alarmDateIn(zone *time.Location, alarm *settings.WakeAlarm) string {
	now := s.wallClock()
	if len(alarm.Days) > 0 || !alarm.Enabled || !s.clockSet(now) {
		return ""
	}

	local := now.In(zone)
	if local.Format("15:04") >= alarm.Time {
		local = time.Date(local.Year(), local.Month(), local.Day()+1, noonHour, 0, 0, 0, local.Location())
	}

	return local.Format(time.DateOnly)
}

// redateAlarms gives each alarm that goes off once its day again, after the town picked for
// the clock changed in next: the alarm rings the next time its clock time comes in the new
// zone, today, or tomorrow when that time has passed there. Left with the day worked out in
// the old zone, it was switched off as missed without ringing, or rang a day late. An alarm
// without a date has none to move: it goes off the first time its time comes round. So does
// one whose zone changes while the clock is not set: its date goes, as at a save.
func (s *Server) redateAlarms(next *settings.Settings) {
	alarms, moved := next.KeptAlarms(), false

	for i := range alarms {
		if alarm := &alarms[i]; alarm.Date != "" {
			alarm.Date = s.alarmDateIn(s.alarmZoneIn(next.Display.Timezone, alarm), alarm)
			moved = true
		}
	}

	if moved {
		settings.SetWakeAlarms(next, alarms)
	}
}

// noonHour is an hour no clock change skips.
const noonHour = 12

// checkWakeAlarm checks an alarm whole: its own fields, and that the speaker can play what it
// names: what a favorite holds, or a podcast.
func checkWakeAlarm(alarm *settings.WakeAlarm) error {
	err := alarm.Validate()
	if err != nil {
		return err //nolint:wrapcheck // its text is the 400's message
	}

	if alarm.Item == nil {
		return nil
	}

	return checkItem(alarm.Item)
}

// checkItem checks what an alarm or a scene plays: what a favorite holds, or a podcast. A
// show's name is cut to what a preset name holds (fitShowName).
func checkItem(item *speaker.Item) error {
	if item.Source == podcasts.Source {
		item.Name = fitShowName(item.Name)

		return podcastEntry(item.Name, item.Art, item.Location)
	}

	return checkFavorite(favorites.Entry{
		Source: item.Source, Name: item.Name, Location: item.Location, Art: item.Art,
	})
}
