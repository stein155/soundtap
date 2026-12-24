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
// An alarm from hours ago that still counted as ringing gets no tone: it woke long since.
func TestAlarmToneWhenItsSourceIsGoneAfterTheBarReboot(t *testing.T) {
	t.Parallel()

	tone := "http://127.0.0.1:1/api/speaker/audio/" + AlarmClip

	for name, test := range map[string]struct {
		started  bool
		wait     time.Duration
		since    time.Duration
		wantTone bool
	}{
		"not started":    {started: false, wait: time.Hour, since: time.Minute, wantTone: true},
		"started silent": {started: true, wait: 5 * time.Millisecond, since: time.Minute, wantTone: true},
		"hours ago":      {started: false, wait: time.Hour, since: 3 * time.Hour, wantTone: false},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			run := rangBeforeTheReboot(t)
			srv, spk := afterTheReboot(t)
			srv.clock = func() time.Time { return december(21).Add(test.since) }
			srv.waits.alarmFallback = test.wait

			srv.ResumeAlarm(context.Background(), run, func() bool { return test.started })

			if !test.wantTone {
				time.Sleep(100 * time.Millisecond)

				if n := spk.notifications(); len(n) != 0 {
					t.Fatalf("the tone sounded hours after the alarm: %v", n)
				}

				return
			}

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
// from before the reboot does not, nor the one that rang when it started.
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

			if test.rang {
				srv.ResumeAlarm(ctx, run, func() bool { return true })
			}

			srv.MissedAlarms(ctx, test.since)

			if got := spk.plays(); len(got) != test.want {
				t.Fatalf("plays %v, want %d", got, test.want)
			}

			if (test.want == 1 || test.rang) && srv.checkAlarm(ctx, back.Add(-2*time.Minute)) {
				t.Fatal("the alarm went off once more for the same minute")
			}
		})
	}
}
