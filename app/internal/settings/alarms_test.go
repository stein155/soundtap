// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package settings_test

import (
	"errors"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"

	"github.com/stein155/soundtap/app/internal/settings"
	"github.com/stein155/soundtap/app/internal/speaker"
)

func everyDay() []int { return []int{1, 2, 3, 4, 5, 6, 7} }

// A speaker that had its one alarm keeps it, as one that goes off every day.
func TestTheOneAlarmBecomesTheFirstOfTheList(t *testing.T) {
	t.Parallel()

	old := settings.Settings{Alarm: settings.Alarm{Enabled: true, Time: "06:45", Slot: 3, Timezone: "Europe/Amsterdam"}}
	want := []settings.WakeAlarm{{
		ID: "1", Enabled: true, Time: "06:45", Days: everyDay(), Slot: 3, Timezone: "Europe/Amsterdam",
	}}

	if got := old.WakeAlarms(); !reflect.DeepEqual(got, want) {
		t.Fatalf("alarms = %+v, want %+v", got, want)
	}

	if got := (settings.Settings{}).WakeAlarms(); got == nil || len(got) != 0 {
		t.Fatalf("a speaker without an alarm lists %#v, want an empty list", got)
	}
}

// An older build reads Alarm after a rollback, and an older app sets it: it is the first alarm
// on a preset, and setting it leaves what that app does not know.
func TestTheFirstPresetAlarmStaysTheOneAlarm(t *testing.T) {
	t.Parallel()

	var set settings.Settings

	item := &speaker.Item{Source: "TUNEIN", Name: "Radio 2", Location: "s2", Art: ""}
	settings.SetWakeAlarms(&set, []settings.WakeAlarm{
		{ID: "a", Enabled: true, Time: "06:00", Days: everyDay(), Item: item},
		{ID: "b", Enabled: true, Time: "07:00", Days: []int{1}, Slot: 2, Volume: 12},
	})

	if want := (settings.Alarm{Enabled: true, Time: "07:00", Slot: 2}); set.Alarm != want {
		t.Fatalf("alarm = %+v, want %+v", set.Alarm, want)
	}

	settings.SetFirstAlarm(&set, settings.Alarm{Enabled: true, Time: "08:00", Slot: 5})

	got := set.WakeAlarms()
	if len(got) != 2 || got[1].Time != "08:00" || got[1].Slot != 5 || got[1].Volume != 12 ||
		!reflect.DeepEqual(got[1].Days, []int{1}) {
		t.Fatalf("alarms = %+v", got)
	}

	settings.SetWakeAlarms(&set, got[:1])

	if set.Alarm.Enabled {
		t.Fatal("the alarm of an older build is on without an alarm on a preset")
	}

	settings.SetFirstAlarm(&set, settings.Alarm{Enabled: true, Time: "09:00", Slot: 1})

	if got = set.WakeAlarms(); len(got) != 2 || len(got[1].Days) != 7 || got[1].ID == got[0].ID {
		t.Fatalf("alarms = %+v", got)
	}
}

// An older app sets the alarm it shows, also when an earlier one was added after it: the
// page adds a new alarm at the end of the list.
func TestAnOlderAppSetsTheAlarmItShows(t *testing.T) {
	t.Parallel()

	var set settings.Settings

	settings.SetWakeAlarms(&set, []settings.WakeAlarm{
		{ID: "a", Enabled: true, Time: "07:00", Days: everyDay(), Slot: 1},
		{ID: "b", Enabled: true, Time: "06:00", Days: []int{6, 7}, Slot: 2},
	})

	shown := set.AlarmConfig()
	if shown.Time != "07:00" {
		t.Fatalf("an older app shows %+v, want the alarm at 07:00", shown)
	}

	shown.Time = "07:30"
	settings.SetFirstAlarm(&set, shown)

	for _, alarm := range set.WakeAlarms() {
		if want := map[string]string{"a": "07:30", "b": "06:00"}[alarm.ID]; alarm.Time != want {
			t.Errorf("alarm %s at %s, want %s", alarm.ID, alarm.Time, want)
		}
	}

	if got := set.AlarmConfig().Time; got != "07:30" {
		t.Fatalf("an older app shows the alarm at %s after setting it to 07:30", got)
	}
}

