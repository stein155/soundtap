// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package web

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/stein155/soundtap/app/internal/scenes"
	"github.com/stein155/soundtap/app/internal/settings"
	"github.com/stein155/soundtap/app/internal/speaker"
)

// wakeServer is alarmServer with a list of alarms, in UTC.
func wakeServer(t *testing.T, alarms ...settings.WakeAlarm) (*Server, *countingBackend) {
	t.Helper()

	srv, spk := alarmServer(t, settings.Alarm{Enabled: false, Time: "07:00", Slot: 2, Timezone: ""}, "UTC")
	srv.waits.alarmFallback = time.Hour

	err := srv.settings.Update(func(next *settings.Settings) error {
		settings.SetWakeAlarms(next, alarms)

		return nil
	})
	if err != nil {
		t.Fatal(err)
	}

	return srv, spk
}

// wake is an alarm on preset 2 at 07:00 on days.
func wake(id string, days ...int) settings.WakeAlarm {
	return settings.WakeAlarm{ID: id, Enabled: true, Time: "07:00", Days: days, Slot: 2}
}

// december is 07:00:05 UTC on a day of December 2026; the 21st is a Monday.
func december(day int) time.Time { return time.Date(2026, 12, day, 7, 0, 5, 0, time.UTC) }

func TestAlarmGoesOffOnItsDaysOnly(t *testing.T) {
	t.Parallel()

	srv, spk := wakeServer(t, wake("a", 1, 7))
	for day, want := range map[int]bool{21: true, 22: false, 26: false, 27: true} {
		if got := srv.checkAlarm(context.Background(), december(day)); got != want {
			t.Errorf("%d December: went off = %v, want %v", day, got, want)
		}
	}

	if got := spk.plays(); len(got) != 2 {
		t.Fatalf("plays = %v, want two", got)
	}
}

func TestSeveralAlarmsOnOneDay(t *testing.T) {
	t.Parallel()

	later := wake("b", 1)
	later.Time = "07:30"
	srv, spk := wakeServer(t, wake("a", 1), later, wake("twin", 1))
	ctx := context.Background()

	if !srv.checkAlarm(ctx, december(21)) || srv.checkAlarm(ctx, december(21).Add(20*time.Second)) {
		t.Fatal("two alarms at one time did not go off as one")
	}

	if !srv.checkAlarm(ctx, december(21).Add(30*time.Minute)) {
		t.Fatal("the second alarm of the day did not go off")
	}

	if got := spk.plays(); len(got) != 2 {
		t.Fatalf("plays = %v, want two", got)
	}
}

// An alarm without days goes off once and is then off; one whose day the speaker slept
// through, without power, does not go off a day late.
func TestAlarmWithoutDaysGoesOffOnce(t *testing.T) {
	t.Parallel()

	once, missed, undated := wake("once"), wake("missed"), wake("undated")
	once.Date, missed.Date = "2026-12-22", "2026-12-20"
	undated.Time = "07:30" // switched on before the clock was set

	srv, spk := wakeServer(t, once, missed, undated)
	ctx := context.Background()

	if srv.checkAlarm(ctx, december(21)) {
		t.Fatal("went off on another day than its own")
	}

	if !srv.checkAlarm(ctx, december(22)) || !srv.checkAlarm(ctx, december(22).Add(30*time.Minute)) {
		t.Fatal("did not go off on its day")
	}

	for _, alarm := range srv.settings.Get().WakeAlarms() {
		if alarm.Enabled || alarm.Date != "" {
			t.Errorf("%s is still on: %+v", alarm.ID, alarm)
		}
	}

	if srv.checkAlarm(ctx, december(23)) || len(spk.plays()) != 2 {
		t.Fatalf("plays = %v, want two", spk.plays())
	}
}

func TestAlarmPlaysWhatIsOnNoPreset(t *testing.T) {
	t.Parallel()

	alarm := wake("a", 1)
	alarm.Slot, alarm.Item = 0, &speaker.Item{Source: "TUNEIN", Name: "Radio 5", Location: "s5", Art: ""}
	srv, spk := wakeServer(t, alarm)

	if !srv.checkAlarm(context.Background(), december(21)) {
		t.Fatal("alarm did not go off")
	}

	playing, err := spk.NowPlaying(context.Background())
	if err != nil || playing.Source != "TUNEIN" || playing.Station != "Radio 5" || len(spk.plays()) != 0 {
		t.Fatalf("plays %+v (%v), presets %v", playing, err, spk.plays())
	}
}

