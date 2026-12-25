// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package web

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/stein155/soundtap/app/internal/settings"
)

// softAlarm is alarm "a" on preset 2 at 07:00 on Mondays, climbing from 3 to 9.
func softAlarm() settings.WakeAlarm {
	alarm := wake("a", 1)
	alarm.Volume, alarm.FadeMinutes = 9, 5

	return alarm
}

// rangBeforeTheReboot is the run of softAlarm as the bar reboot found it: gone off on a
// speaker at 40, one step into its fade, so at 4.
func rangBeforeTheReboot(t *testing.T) json.RawMessage {
	t.Helper()

	srv, spk := wakeServer(t, softAlarm())
	srv.clock = func() time.Time { return december(21) }
	srv.waits.alarmFadeStep = time.Hour // the test steps itself

	ctx := context.Background()
	_ = spk.SetVolume(ctx, 40)

	if !srv.checkAlarm(ctx, december(21)) || !srv.alarmStep(ctx, alarmFadeStart+1) {
		t.Fatal("the alarm did not go off and turn up")
	}

	run := srv.AlarmRun(ctx)
	if len(run) == 0 {
		t.Fatal("a ringing alarm has no run to keep")
	}

	return run
}

// afterTheReboot is the speaker a minute later, after its cold boot: in standby, at the
// level the settings file kept, which is one step behind the fade, and no alarm running.
func afterTheReboot(t *testing.T) (*Server, *countingBackend) {
	t.Helper()

	srv, spk := wakeServer(t, softAlarm())
	srv.clock = func() time.Time { return december(21).Add(time.Minute) }
	srv.waits.alarmFadeStep = time.Hour
	srv.SetBuiltinClip(AlarmClip, []byte("RIFF"), "audio/wav")
	srv.ReconfigureForTest(func(o *Options) { o.Speaker.NotifyBaseURL = "http://127.0.0.1:1" })

	_ = spk.SetVolume(context.Background(), alarmFadeStart)

	return srv, spk
}

func volumeOf(ctx context.Context, spk *countingBackend) int {
	v, _ := spk.Volume(ctx)

	return v
}

// No alarm rings: there is no run to keep, and none after the alarm is dismissed.
func TestAlarmRunOnlyWhileItRings(t *testing.T) {
	t.Parallel()

	srv, _ := wakeServer(t, softAlarm())
	ctx := context.Background()

	if run := srv.AlarmRun(ctx); run != nil {
		t.Fatalf("no alarm rings, run %s", run)
	}

	srv.newAlarmRun(ctx, "a")
	srv.dismissAlarm(ctx)

	if run := srv.AlarmRun(ctx); run != nil {
		t.Fatalf("the alarm was dismissed, run %s", run)
	}
}

// The alarm that rang goes on after the bar reboot: at the level it had reached before what
// it played starts again, and then up to its volume.
func TestAlarmGoesOnAfterTheBarReboot(t *testing.T) {
	t.Parallel()

	run := rangBeforeTheReboot(t)
	srv, spk := afterTheReboot(t)
	srv.waits.alarmFadeStep = 5 * time.Millisecond
	ctx := context.Background()
	startedAt := -1

	srv.ResumeAlarm(ctx, run, func() bool {
		startedAt = volumeOf(ctx, spk)

		return spk.PlayPreset(ctx, 2) == nil
	})

	if startedAt != alarmFadeStart+1 {
		t.Fatalf("what played started again at %d, want the alarm's %d", startedAt, alarmFadeStart+1)
	}

	srv.alarmMu.Lock()
	ringing := srv.alarmRinging
	srv.alarmMu.Unlock()

	if ringing != "a" {
		t.Fatalf("alarm %q rings after the reboot, want a", ringing)
	}

	eventually(t, "the alarm's volume", func() bool { return volumeOf(ctx, spk) == 9 })

	if srv.checkAlarm(ctx, december(21)) {
		t.Fatal("the alarm went off once more for the minute it rang for")
	}

	if n := spk.notifications(); len(n) != 0 {
		t.Fatalf("the tone sounded over an alarm that plays: %v", n)
	}
}

