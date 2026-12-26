// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package lpm

import (
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/stein155/soundtap/app/internal/atomicjson"
)

// sleepTimer is the sleep timer of a test: it runs when minutes is set, and keeps what the
// link set again after the reboot.
type sleepTimer struct {
	mu      sync.Mutex
	minutes int
	left    time.Duration
	resumed []time.Duration
}

func (s *sleepTimer) SleepLeft() (int, time.Duration) { return s.minutes, s.left }

func (s *sleepTimer) ResumeSleep(minutes int, left time.Duration) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if minutes == s.minutes {
		s.resumed = append(s.resumed, left)
	}
}

// The refusal path writes the sleep timer that runs into the intent, and the run after the
// bar reboot sets it again with what was left: before, the station played on all night.
func TestResumeKeepsTheSleepTimer(t *testing.T) {
	t.Parallel()

	var reboots int

	sess, spk := refusedSession(t, &reboots)
	sess.l.ResumeAfterReboot = true
	sess.l.Sleep = &sleepTimer{mu: sync.Mutex{}, minutes: 30, left: 20 * time.Minute, resumed: nil}

	err := spk.Select(t.Context(), "TUNEIN", "stationurl", testStation, "Radio 538", "", "")
	if err != nil {
		t.Fatal(err)
	}

	sess.checkSilence(t.Context())

	intent, found := loadIntent(t, sess.l)
	if !found || reboots != 1 || intent.SleepMinutes != 30 || intent.SleepLeft != 20*time.Minute {
		t.Fatalf("intent %+v, found %v, %d reboots", intent, found, reboots)
	}

	after, spk, _ := resumeSession(t, 0)
	timer := &sleepTimer{mu: sync.Mutex{}, minutes: 30, left: 0, resumed: nil}
	after.l.Sleep = timer

	writeSleepIntent(t, after.l, 30, 20*time.Minute)
	after.resume(t.Context())

	if !resumed(t, spk, 0) {
		t.Fatalf("nothing plays: %+v", spk.StatusSnapshot())
	}

	if len(timer.resumed) != 1 || timer.resumed[0] > 20*time.Minute || timer.resumed[0] < 19*time.Minute {
		t.Fatalf("the sleep timer was set again with %v", timer.resumed)
	}
}

// A sleep timer that ran out while the bar rebooted would have turned the speaker off:
// nothing plays again.
func TestResumeNotAfterTheSleepTimer(t *testing.T) {
	t.Parallel()

	sess, spk, _ := resumeSession(t, 0)
	timer := &sleepTimer{mu: sync.Mutex{}, minutes: 0, left: 0, resumed: nil}
	sess.l.Sleep = timer

	writeSleepIntent(t, sess.l, 15, time.Millisecond)
	time.Sleep(5 * time.Millisecond)
	sess.resume(t.Context())

	if !spk.IsStandby() || len(timer.resumed) != 0 {
		t.Fatalf("played after the sleep timer ran out: %+v, timer %v", spk.StatusSnapshot(), timer.resumed)
	}
}

// writeSleepIntent gives the intent resumeSession wrote the sleep timer of minutes with left
// to go, and writes it at the time it is read back, so left is what remains.
func writeSleepIntent(t *testing.T, link *Link, minutes int, left time.Duration) {
	t.Helper()

	intent, _ := loadIntent(t, link)
	intent.At, intent.SleepMinutes, intent.SleepLeft = time.Now(), minutes, left

	err := errors.Join(
		atomicjson.Write(link.resumePath, intent, rebootMarkMode),
		atomicjson.Write(link.rebootPath, refusalMark(&intent, time.Second), rebootMarkMode),
	)
	if err != nil {
		t.Fatal(err)
	}
}