// An alarm's own volume holds while it rings: louder or softer than the speaker was, which
// gets its level back.
func TestAlarmPlaysAtItsOwnVolume(t *testing.T) {
	t.Parallel()

	alarm := wake("a", 1)
	alarm.Volume = 12
	srv, spk := wakeServer(t, alarm)
	ctx := context.Background()

	_ = spk.SetVolume(ctx, 40)

	if !srv.checkAlarm(ctx, december(21)) {
		t.Fatal("alarm did not go off")
	}

	if v, _ := spk.Volume(ctx); v != 12 {
		t.Fatalf("volume = %d, want the alarm's 12", v)
	}

	err := srv.enterStandby(ctx)
	if err != nil {
		t.Fatal(err)
	}

	eventually(t, "the old volume", func() bool {
		v, _ := spk.Volume(ctx)

		return v == 40
	})
}

// An alarm that starts softly gets to its volume, and stops where someone sets it.
func TestAlarmStartsSoftly(t *testing.T) {
	t.Parallel()

	for name, turnTo := range map[string]int{"left alone": 0, "turned down": 1} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			alarm := wake("a", 1)
			alarm.Volume, alarm.FadeMinutes = 9, 5
			srv, spk := wakeServer(t, alarm)
			ctx := context.Background()

			srv.waits.alarmFadeStep = 5 * time.Millisecond
			if turnTo > 0 {
				srv.waits.alarmFadeStep = time.Hour // the test steps itself
			}

			_ = spk.SetVolume(ctx, 40)

			if !srv.checkAlarm(ctx, december(21)) {
				t.Fatal("alarm did not go off")
			}

			if turnTo == 0 {
				eventually(t, "the alarm's volume", func() bool {
					v, _ := spk.Volume(ctx)

					return v == 9
				})

				return
			}

			if v, _ := spk.Volume(ctx); v != alarmFadeStart {
				t.Fatalf("starts at %d, want %d", v, alarmFadeStart)
			}

			if !srv.alarmStep(ctx, alarmFadeStart+1) {
				t.Fatal("did not turn up")
			}

			_ = spk.SetVolume(ctx, turnTo)

			if srv.alarmStep(ctx, alarmFadeStart+2) {
				t.Fatal("turned up over a level somebody set")
			}
		})
	}
}

// An alarm waits for a clock NTP has set, and the app has to be able to say so: the settings
// and the list of alarms tell whether the clock is one the alarms go by.
func TestTheAPISaysWhetherTheAlarmsHaveAClock(t *testing.T) {
	t.Parallel()

	srv, _ := wakeServer(t, wake("a"))
	handler := srv.Handler()

	for _, tcase := range []struct {
		now    time.Time
		synced bool
		want   bool
	}{
		{december(21), true, true},
		{december(21), false, false},
		{time.Date(2015, 1, 1, 7, 0, 0, 0, time.UTC), true, false},
	} {
		srv.clock = func() time.Time { return tcase.now }
		srv.clockSync = func() bool { return tcase.synced }

		for _, path := range []string{"/api/settings", "/api/alarms"} {
			var got struct {
				ClockSet *bool `json:"clockSet"`
			}

			rec := radioDo(t, handler, http.MethodGet, path, "")

			err := json.Unmarshal(rec.Body.Bytes(), &got)
			if err != nil {
				t.Fatal(err)
			}

			if got.ClockSet == nil || *got.ClockSet != tcase.want {
				t.Errorf("%s in %d, synced %v: clockSet = %v, want %v",
					path, tcase.now.Year(), tcase.synced, got.ClockSet, tcase.want)
			}
		}
	}
}