// Dismissing the alarm after the bar reboot gives back the level from before it rang, as
// without a reboot.
func TestAlarmDismissedAfterTheBarRebootGivesTheVolumeBack(t *testing.T) {
	t.Parallel()

	run := rangBeforeTheReboot(t)
	srv, spk := afterTheReboot(t)
	ctx := context.Background()

	srv.ResumeAlarm(ctx, run, func() bool { return spk.PlayPreset(ctx, 2) == nil })

	err := srv.enterStandby(ctx)
	if err != nil {
		t.Fatal(err)
	}

	eventually(t, "the volume from before the alarm", func() bool { return volumeOf(ctx, spk) == 40 })

	srv.alarmMu.Lock()
	ringing := srv.alarmStop != nil
	srv.alarmMu.Unlock()

	if ringing {
		t.Fatal("standby left the alarm ringing")
	}
}

// What the alarm played does not come back after the bar reboot: the tone wakes, at once
// when it could not be started and after the usual wait when it started and stays silent.
func TestAlarmToneWhenItsSourceIsGoneAfterTheBarReboot(t *testing.T) {
	t.Parallel()

	tone := "http://127.0.0.1:1/api/speaker/audio/" + AlarmClip

	for name, test := range map[string]struct {
		started bool
		wait    time.Duration
	}{
		"not started":    {started: false, wait: time.Hour},
		"started silent": {started: true, wait: 5 * time.Millisecond},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			run := rangBeforeTheReboot(t)
			srv, spk := afterTheReboot(t)
			srv.waits.alarmFallback = test.wait

			srv.ResumeAlarm(context.Background(), run, func() bool { return test.started })

			eventually(t, "the fallback tone", func() bool {
				n := spk.notifications()

				return len(n) > 0 && n[0] == tone
			})

			if spk.StatusSnapshot().Standby {
				t.Fatal("the tone sounds on a speaker in standby")
			}
		})
	}
}

// The tone is the alarm's while the speaker still plays the source the alarm started, and
// for an hour: an owner who went on to something else, or an alarm from hours ago that
// still counted as ringing, gets no beeps when that stays away after the bar reboot. A
// clock that is not set yet, a little behind, does not take the tone away.
func TestAlarmToneOnlyForItsOwnSourceAndNotLongAfter(t *testing.T) {
	t.Parallel()

	srv, spk := wakeServer(t, softAlarm())
	srv.clock = func() time.Time { return december(21) }
	srv.waits.alarmFadeStep = time.Hour

	ctx := context.Background()
	if !srv.checkAlarm(ctx, december(21)) {
		t.Fatal("the alarm did not go off")
	}

	var own, elsewhere alarmRun

	err := json.Unmarshal(srv.AlarmRun(ctx), &own)
	if err == nil {
		err = spk.Select(ctx, "AIRPLAY", "", "", "", "", "")
	}

	if err == nil {
		err = json.Unmarshal(srv.AlarmRun(ctx), &elsewhere)
	}

	if err != nil || !own.Plays || elsewhere.Plays {
		t.Fatalf("plays its own source: %v, after AirPlay: %v (%v)", own.Plays, elsewhere.Plays, err)
	}

	for name, test := range map[string]struct {
		run   *alarmRun
		since time.Duration
		want  bool
	}{
		"a minute ago":       {run: &own, since: time.Minute, want: true},
		"clock not set yet":  {run: &own, since: -10 * time.Minute, want: true},
		"hours ago":          {run: &own, since: 3 * time.Hour, want: false},
		"owner on elsewhere": {run: &elsewhere, since: time.Minute, want: false},
	} {
		if got := test.run.tone(december(21).Add(test.since)); got != test.want {
			t.Errorf("%s: tone %v, want %v", name, got, test.want)
		}
	}
}

// An alarm with no preset left wakes with the tone alone. It started no source, so the tone
// stays its own across the bar reboot, and across the next one.
func TestAlarmWithOnlyTheToneKeepsItAcrossTheBarReboot(t *testing.T) {
	t.Parallel()

	srv, spk := wakeServer(t, wake("a", 1))
	srv.clock = func() time.Time { return december(21) }
	srv.SetBuiltinClip(AlarmClip, []byte("RIFF"), "audio/wav")
	srv.ReconfigureForTest(func(o *Options) { o.Speaker.NotifyBaseURL = "http://127.0.0.1:1" })

	ctx := context.Background()

	err := spk.RemovePreset(ctx, 2)
	if err != nil {
		t.Fatal(err)
	}

	if srv.checkAlarm(ctx, december(21)) {
		t.Fatal("an alarm without presets played something")
	}

	eventually(t, "the fallback tone", func() bool { return len(spk.notifications()) > 0 })

	saved := srv.AlarmRun(ctx)

	var run, again alarmRun

	err = json.Unmarshal(saved, &run)
	if err != nil || !run.tone(december(21).Add(time.Minute)) {
		t.Fatalf("the tone is gone after the bar reboot: %+v (%v)", run, err)
	}

	after, _ := wakeServer(t, wake("a", 1))
	after.clock = func() time.Time { return december(21).Add(time.Minute) }
	after.ResumeAlarm(ctx, saved, func() bool { return false })

	err = json.Unmarshal(after.AlarmRun(ctx), &again)
	if err != nil || !again.Plays {
		t.Fatalf("the tone is gone after the second bar reboot: %+v (%v)", again, err)
	}
}

