// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package lpm

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/stein155/soundtap/app/internal/atomicjson"
	"github.com/stein155/soundtap/app/internal/speakerstate"
)

// testAlarmRun is a run as the alarm clock hands it over: the link does not read it.
const testAlarmRun = `{"id":"a"}`

// compact is run without the indentation the intent's file gives it.
func compact(run json.RawMessage) string {
	var out bytes.Buffer

	err := json.Compact(&out, run)
	if err != nil {
		return err.Error()
	}

	return out.String()
}

// alarmClock is the alarm clock of a test: it rings when run is set, and keeps what the
// link asked of it after the reboot.
type alarmClock struct {
	mu       sync.Mutex
	run      json.RawMessage
	resumed  []string
	replayed []bool
	since    []time.Time
	rang     []string
}

func (a *alarmClock) AlarmRun(context.Context) json.RawMessage { return a.run }

func (a *alarmClock) ResumeAlarm(_ context.Context, run json.RawMessage, replay func() bool) {
	played := replay()

	a.mu.Lock()
	defer a.mu.Unlock()

	a.resumed, a.replayed = append(a.resumed, compact(run)), append(a.replayed, played)
}

func (a *alarmClock) MissedAlarms(_ context.Context, since time.Time, rang json.RawMessage) {
	a.mu.Lock()
	defer a.mu.Unlock()

	a.since = append(a.since, since)

	if rang != nil {
		a.rang = append(a.rang, compact(rang))
	}
}

func newAlarmClock(run string) *alarmClock {
	clock := &alarmClock{mu: sync.Mutex{}, run: nil, resumed: nil, replayed: nil, since: nil, rang: nil}
	if run != "" {
		clock.run = json.RawMessage(run)
	}

	return clock
}

// The refusal path writes the alarm that rings into the intent, and none when none rings.
func TestResumeIntentKeepsTheRingingAlarm(t *testing.T) {
	t.Parallel()

	for _, run := range []string{testAlarmRun, ""} {
		var reboots int

		sess, spk := refusedSession(t, &reboots)
		sess.l.ResumeAfterReboot, sess.l.Alarms = true, newAlarmClock(run)

		err := spk.Select(t.Context(), "TUNEIN", "stationurl", testStation, "Radio 538", "", "")
		if err != nil {
			t.Fatal(err)
		}

		sess.checkSilence(t.Context())

		intent, found := loadIntent(t, sess.l)

		kept := ""
		if intent.Alarm != nil {
			kept = compact(intent.Alarm)
		}

		if !found || reboots != 1 || kept != run {
			t.Errorf("run %q: intent %+v, found %v, %d reboots", run, intent, found, reboots)
		}
	}
}

// alarmSession is resumeSession for testStation with the alarm's run in the intent, changed
// by change, and the alarm clock that takes it.
func alarmSession(
	t *testing.T, change func(*resumeIntent),
) (*session, *speakerstate.Speaker, *alarmClock) {
	t.Helper()

	sess, spk, _ := resumeSession(t, 0)
	clock := newAlarmClock("")
	sess.l.Alarms = clock

	intent, _ := loadIntent(t, sess.l)
	intent.Alarm = json.RawMessage(testAlarmRun)

	if change != nil {
		change(&intent)
	}

	err := errors.Join(
		atomicjson.Write(sess.l.resumePath, intent, rebootMarkMode),
		atomicjson.Write(sess.l.rebootPath, refusalMark(&intent, time.Second), rebootMarkMode),
	)
	if err != nil {
		t.Fatal(err)
	}

	return sess, spk, clock
}

// A reboot during the alarm's fade: the level the settings file kept is behind the
// intent's. The alarm's source plays again all the same, through the alarm clock, which
// gets its run back. Without an alarm that difference still means somebody set the volume
// (TestResumeSkips).
func TestResumeDuringAnAlarmsFade(t *testing.T) {
	t.Parallel()

	sess, spk, clock := alarmSession(t, func(i *resumeIntent) { i.Volume = 5 })

	sess.resume(t.Context())

	if len(clock.resumed) != 1 || clock.resumed[0] != testAlarmRun || !clock.replayed[0] {
		t.Fatalf("the alarm clock got %v, replayed %v", clock.resumed, clock.replayed)
	}

	if !resumed(t, spk, 0) {
		t.Fatalf("the alarm's source does not play: %+v", spk.StatusSnapshot())
	}
}