func TestAlarmAPI(t *testing.T) {
	t.Parallel()

	srv, _ := wakeServer(t)
	srv.clock = func() time.Time { return december(21) }
	handler := srv.Handler()

	call := func(method, path, body string, want int) settings.WakeAlarm {
		t.Helper()

		rec := radioDo(t, handler, method, path, body)
		if rec.Code != want {
			t.Fatalf("%s %s %s = %d %s, want %d", method, path, body, rec.Code, rec.Body, want)
		}

		var alarm settings.WakeAlarm

		if want == http.StatusOK {
			err := json.Unmarshal(rec.Body.Bytes(), &alarm)
			if err != nil {
				t.Fatal(err)
			}
		}

		return alarm
	}

	// Its time is still to come today, or passed.
	later := call(http.MethodPost, "/api/alarms", `{"enabled":true,"time":"08:00","slot":2}`, http.StatusOK)
	passed := call(http.MethodPost, "/api/alarms", `{"enabled":true,"time":"06:00","slot":2}`, http.StatusOK)

	if later.Date != "2026-12-21" || passed.Date != "2026-12-22" || later.ID == "" || later.ID == passed.ID {
		t.Fatalf("stored %+v and %+v", later, passed)
	}

	changed := call(http.MethodPut, "/api/alarms/"+later.ID,
		`{"enabled":true,"time":"08:15","days":[5,1],"slot":2,"volume":16,"fadeMinutes":5,`+
			`"name":" Werk "}`, http.StatusOK)
	if changed.ID != later.ID || changed.Date != "" || changed.Name != "Werk" || changed.Days[0] != 1 {
		t.Fatalf("changed = %+v", changed)
	}

	for _, bad := range []string{
		`{}`, `{"enabled":true,"time":"08:00"}`, `{"enabled":true,"time":"08:00","slot":2,"days":[8]}`,
		`{"enabled":true,"time":"08:00","slot":2,"snooze":true}`,
		`{"enabled":true,"time":"08:00","item":{"source":"AUX","name":"x","location":"y","art":""}}`,
	} {
		call(http.MethodPost, "/api/alarms", bad, http.StatusBadRequest)
	}

	call(http.MethodPut, "/api/alarms/none", `{"enabled":true,"time":"08:00","slot":2}`, http.StatusNotFound)
	call(http.MethodDelete, "/api/alarms/none", "", http.StatusNotFound)
	call(http.MethodDelete, "/api/alarms/"+passed.ID, "", http.StatusNoContent)

	if got := srv.settings.Get().WakeAlarms(); len(got) != 1 || got[0].ID != later.ID {
		t.Fatalf("alarms = %+v", got)
	}

	for range settings.MaxAlarms - 1 {
		call(http.MethodPost, "/api/alarms", `{"enabled":false,"time":"08:00","slot":2}`, http.StatusOK)
	}

	call(http.MethodPost, "/api/alarms", `{"enabled":false,"time":"08:00","slot":2}`, http.StatusBadRequest)
}

// An alarm that goes off once keeps the day it was given when it was saved. When the owner
// then picks another town for the clock, that day is worked out again: the alarm rings the
// next time its clock time comes in the new zone. Left as it was, the day could already be
// over there, and the alarm was switched off without ringing, or it rang a day late.
func TestAnAlarmForOnceMovesWithTheSpeakersZone(t *testing.T) {
	t.Parallel()

	for _, move := range []struct {
		zone string
		now  time.Time // when the zone changes; the speaker's zone was UTC
		was  string
		want string
		ring time.Time // 07:00 in the new zone on the day wanted
	}{
		// 23:00 in UTC, 08:00 the next morning in Tokyo: 07:00 has passed there.
		{
			"Asia/Tokyo", time.Date(2026, 12, 21, 23, 0, 0, 0, time.UTC), "2026-12-22", "2026-12-23",
			time.Date(2026, 12, 22, 22, 0, 5, 0, time.UTC),
		},
		// 08:00 in UTC, midnight in Los Angeles: 07:00 is still to come there today.
		{
			"America/Los_Angeles", time.Date(2026, 12, 22, 8, 0, 0, 0, time.UTC), "2026-12-23", "2026-12-22",
			time.Date(2026, 12, 22, 15, 0, 5, 0, time.UTC),
		},
	} {
		srv, _ := wakeServer(t, wake("days", 6, 7), settings.WakeAlarm{ID: "off", Time: "07:00", Slot: 2})
		srv.clock = func() time.Time { return move.now }
		handler := srv.Handler()

		rec := radioDo(t, handler, http.MethodPost, "/api/alarms", `{"enabled":true,"time":"07:00","slot":2}`)
		if rec.Code != http.StatusOK {
			t.Fatalf("POST /api/alarms = %d %s", rec.Code, rec.Body)
		}

		once := func() settings.WakeAlarm {
			for _, alarm := range srv.settings.Get().WakeAlarms() {
				if alarm.Enabled && len(alarm.Days) == 0 {
					return alarm
				}
			}

			t.Fatal("the alarm that goes off once is gone")

			return settings.WakeAlarm{}
		}

		if got := once().Date; got != move.was {
			t.Fatalf("%s: saved for %q, want %q", move.zone, got, move.was)
		}

		body := `{"display":{"clockOff":false,"hour12":false,"timezone":"` + move.zone + `"}}`
		if rec = radioDo(t, handler, http.MethodPut, "/api/settings", body); rec.Code != http.StatusOK {
			t.Fatalf("PUT /api/settings = %d %s", rec.Code, rec.Body)
		}

		if got := once().Date; got != move.want {
			t.Errorf("%s: after the zone changed it is for %q, want %q", move.zone, got, move.want)
		}

		for _, alarm := range srv.settings.Get().WakeAlarms() {
			if alarm.ID != once().ID && alarm.Date != "" {
				t.Errorf("%s: alarm %q got the date %q", move.zone, alarm.ID, alarm.Date)
			}
		}

		if !srv.checkAlarm(context.Background(), move.ring) {
			t.Errorf("%s: it did not ring at 07:00 there on %s", move.zone, move.want)
		}
	}
}