// The alarm that goes on after the bar reboot still knows the source it started: a second
// bar reboot keeps the tone while that source plays, and not once the owner went on to
// something else.
func TestAlarmTheOwnerLeavesAfterTheBarRebootGetsNoToneFromASecond(t *testing.T) {
	t.Parallel()

	run := rangBeforeTheReboot(t)
	srv, spk := afterTheReboot(t)
	ctx := context.Background()

	srv.ResumeAlarm(ctx, run, func() bool { return spk.PlayPreset(ctx, 2) == nil })

	var own, elsewhere alarmRun

	err := json.Unmarshal(srv.AlarmRun(ctx), &own)
	if err == nil {
		err = spk.Select(ctx, "AIRPLAY", "", "", "", "", "")
	}

	if err == nil {
		err = json.Unmarshal(srv.AlarmRun(ctx), &elsewhere)
	}

	if err != nil || !own.Plays || elsewhere.Plays {
		t.Fatalf("plays its own source: %v, after AirPlay: %v (%v)", own.Plays, elsewhere.Plays, err)
	}
}

// An alarm that went off since the boot is the newer one: the run from before the reboot
// leaves it alone, and starts nothing over it.
func TestAlarmFromBeforeTheBarRebootLeavesANewerOne(t *testing.T) {
	t.Parallel()

	run := rangBeforeTheReboot(t)
	srv, spk := afterTheReboot(t)
	ctx := context.Background()
	newer := srv.newAlarmRun(ctx, "b")

	srv.ResumeAlarm(ctx, run, func() bool {
		t.Error("what the older alarm played was started over the newer one")

		return false
	})

	srv.alarmMu.Lock()
	ringing := srv.alarmRinging
	srv.alarmMu.Unlock()

	if newer.Err() != nil || ringing != "b" || volumeOf(ctx, spk) != alarmFadeStart {
		t.Fatalf("the newer alarm: ended %v, ringing %q, volume %d", newer.Err(), ringing, volumeOf(ctx, spk))
	}
}

// A run that does not read leaves what played to start again as before.
func TestAlarmRunThatDoesNotRead(t *testing.T) {
	t.Parallel()

	srv, _ := afterTheReboot(t)
	replayed := false

	srv.ResumeAlarm(context.Background(), json.RawMessage(`{"id":`), func() bool {
		replayed = true

		return true
	})

	srv.alarmMu.Lock()
	ringing := srv.alarmStop != nil
	srv.alarmMu.Unlock()

	if !replayed || ringing {
		t.Fatalf("replayed %v, ringing %v", replayed, ringing)
	}
}

// An alarm whose minute came while the bar rebooted goes off when the speaker is back. One
// from before the reboot does not, nor the one that rang when it started, whether or not
// it went on after it.
func TestAlarmMissedDuringTheBarRebootGoesOffLate(t *testing.T) {
	t.Parallel()

	back := december(21).Add(2 * time.Minute) // 07:02:05

	for name, test := range map[string]struct {
		since time.Time
		rang  bool
		want  int
	}{
		"reboot before its minute": {since: december(21).Add(-30 * time.Second), rang: false, want: 1},
		"reboot in its minute":     {since: december(21).Add(10 * time.Second), rang: false, want: 1},
		"reboot after its minute":  {since: december(21).Add(time.Minute), rang: false, want: 0},
		"it rang already":          {since: december(21).Add(10 * time.Second), rang: true, want: 0},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			run := rangBeforeTheReboot(t)
			srv, spk := afterTheReboot(t)
			srv.clock = func() time.Time { return back }
			ctx := context.Background()

			if !test.rang {
				run = nil
			}

			srv.MissedAlarms(ctx, test.since, run)

			if got := spk.plays(); len(got) != test.want {
				t.Fatalf("plays %v, want %d", got, test.want)
			}

			if (test.want == 1 || test.rang) && srv.checkAlarm(ctx, back.Add(-2*time.Minute)) {
				t.Fatal("the alarm went off once more for the same minute")
			}
		})
	}
}