// The alarm goes on when what it played cannot be started again: the alarm clock hears
// that it did not play, and wakes with its tone. An owner who started something, an old
// intent or another reboot's leaves the alarm where it ended.
func TestResumeOfAnAlarmWithoutItsSource(t *testing.T) {
	t.Parallel()

	for _, test := range []struct {
		name   string
		change func(*resumeIntent)
		plays  bool
		want   []bool
	}{
		{"airplay", func(i *resumeIntent) { i.Source, i.Location = "AIRPLAY", "" }, false, []bool{false}},
		{"owner plays", nil, true, nil},
		{"old", func(i *resumeIntent) { i.At = i.At.Add(-lpmResumeWithin - time.Second) }, false, nil},
	} {
		sess, spk, clock := alarmSession(t, test.change)

		if test.plays {
			err := spk.Select(t.Context(), "UPNP", "", "http://nas.example/song.flac", "Song", "", "")
			if err != nil {
				t.Fatal(err)
			}
		}

		sess.resume(t.Context())

		if len(clock.replayed) != len(test.want) || (len(test.want) > 0 && clock.replayed[0] != test.want[0]) {
			t.Errorf("%s: the alarm clock heard %v, want %v", test.name, clock.replayed, test.want)
		}

		if resumed(t, spk, 0) || sess.l.MixerLevel(3) == 0 {
			t.Errorf("%s: resumed, or the mixer is held: %+v", test.name, spk.StatusSnapshot())
		}
	}
}

// After the refusal reboot the alarm clock hears since when alarms may have been missed,
// and which alarm rang then, with or without one, and whatever plays by then, so also when
// the alarm did not go on; not for an intent that is old.
func TestResumeAsksForMissedAlarms(t *testing.T) {
	t.Parallel()

	for _, test := range []struct {
		name   string
		change func(*resumeIntent)
		plays  bool
		want   bool
		rang   int
	}{
		{"alarm rang", nil, false, true, 1},
		{"alarm rang, owner plays", nil, true, true, 1},
		{"no alarm", func(i *resumeIntent) { i.Alarm = nil }, false, true, 0},
		{"volume changed", func(i *resumeIntent) { i.Alarm, i.Volume = nil, 6 }, false, true, 0},
		{"old", func(i *resumeIntent) { i.At = i.At.Add(-lpmResumeWithin - time.Second) }, false, false, 0},
	} {
		sess, spk, clock := alarmSession(t, test.change)
		intent, _ := loadIntent(t, sess.l)

		if test.plays {
			err := spk.Select(t.Context(), "UPNP", "", "http://nas.example/song.flac", "Song", "", "")
			if err != nil {
				t.Fatal(err)
			}
		}

		sess.resume(t.Context())

		if got := len(clock.since) == 1 && clock.since[0].Equal(intent.At); got != test.want {
			t.Errorf("%s: asked since %v, want %v since %v", test.name, clock.since, test.want, intent.At)
		}

		if len(clock.rang) != test.rang || (test.rang > 0 && clock.rang[0] != testAlarmRun) {
			t.Errorf("%s: the alarm that rang: %v, want %d", test.name, clock.rang, test.rang)
		}
	}
}

// A speaker without internet never gets a clock, and that is when the alarm's station stays
// silent: the alarm goes on without the clock after a wait of its own, and nothing is asked
// about missed alarms, which need one. Without an alarm nothing plays on a clock that is
// not set (TestResumeWaitsForTheClock).
func TestResumeOfAnAlarmWithoutTheClock(t *testing.T) {
	t.Parallel()

	sess, spk, clock := alarmSession(t, func(i *resumeIntent) {
		i.At = i.At.Add(-time.Hour) // the clock kept at the last boot says anything
	})
	sess.l.clockSynced = func() bool { return false }
	sess.l.alarmClockWait = 10 * time.Millisecond

	sess.resume(t.Context())

	if len(clock.replayed) != 1 || !clock.replayed[0] || !resumed(t, spk, 0) {
		t.Fatalf("the alarm clock heard %v: %+v", clock.replayed, spk.StatusSnapshot())
	}

	if len(clock.since) != 0 {
		t.Fatalf("asked for missed alarms on a clock that is not set: %v", clock.since)
	}
}