// Switching off or deleting the alarm that rings dismisses it; another one does not.
func TestAlarmAPIDismissesTheRingingAlarm(t *testing.T) {
	t.Parallel()

	for _, method := range []string{http.MethodPut, http.MethodDelete} {
		srv, _ := wakeServer(t, wake("a", 1), wake("b", 2))
		handler := srv.Handler()
		run := srv.newAlarmRun(context.Background(), "a")

		const off = `{"enabled":false,"time":"07:00","days":[1],"slot":2}`

		radioDo(t, handler, method, "/api/alarms/b", off)

		if run.Err() != nil {
			t.Fatalf("%s of another alarm dismissed the one that rings", method)
		}

		radioDo(t, handler, method, "/api/alarms/a", off)

		if run.Err() == nil {
			t.Fatalf("%s of the ringing alarm did not dismiss it", method)
		}
	}
}

// An older app switches off the one alarm it knows; another alarm that rings goes on.
func TestOlderAppSwitchingOffItsAlarmLeavesAnotherRinging(t *testing.T) {
	t.Parallel()

	srv, _ := wakeServer(t, wake("a", 1), wake("b", 2))
	handler := srv.Handler()
	off := `{"alarm":{"enabled":false}}`

	run := srv.newAlarmRun(context.Background(), "b")

	if rec := radioDo(t, handler, http.MethodPut, "/api/settings", off); rec.Code != http.StatusOK {
		t.Fatalf("PUT /api/settings = %d %s", rec.Code, rec.Body)
	}

	if run.Err() != nil {
		t.Fatal("switching off the alarm of an older app dismissed another alarm that rings")
	}

	srv, _ = wakeServer(t, wake("a", 1), wake("b", 2))
	run = srv.newAlarmRun(context.Background(), "a")

	radioDo(t, srv.Handler(), http.MethodPut, "/api/settings", off)

	if run.Err() == nil {
		t.Fatal("switching off the alarm that rings did not dismiss it")
	}
}

// An alarm that goes off once is switched off as it starts ringing. An older app setting its
// own alarm leaves it ringing all the same.
func TestOlderAppSettingItsAlarmLeavesAOneOffRinging(t *testing.T) {
	t.Parallel()

	once := settings.WakeAlarm{ID: "b", Enabled: false, Time: "06:00", Slot: 2}
	srv, _ := wakeServer(t, wake("a", 1), once)
	run := srv.newAlarmRun(context.Background(), "b")

	body := `{"alarm":{"enabled":true,"time":"07:30","slot":2}}`
	if rec := radioDo(t, srv.Handler(), http.MethodPut, "/api/settings", body); rec.Code != http.StatusOK {
		t.Fatalf("PUT /api/settings = %d %s", rec.Code, rec.Body)
	}

	if run.Err() != nil {
		t.Fatal("an older app setting its own alarm dismissed the one that goes off once")
	}
}

// What an older app shows stays the alarm it set when the new app changes another one, even
// one that goes off earlier.
func TestOlderAppKeepsItsAlarmWhenAnotherChanges(t *testing.T) {
	t.Parallel()

	weekend := settings.WakeAlarm{ID: "b", Enabled: true, Time: "06:00", Days: []int{6, 7}, Slot: 2}
	srv, _ := wakeServer(t, wake("a", 1), weekend)

	body := `{"enabled":true,"time":"06:00","days":[6,7],"slot":2,"volume":30}`
	if rec := radioDo(t, srv.Handler(), http.MethodPut, "/api/alarms/b", body); rec.Code != http.StatusOK {
		t.Fatalf("PUT /api/alarms/b = %d %s", rec.Code, rec.Body)
	}

	if shown := srv.settings.Get().AlarmConfig(); shown.Time != "07:00" {
		t.Fatalf("an older app shows the alarm at %s, want its own at 07:00", shown.Time)
	}
}

