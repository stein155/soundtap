// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package lpm

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"log/slog"
	"testing"
	"time"

	"github.com/stein155/soundtap/app/internal/atomicjson"
)

// silentFor makes sess's processor silent for silence in a run that began then: it talked at
// the start, or never (last 0).
func silentFor(sess *session, silence time.Duration, last int64) {
	since := time.Now().Add(-silence).UnixNano()
	sess.started = since

	if last != 0 {
		last = since
	}

	sess.lastFrame.Store(last)
}

// A processor silent past lpmGiveUp gets one bar reboot (op 0x08, no payload) per run, and
// the mark is on disk when it goes out.
func TestCheckSilenceRebootsTheBarOncePerRun(t *testing.T) {
	t.Parallel()

	for _, last := range []int64{1, 0} {
		talked := last != 0
		home := t.TempDir()
		link := New(home, "test")

		var reboots int

		sess := newTestSession(t, nil, func(_ string, frame []byte) {
			if frame[1] != lpmReboot {
				return
			}

			reboots++

			want := lpmFrame(lpmProcessor, lpmReboot, nil)
			if !bytes.Equal(frame, want) || frame[0] != 0x62 || !lpmValid(frame) {
				t.Errorf("reboot frame % x, want % x", frame[:8], want[:8])
			}

			var mark rebootMark

			err := atomicjson.Load(link.rebootPath, &mark)
			if err != nil || mark.Sent.IsZero() || mark.Answered || mark.Talked != talked {
				t.Errorf("mark before the frame = %+v, %v", mark, err)
			}
		})
		sess.l = link

		silentFor(sess, lpmGiveUp+time.Second, last)

		for range 3 {
			sess.checkSilence()
		}

		if reboots != 1 {
			t.Fatalf("talked=%v: %d reboots over 3 checks, want 1", talked, reboots)
		}
	}
}

// A quiet spell short of lpmGiveUp, a run that just began, or a stopped reader only gets the
// health message.
func TestCheckSilenceKeepsAQuietProcessor(t *testing.T) {
	t.Parallel()

	for name, set := range map[string]func(*session){
		"quiet":   func(s *session) { silentFor(s, lpmGiveUp-time.Second, 1) },
		"new run": func(s *session) { silentFor(s, time.Second, 0) },
		"reader stopped": func(s *session) {
			silentFor(s, lpmGiveUp+time.Second, 1)
			s.readerDone.Store(true)
		},
	} {
		var sent []byte

		sess := newTestSession(t, nil, func(_ string, frame []byte) { sent = append(sent, frame[1]) })
		set(sess)
		sess.checkSilence()

		if !bytes.Equal(sent, []byte{lpmHealth}) {
			t.Errorf("%s: sent ops % x, want only the health message", name, sent)
		}
	}
}

// newMark is a reboot mark sent at sent.
func newMark(sent time.Time, answered bool) rebootMark {
	return rebootMark{Sent: sent, Silent: "2m0s", Talked: true, Answered: answered}
}

// The next boot sends no second reboot while the last one brought no answer, nor within an
// hour of one that did.
func TestRebootMarkAllows(t *testing.T) {
	t.Parallel()

	now := time.Now()
	for _, test := range []struct {
		mark rebootMark
		want bool
	}{
		{newMark(time.Time{}, false), true},
		{newMark(now.Add(-3*time.Hour), false), false},
		{newMark(now.Add(-30*time.Minute), true), false},
		{newMark(now.Add(-2*time.Hour), true), true},
		{newMark(now.Add(time.Hour), true), false}, // the clock is behind
	} {
		if got := test.mark.allows(now); got != test.want {
			t.Errorf("%+v.allows = %v, want %v", test.mark, got, test.want)
		}
	}
}

// After a reboot that was never answered, a new run does not reboot the bar again; once the
// processor answers, the mark says so.
func TestRebootBarAcrossBoots(t *testing.T) {
	t.Parallel()

	link := New(t.TempDir(), "test")
	log := slog.New(slog.DiscardHandler)

	var reboots int

	send := func(_ string, frame []byte) {
		if frame[1] == lpmReboot {
			reboots++
		}
	}

	if !link.rebootBar(log, lpmGiveUp, true, send) || link.rebootBar(log, lpmGiveUp, true, send) || reboots != 1 {
		t.Fatalf("%d reboots, want 1: no second while the first is unanswered", reboots)
	}

	link.markAnswered(log)

	mark, err := link.loadRebootMark()
	if err != nil || !mark.Answered {
		t.Fatalf("mark after an answer = %+v, %v", mark, err)
	}

	if link.rebootBar(log, lpmGiveUp, true, send) {
		t.Fatal("a second reboot within the hour")
	}
}

// The reader answers health and echo at once, even while the handler takes nothing.
func TestReadAnswersWhileTheHandlerIsStuck(t *testing.T) {
	t.Parallel()

	var sent []byte

	sess := newTestSession(t, nil, func(_ string, frame []byte) { sent = append(sent, frame[1]) })
	queue := make(chan []byte) // nobody receives: a stuck handler

	ping := lpmFrame(lpmProcessor, lpmEcho, nil)
	ping[0] = lpmProcessor<<lpmAddrBits | lpmModule
	ask := lpmFrame(lpmProcessor, lpmHealthAsk, nil)
	ask[0] = lpmProcessor<<lpmAddrBits | lpmModule

	done := make(chan struct{})

	go func() {
		for range 3 {
			sess.read(context.Background(), ping, queue)
			sess.read(context.Background(), ask, queue)
		}

		close(done)
	}()

	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("read blocked on the handler")
	}

	want := []byte{lpmEchoReply, lpmHealth, lpmEchoReply, lpmHealth, lpmEchoReply, lpmHealth}
	if !bytes.Equal(sent, want) {
		t.Fatalf("sent % x, want % x", sent, want)
	}

	if sess.lastFrame.Load() == 0 {
		t.Fatal("read did not note the frame")
	}
}

// BenchRearm sends 0xa4 with byte 5 = 1, then the health message, and nothing before the
// link is open.
func TestBenchRearm(t *testing.T) {
	t.Parallel()

	link := New(t.TempDir(), "test")
	log := slog.New(slog.DiscardHandler)

	err := link.BenchRearm(log)
	if !errors.Is(err, errLinkClosed) {
		t.Fatalf("BenchRearm before the link = %v, want errLinkClosed", err)
	}

	var frames [][]byte

	send := func(_ string, frame []byte) { frames = append(frames, frame) }
	link.send.Store(&send)

	err = link.BenchRearm(log)
	if err != nil {
		t.Fatal(err)
	}

	if len(frames) != 2 || frames[0][1] != lpmPowerReport || frames[0][5] != 1 || frames[1][1] != lpmHealth {
		t.Fatalf("frames %v, want 0xa4 {byte 5 = 1} then health", frames)
	}

	if binary.BigEndian.Uint32(frames[0][lpmPayloadAt:])>>16 != 1 || frames[0][0] != 0x62 {
		t.Fatalf("0xa4 head % x", frames[0][:8])
	}
}