func TestWakeAlarmValidate(t *testing.T) {
	t.Parallel()

	good := settings.WakeAlarm{ID: "a1", Enabled: true, Time: "07:00", Days: []int{1, 7}, Slot: 1, Volume: 10}

	err := good.Validate()
	if err != nil {
		t.Fatal(err)
	}

	for name, change := range map[string]func(*settings.WakeAlarm){
		"time":        func(a *settings.WakeAlarm) { a.Time = "7:00" },
		"slot":        func(a *settings.WakeAlarm) { a.Slot = 0 },
		"both":        func(a *settings.WakeAlarm) { a.Item = &speaker.Item{} },
		"day 0":       func(a *settings.WakeAlarm) { a.Days = []int{0} },
		"day 8":       func(a *settings.WakeAlarm) { a.Days = []int{8} },
		"day twice":   func(a *settings.WakeAlarm) { a.Days = []int{2, 2} },
		"date":        func(a *settings.WakeAlarm) { a.Days, a.Date = nil, "25-12-2026" },
		"volume":      func(a *settings.WakeAlarm) { a.Volume = 101 },
		"fade":        func(a *settings.WakeAlarm) { a.FadeMinutes = settings.MaxAlarmFade + 1 },
		"long name":   func(a *settings.WakeAlarm) { a.Name = strings.Repeat("é", 65) },
		"control":     func(a *settings.WakeAlarm) { a.Name = "a\nb" },
		"no id":       func(a *settings.WakeAlarm) { a.ID = "" },
		"bad id":      func(a *settings.WakeAlarm) { a.ID = "../x" },
		"wrong place": func(a *settings.WakeAlarm) { a.Timezone = "Mars/Olympus" },
		"local":       func(a *settings.WakeAlarm) { a.Timezone = "Local" },
	} {
		bad := good
		change(&bad)

		if bad.Validate() == nil {
			t.Errorf("%s: %+v was accepted", name, bad)
		}
	}
}

func TestValidateAlarmsRefusesTooManyAndTwins(t *testing.T) {
	t.Parallel()

	alarms := make([]settings.WakeAlarm, 0, settings.MaxAlarms+1)
	for i := range settings.MaxAlarms + 1 {
		alarms = append(alarms, settings.WakeAlarm{ID: strconv.Itoa(i), Time: "07:00", Slot: 1})
	}

	err := settings.ValidateAlarms(alarms[:settings.MaxAlarms])
	if err != nil {
		t.Fatal(err)
	}

	if !errors.Is(settings.ValidateAlarms(alarms), settings.ErrTooManyAlarms) {
		t.Fatal("too many alarms were accepted")
	}

	alarms[1].ID = alarms[0].ID
	if settings.ValidateAlarms(alarms[:2]) == nil {
		t.Fatal("two alarms with one id were accepted")
	}
}

// What Get returns shares nothing with the store, and an empty list stays one after a restart:
// the old alarm does not come back.
func TestStoredAlarmsAreCopiesAndStayDeleted(t *testing.T) {
	t.Parallel()

	path := filepath.Join(t.TempDir(), "settings.json")
	store := settings.Open(path)

	err := store.SetAlarm(settings.Alarm{Enabled: true, Time: "07:00", Slot: 1})
	if err != nil {
		t.Fatal(err)
	}

	store.Get().Alarms[0].Days[0] = 9

	if store.Get().Alarms[0].Days[0] != 1 {
		t.Fatal("a caller changed the stored alarm")
	}

	err = store.Update(func(next *settings.Settings) error {
		settings.SetWakeAlarms(next, nil)

		return nil
	})
	if err != nil {
		t.Fatal(err)
	}

	if got := settings.Open(path).Get().WakeAlarms(); len(got) != 0 {
		t.Fatalf("deleted alarms came back: %+v", got)
	}
}