// Of a scene on a preset an alarm takes the music, for this speaker alone.
func TestAlarmOnASceneWakesThisSpeakerOnly(t *testing.T) {
	t.Parallel()

	srv, spk := wakeServer(t, wake("a", 1))
	ctx := context.Background()

	kept, err := srv.scenes.Add(&scenes.Scene{
		ID: "", Name: "Party",
		Item:  speaker.Item{Source: "TUNEIN", Name: "538", Location: "s6712", Art: ""},
		Rooms: []scenes.Room{{ID: "ELSEWHERE", Name: "Attic", Volume: 90}},
	})
	if err != nil {
		t.Fatal(err)
	}

	err = spk.StorePreset(ctx, 2, sourceScene, sceneType, kept.ID, kept.Name, "")
	if err != nil {
		t.Fatal(err)
	}

	if !srv.checkAlarm(ctx, december(21)) {
		t.Fatal("the alarm did not go off")
	}

	if np, _ := spk.NowPlaying(ctx); np.StationID != "s6712" {
		t.Fatalf("plays %+v", np)
	}

	if level, _ := spk.Volume(ctx); level >= 90 {
		t.Fatalf("at the scene's volume for another speaker: %d", level)
	}
}

// An alarm wakes its own room only (owner, 2026-12-26). While the speaker plays what its
// alarm started, GET /api/now says so, which keeps followers parked in a kept group from
// coming on, and the outputs it plays along to hold. Another source, or standby, ends that.
func TestAlarmSaysItRingsWhileItsSourcePlays(t *testing.T) {
	t.Parallel()

	alarm := wake("a", 1)
	alarm.Slot, alarm.Item = 0, &speaker.Item{Source: "TUNEIN", Name: "Radio 5", Location: "s5", Art: ""}
	srv, spk := wakeServer(t, alarm)
	handler := srv.Handler()
	ctx := context.Background()

	says := func() bool {
		t.Helper()

		var playing speaker.NowPlaying

		rec := radioDo(t, handler, http.MethodGet, "/api/now", "")

		err := json.Unmarshal(rec.Body.Bytes(), &playing)
		if err != nil {
			t.Fatalf("%v: %s", err, rec.Body)
		}

		if sounds := srv.AlarmSounds(t.Context()); playing.Alarm != sounds {
			t.Fatalf("now playing says alarm %v, AlarmSounds %v", playing.Alarm, sounds)
		}

		return playing.Alarm
	}

	if says() {
		t.Fatal("an alarm sounds before any went off")
	}

	if !srv.checkAlarm(ctx, december(21)) || !says() {
		t.Fatal("the speaker plays its alarm and does not say so")
	}

	err := spk.Select(ctx, "AIRPLAY", "", "", "", "", "")
	if err != nil || says() {
		t.Fatalf("the owner went on to AirPlay, still the alarm (%v)", err)
	}

	// The alarm's sound is over, also when its source comes back.
	err = spk.Select(ctx, "TUNEIN", "stationurl", "s6", "Radio 6", "", "")
	if err != nil || says() {
		t.Fatalf("back to TuneIn after AirPlay, the alarm again (%v)", err)
	}

	srv2, _ := wakeServer(t, alarm)
	if !srv2.checkAlarm(ctx, december(21)) || !srv2.AlarmSounds(ctx) {
		t.Fatal("the second speaker's alarm does not say it sounds")
	}

	err = srv2.enterStandby(ctx)
	if err != nil || srv2.AlarmSounds(ctx) {
		t.Fatalf("standby ended the alarm, which still sounds (%v)", err)
	}
}

