// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package lpm

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stein155/soundtap/app/internal/atomicjson"
	"github.com/stein155/soundtap/app/internal/oplock"
	"github.com/stein155/soundtap/app/internal/speakerstate"
)

// silentFor makes sess's processor silent for silence in a run that began then: it talked
// at the start (last nonzero), or never (last 0).
func silentFor(sess *session, silence time.Duration, last int64) {
	sess.base = time.Now().Add(-silence)

	if last != 0 {
		last = 1
	}

	sess.lastFrame.Store(last)
}

// persistentLink is a link whose /mnt/nv counts as persistent.
func persistentLink(t *testing.T) *Link {
	t.Helper()

	link := New(t.TempDir(), "test")
	link.persistentPath = filepath.Join(t.TempDir(), "persistent-storage")

	err := os.WriteFile(link.persistentPath, nil, 0o600)
	if err != nil {
		t.Fatal(err)
	}

	return link
}

// A processor silent past lpmGiveUp gets one bar reboot (op 0x08, no payload) per run, and
// the mark is on disk when it goes out.
func TestCheckSilenceRebootsTheBarOncePerRun(t *testing.T) {
	t.Parallel()

	for _, last := range []int64{1, 0} {
		talked := last != 0
		link := persistentLink(t)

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
	return rebootMark{Sent: sent, Why: "", Silent: "2m0s", Talked: true, Answered: answered}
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

	link := persistentLink(t)
	log := slog.New(slog.DiscardHandler)

	var reboots int

	send := func(_ string, frame []byte) {
		if frame[1] == lpmReboot {
			reboots++
		}
	}

	first := link.rebootBar(log, "test", lpmGiveUp, true, send)
	if !first || link.rebootBar(log, "test", lpmGiveUp, true, send) || reboots != 1 {
		t.Fatalf("%d reboots, want 1: no second while the first is unanswered", reboots)
	}

	link.markAnswered(log)

	mark, err := link.loadRebootMark()
	if err != nil || !mark.Answered {
		t.Fatalf("mark after an answer = %+v, %v", mark, err)
	}

	if link.rebootBar(log, "test", lpmGiveUp, true, send) {
		t.Fatal("a second reboot within the hour")
	}
}

// The reader answers health and echo at once, even while the handler takes nothing.
func TestReadAnswersWhileTheHandlerIsStuck(t *testing.T) {
	t.Parallel()

	var sent []byte

	sess := newTestSession(t, nil, func(_ string, frame []byte) { sent = append(sent, frame[1]) })
	queue, keys := make(chan []byte), make(chan []byte) // nobody receives: a stuck handler

	ping := lpmFrame(lpmProcessor, lpmEcho, nil)
	ping[0] = lpmProcessor<<lpmAddrBits | lpmModule
	ask := lpmFrame(lpmProcessor, lpmHealthAsk, nil)
	ask[0] = lpmProcessor<<lpmAddrBits | lpmModule

	done := make(chan struct{})

	go func() {
		for range 3 {
			sess.read(context.Background(), ping, queue, keys)
			sess.read(context.Background(), ask, queue, keys)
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

// On a volatile /mnt/nv (no persistent-storage mark from init.d) the bar is never rebooted:
// the mark would not outlive the reboot.
func TestRebootBarNeedsPersistentStorage(t *testing.T) {
	t.Parallel()

	link := New(t.TempDir(), "test")
	link.persistentPath = filepath.Join(t.TempDir(), "absent")

	sent := false
	discard := slog.New(slog.DiscardHandler)

	if link.rebootBar(discard, "test", lpmGiveUp, true, func(string, []byte) { sent = true }) || sent {
		t.Fatal("rebooted the bar on a volatile /mnt/nv")
	}
}

// Key frames have a queue of their own: with the other queue full and the handler busy, a
// press and its release still get through, in order.
func TestReadKeepsKeyFramesInOrder(t *testing.T) {
	t.Parallel()

	sess := newTestSession(t, nil, func(string, []byte) {})
	queue, keys := make(chan []byte), make(chan []byte, lpmKeyQueue)

	sent := make([][]byte, 0, 3)

	for i := range 3 {
		key := lpmFrame(lpmProcessor, lpmKey, []byte{byte(i)})
		sent = append(sent, key)

		sess.read(context.Background(), lpmFrame(lpmProcessor, lpmStatus, nil), queue, keys) // dropped
		sess.read(context.Background(), key, queue, keys)
	}

	for i := range sent {
		if got := <-keys; !bytes.Equal(got, sent[i]) {
			t.Fatalf("key %d out of order or lost", i)
		}
	}
}

// stuck names a hanging tty write, a silence loop that stopped turning and a reader that
// stopped after the processor talked, and nothing for a link that works, one shutting down,
// or a reader that failed before the processor said anything.
func TestStuck(t *testing.T) {
	t.Parallel()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	sess := newTestSession(t, nil, func(string, []byte) {})
	sess.silenceBeat.Store(sess.mono())

	if why := sess.stuck(ctx); why != "" {
		t.Fatalf("stuck = %q on a working link", why)
	}

	sess.writing.Store(1)
	sess.base = sess.base.Add(-time.Minute)

	if why := sess.stuck(ctx); why != "tty write hangs" {
		t.Fatalf("stuck = %q, want a hanging write", why)
	}

	sess.writing.Store(0)

	if why := sess.stuck(ctx); why != "silence loop stopped" {
		t.Fatalf("stuck = %q, want the silence loop", why)
	}

	cancel()

	if why := sess.stuck(ctx); why != "" {
		t.Fatalf("stuck = %q while shutting down", why)
	}

	sess.readerDone.Store(true)

	if why := sess.stuck(ctx); why != "" {
		t.Fatalf("stuck = %q for a tty that failed before the processor talked", why)
	}

	sess.lastFrame.Store(sess.mono())

	if why := sess.stuck(ctx); why != "reader stopped" {
		t.Fatalf("stuck = %q, want the reader", why)
	}
}

// activatedFrame is the processor's 0x51 {source, 0, status}.
func activatedFrame(source, status uint32) []byte {
	payload := make([]byte, lpmActivateLen)
	binary.BigEndian.PutUint32(payload, source)
	binary.BigEndian.PutUint32(payload[2*lpmWord:], status)

	return lpmFrame(lpmProcessor, lpmActivated, payload)
}

// Only an activation the processor answered with status 0 alone, lpmSettle ago, is
// refused: the silent boot of 2026-12-18 answered {9,0,0}, a working bar {9,0,1}, {9,0,3}.
func TestActivationRefused(t *testing.T) {
	t.Parallel()

	settled := func(int64) time.Duration { return lpmSettle }
	early := func(int64) time.Duration { return lpmSettle - time.Second }

	for _, test := range []struct {
		name     string
		source   uint32
		statuses []uint32
		other    bool // the answers name another source
		age      func(int64) time.Duration
		want     bool
	}{
		{"status 0", lpmSourceModule, []uint32{0}, false, settled, true},
		{"status 0 twice", lpmSourceModule, []uint32{0, 0}, false, settled, true},
		{"status 0 too early", lpmSourceModule, []uint32{0}, false, early, false},
		{"working", lpmSourceModule, []uint32{1, 3}, false, settled, false},
		{"0 then switched", lpmSourceModule, []uint32{0, 3}, false, settled, false},
		{"no answer", lpmSourceModule, nil, false, settled, false},
		{"another source", lpmSourceModule, []uint32{0}, true, settled, false},
		{"standby", lpmSourceStandby, []uint32{0}, false, settled, false},
		{"TV", lpmSourceTV, []uint32{0}, false, settled, false},
		{"HDMI", lpmSourceHDMI1, []uint32{0}, false, settled, false},
		{"Bluetooth", lpmSourceBT, []uint32{0}, false, settled, true},
	} {
		act := newActivation()
		act.sent(test.source, 1)

		for _, status := range test.statuses {
			source := test.source
			if test.other {
				source++
			}

			act.answer(source, status)
		}

		if got := act.refused(test.age); got != test.want {
			t.Errorf("%s: refused = %v, want %v", test.name, got, test.want)
		}
	}

	act := newActivation()
	act.answer(lpmSourceModule, 0) // before any activation of the module's own

	if act.refused(settled) {
		t.Error("refused without an activation")
	}

	act.sent(lpmSourceModule, 1)
	act.answer(lpmSourceModule, 0)
	act.sent(lpmSourceModule, 1)

	if act.refused(settled) {
		t.Error("a new activation kept the last one's refusal")
	}
}

// The early reboot needs the refusal, playback of the speaker's own, a confirmed boot and
// no earlier reboot in the run.
func TestMayRebootRefused(t *testing.T) {
	t.Parallel()

	for i := range 16 {
		refused, playing, confirmed, tried := i&1 != 0, i&2 != 0, i&4 != 0, i&8 != 0
		want := refused && playing && confirmed && !tried

		if got := mayRebootRefused(refused, playing, confirmed, tried); got != want {
			t.Errorf("refused=%v playing=%v confirmed=%v tried=%v: %v, want %v",
				refused, playing, confirmed, tried, got, want)
		}
	}
}

// refusedSession is a session whose speaker plays AirPlay and whose processor answered the
// module's activation with status 0 lpmSettle ago; reboots counts the bar reboots it sends.
func refusedSession(t *testing.T, reboots *int) (*session, *speakerstate.Speaker) {
	t.Helper()

	spk := speakerstate.New()

	err := spk.Select(t.Context(), "AIRPLAY", "", "", "", "", "")
	if err != nil {
		t.Fatal(err)
	}

	if status := spk.StatusSnapshot(); !lpmPlaysOwn(&status) {
		t.Fatalf("AirPlay does not count as playing: %+v", spk.StatusSnapshot())
	}

	sess := newTestSession(t, spk, func(_ string, frame []byte) {
		if frame[1] == lpmReboot {
			*reboots++
		}
	})
	sess.l = persistentLink(t)
	sess.l.BootConfirmed = func() bool { return true }
	sess.base = time.Now().Add(-lpmSettle - time.Second)
	sess.lastFrame.Store(sess.mono()) // the processor talks
	sess.act.sent(lpmSourceModule, 1)
	sess.frame(t.Context(), activatedFrame(lpmSourceModule, lpmStatusRefused))

	return sess, spk
}

// A refused source while the speaker plays is flagged and gets the run's one bar reboot,
// shared with the silence path; the flag clears with the next activation.
func TestCheckRefusedRebootsOncePerRun(t *testing.T) {
	t.Parallel()

	var reboots int

	sess, _ := refusedSession(t, &reboots)

	var flags []bool

	sess.l.Problem = func(refused bool) { flags = append(flags, refused) }

	for range 3 {
		sess.checkSilence()
	}

	if reboots != 1 || !sess.rebootTried {
		t.Fatalf("%d reboots over 3 checks, want 1", reboots)
	}

	mark, err := sess.l.loadRebootMark()
	if err != nil || mark.Why != lpmRefusedWhy {
		t.Fatalf("mark = %+v, %v", mark, err)
	}

	sess.act.sent(lpmSourceModule, sess.mono())
	sess.checkSilence()

	if len(flags) != 2 || !flags[0] || flags[1] {
		t.Fatalf("health flags %v, want [true false]", flags)
	}
}

// No early reboot in standby, before the boot is confirmed, after this run's reboot, or
// during a firmware operation; the flag still shows.
func TestCheckRefusedGuards(t *testing.T) { //nolint:paralleltest // swaps oplock.Path
	oplock.Path = filepath.Join(t.TempDir(), "operation.lock")
	defer func() { oplock.Path = "" }()

	for _, test := range []struct {
		name    string
		set     func(*session, *speakerstate.Speaker)
		install bool
	}{
		{"standby", func(_ *session, spk *speakerstate.Speaker) { spk.ApplyKey("POWER") }, false},
		{"unconfirmed", func(s *session, _ *speakerstate.Speaker) { s.l.BootConfirmed = nil }, false},
		{"tried", func(s *session, _ *speakerstate.Speaker) { s.rebootTried = true }, false},
		{"install", func(*session, *speakerstate.Speaker) {}, true},
	} {
		var reboots int

		sess, spk := refusedSession(t, &reboots)

		refused := false
		sess.l.Problem = func(r bool) { refused = r }

		test.set(sess, spk)

		var install oplock.Lock
		if test.install {
			install.Lock()
		}

		sess.checkSilence()

		if test.install {
			install.Unlock()
		}

		if reboots != 0 || !refused {
			t.Errorf("%s: %d reboots, flag %v; want none, flagged", test.name, reboots, refused)
		}
	}
}

// A source the processor picks itself clears the refusal: the bar's own key woke the speaker
// inside lpmFollowQuiet, so no new activation went out, and a stale refusal would have
// rebooted a bar that plays.
func TestProcessorPickClearsTheRefusal(t *testing.T) {
	t.Parallel()

	var reboots int

	sess, _ := refusedSession(t, &reboots)

	flagged := false
	sess.l.Problem = func(refused bool) { flagged = refused }

	pick := make([]byte, lpmActivateLen)
	binary.BigEndian.PutUint32(pick, lpmSourceModule)
	sess.frame(t.Context(), lpmFrame(lpmProcessor, lpmActivate, pick))
	sess.checkSilence()

	if reboots != 0 || flagged {
		t.Fatalf("after the processor's own pick: %d reboots, flag %v; want none", reboots, flagged)
	}
}