// An alarm that started no source rings with the tone, over what the speaker woke into: that
// sounds as its alarm until the owner picks another source, and not again after. A standby
// reading, as when a bar reboot resumes the alarm, ends nothing.
func TestAToneOnlyAlarmEndsWithAnotherSource(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	srv, spk := wakeServer(t)
	actx := srv.newAlarmRun(ctx, "a")
	srv.alarmToneAlone(actx)

	if !srv.alarmSoundsFor("STANDBY") {
		t.Fatal("the tone is due and does not sound as the alarm")
	}

	spk.Wake(ctx)
	srv.alarmWokeInto(actx)

	woke, err := spk.NowPlaying(ctx)
	if err != nil || woke.Source == "AIRPLAY" {
		t.Fatalf("woke into %v (%v)", woke.Source, err)
	}

	for i, step := range []struct {
		source string
		want   bool
	}{{woke.Source, true}, {"STANDBY", true}, {woke.Source, true}, {"AIRPLAY", false}, {woke.Source, false}} {
		if got := srv.alarmSoundsFor(step.source); got != step.want {
			t.Fatalf("step %d, %s: alarm sounds = %v, want %v", i, step.source, got, step.want)
		}
	}
}

// A bar reboot after the owner went on to another source brings back no tone, also when
// nothing asked whether the alarm still sounds in between.
func TestAToneOnlyAlarmMovedOnFromKeepsNoToneOverABarReboot(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	srv, spk := wakeServer(t)
	actx := srv.newAlarmRun(ctx, "a")
	srv.alarmToneAlone(actx)
	spk.Wake(ctx)
	srv.alarmWokeInto(actx)

	err := spk.Select(ctx, "AIRPLAY", "", "", "", "", "")
	if err != nil {
		t.Fatal(err)
	}

	var run alarmRun

	err = json.Unmarshal(srv.AlarmRun(ctx), &run)
	if err != nil || run.Plays || run.ToneOnly {
		t.Fatalf("the run keeps the tone after the owner went on to AirPlay: %+v (%v)", run, err)
	}
}

// An alarm whose day went by keeps being looked at every tick. On a network where NTP never
// answers that must not write a line each time: the log in RAM and its copy on flash are
// small, and the lines pushed everything else out of them.
func TestAMissedAlarmOnAnUnsetClockStaysOutOfTheLog(t *testing.T) {
	t.Parallel()

	missed := wake("missed")
	missed.Date = "2026-12-20"

	srv, _ := wakeServer(t, missed, wake("undated"))
	srv.clockSync = func() bool { return false }

	var logged bytes.Buffer

	srv.log = slog.New(slog.NewTextHandler(&logged, nil))

	if srv.checkAlarm(context.Background(), december(22).Add(time.Hour)) {
		t.Fatal("an alarm went off on a clock NTP has not set")
	}

	if logged.Len() != 0 {
		t.Fatalf("a tick with nothing due logged: %s", logged.String())
	}

	if srv.checkAlarm(context.Background(), december(22)) || !strings.Contains(logged.String(), "clock is not set") {
		t.Fatalf("an alarm that is due on an unset clock must say why it stays silent, logged: %q", logged.String())
	}
}

// An alarm set on the second half of a stereo pair rings on the leader, which the half then
// joins: the pair is one room. A leader that is no half of a pair refuses it, and the half
// rings alone, as before.
func TestPairAlarmRingsThroughTheLeader(t *testing.T) {
	t.Parallel()

	leader, lspk := wakeServer(t)
	ts := httptest.NewServer(leader.Handler())
	t.Cleanup(ts.Close)

	leaderURL, _ := url.Parse(ts.URL)
	alarm := wake("half", 1)
	alarm.Volume = 12
	half, hspk := wakeServer(t, alarm)
	ctx := context.Background()

	err := half.setFollow(leaderURL.Host, "leader")
	if err == nil {
		err = half.settings.SetChannel(channelRight)
	}

	if err != nil {
		t.Fatal(err)
	}

	if !half.checkAlarm(ctx, december(21)) || len(hspk.plays()) != 1 || len(lspk.plays()) != 0 {
		t.Fatalf("leader outside a pair: half plays %v, leader %v", hspk.plays(), lspk.plays())
	}

	half.dismissAlarm(ctx)

	err = leader.settings.SetChannel(channelLeft)
	if err != nil {
		t.Fatal(err)
	}

	if !half.checkAlarm(ctx, december(28)) {
		t.Fatal("the pair's alarm did not go off")
	}

	if got := lspk.plays(); len(got) != 1 || got[0] != 2 || len(hspk.plays()) != 1 {
		t.Fatalf("leader plays %v, half %v: want the alarm's preset on the leader only", got, hspk.plays())
	}

	if v, _ := lspk.Volume(ctx); v != 12 || !leader.AlarmSounds(ctx) {
		t.Fatalf("leader at %d, ringing %v: want the alarm's 12, ringing", v, leader.AlarmSounds(ctx))
	}
}
