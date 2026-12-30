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
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/stein155/soundtap/app/internal/atomicjson"
	"github.com/stein155/soundtap/app/internal/oplock"
	"github.com/stein155/soundtap/app/internal/podcasts"
	"github.com/stein155/soundtap/app/internal/speaker"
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
	link.ramLog = filepath.Join(t.TempDir(), "soundtap.log") // none: nothing to save

	err := os.WriteFile(link.persistentPath, nil, 0o600)
	if err != nil {
		t.Fatal(err)
	}

	return link
}

// A processor silent past lpmGiveUp gets one bar reboot (op 0x08, no payload) per run, and
// the mark and the log's last lpmLogKeep bytes are on disk when it goes out.
func TestCheckSilenceRebootsTheBarOncePerRun(t *testing.T) {
	t.Parallel()

	for _, last := range []int64{1, 0} {
		talked := last != 0
		link := persistentLink(t)

		ramLog := bytes.Repeat([]byte("log line\n"), lpmLogKeep/4)

		err := os.WriteFile(link.ramLog, ramLog, 0o600)
		if err != nil {
			t.Fatal(err)
		}

		var reboots int

		sess := newTestSession(t, nil, func(_ string, frame []byte) {
			if frame[1] != lpmReboot {
				return
			}

			reboots++

			saved, err := os.ReadFile(link.bootLog)
			if err != nil || !bytes.Equal(saved, ramLog[len(ramLog)-lpmLogKeep:]) {
				t.Errorf("log before the reboot frame: %d bytes, %v; want the last %d", len(saved), err, lpmLogKeep)
			}

			want := lpmFrame(lpmProcessor, lpmReboot, nil)
			if !bytes.Equal(frame, want) || frame[0] != 0x62 || !lpmValid(frame) {
				t.Errorf("reboot frame % x, want % x", frame[:8], want[:8])
			}

			var mark rebootMark

			err = atomicjson.Load(link.rebootPath, &mark)
			if err != nil || mark.Sent.IsZero() || mark.Answered || mark.Talked != talked {
				t.Errorf("mark before the frame = %+v, %v", mark, err)
			}
		})
		sess.l = link

		silentFor(sess, lpmGiveUp+time.Second, last)

		for range 3 {
			sess.checkSilence(t.Context())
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
		sess.checkSilence(t.Context())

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

// Key frames and content requests have a queue of their own: with the other queue full and
// the handler busy, a press, a content request and a release still get through, in order.
func TestReadKeepsKeyFramesInOrder(t *testing.T) {
	t.Parallel()

	sess := newTestSession(t, nil, func(string, []byte) {})
	queue, keys := make(chan []byte), make(chan []byte, lpmKeyQueue)

	sent := make([][]byte, 0, 3)

	for step := range 3 {
		// A content request goes with the keys, so it keeps its place between a press and
		// its release.
		op := byte(lpmKey)
		if step == 1 {
			op = lpmContent
		}

		key := lpmFrame(lpmProcessor, op, []byte{byte(step)})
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
		sess.checkSilence(t.Context())
	}

	if reboots != 1 || !sess.rebootTried {
		t.Fatalf("%d reboots over 3 checks, want 1", reboots)
	}

	mark, err := sess.l.loadRebootMark()
	if err != nil || mark.Why != lpmRefusedWhy {
		t.Fatalf("mark = %+v, %v", mark, err)
	}

	sess.act.sent(lpmSourceModule, sess.mono())
	sess.checkSilence(t.Context())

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

		sess.checkSilence(t.Context())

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
	sess.checkSilence(t.Context())

	if reboots != 0 || flagged {
		t.Fatalf("after the processor's own pick: %d reboots, flag %v; want none", reboots, flagged)
	}
}

const testStation = "http://radio.example/538"

// loadIntent reads link's resume intent; ok is false when there is none.
func loadIntent(t *testing.T, link *Link) (resumeIntent, bool) {
	t.Helper()

	var intent resumeIntent

	_, err := os.Stat(link.resumePath)
	if errors.Is(err, os.ErrNotExist) {
		return intent, false
	}

	err = atomicjson.Load(link.resumePath, &intent)
	if err != nil {
		t.Fatal(err)
	}

	return intent, true
}

// Only the SoundTouch 300's refusal path leaves an intent, with what played, its volume and
// the processor's answers. A reboot that does not go out, the silence path's, or the
// Lifestyle's leaves none.
func TestResumeIntentOnlyFromRefusal(t *testing.T) {
	t.Parallel()

	silence := newTestSession(t, nil, func(string, []byte) {})
	silence.l = persistentLink(t)
	silence.l.ResumeAfterReboot = true
	silentFor(silence, lpmGiveUp+time.Second, 1)
	silence.checkSilence(t.Context())

	if _, ok := loadIntent(t, silence.l); ok {
		t.Fatal("the silence path's reboot left a resume intent")
	}

	for _, test := range []struct {
		name            string
		resume, blocked bool
		reboots         int
		intent          bool
	}{
		{"st300", true, false, 1, true},
		{"blocked", true, true, 0, false},
		{"lifestyle", false, false, 1, false},
	} {
		var reboots int

		sess, spk := refusedSession(t, &reboots)
		sess.l.ResumeAfterReboot = test.resume

		err := spk.Select(t.Context(), "TUNEIN", "stationurl", testStation, "Radio 538", "", "")
		if err == nil {
			err = spk.SetVolume(t.Context(), 3)
		}

		if test.blocked { // an unanswered reboot: rebootBar sends no other
			err = errors.Join(err, atomicjson.Write(sess.l.rebootPath, newMark(time.Now(), false), rebootMarkMode))
		}

		if err != nil {
			t.Fatal(err)
		}

		sess.checkSilence(t.Context())

		intent, found := loadIntent(t, sess.l)
		if reboots != test.reboots || found != test.intent {
			t.Errorf("%s: %d reboots, intent %v", test.name, reboots, found)
		}

		if found && (intent.Location != testStation || intent.Source != "TUNEIN" || intent.Volume != 3 ||
			intent.Answers != "source 9 status 0" || time.Since(intent.At) > time.Minute) {
			t.Errorf("%s: intent %+v", test.name, intent)
		}
	}
}

// A podcast that plays is written to the intent as its episode and how far it was, less the
// time it played into the processor that refused it, and the resume has that episode looked
// up again from there: its location alone is a plain file, which would start at its
// beginning and be followed as no podcast.
func TestResumeGoesOnWithAPodcast(t *testing.T) {
	t.Parallel()

	const feed, startedAt = "https://feeds.example.org/a.xml", 20 * time.Minute

	var reboots int

	before, played := refusedSession(t, &reboots)
	before.l.ResumeAfterReboot = true

	err := played.PlayPodcast(t.Context(), &podcasts.Track{
		Feed: feed, Episode: "1", URL: "https://media.example.org/1.mp3?subscriber=s3cr3t",
		Title: "One", Show: "Broncode",
		Start: startedAt, Duration: time.Hour,
	}, "resume:"+feed)
	if err == nil {
		err = played.SetVolume(t.Context(), 3)
	}

	if err != nil {
		t.Fatal(err)
	}

	before.checkSilence(t.Context())

	intent, found := loadIntent(t, before.l)
	if !found || intent.Podcast != (speaker.Podcast{Feed: feed, Episode: "1"}) || !intent.replayable() ||
		intent.Position >= startedAt || intent.Position < startedAt-time.Minute {
		t.Fatalf("intent %+v, found %v", intent, found)
	}

	sess, spk, _ := resumeSession(t, 0)

	// A private feed's episode carries the subscriber's token; the log line of the resume
	// leaves it out.
	var logged bytes.Buffer

	sess.log = slog.New(slog.NewTextHandler(&logged, nil))

	type lookup struct {
		feed, episode string
		from          time.Duration
	}

	asked := make(chan lookup, 1)

	spk.SetPodcasts(podcasts.Hooks{
		Ask: func(uint64, string) {},
		Resume: func(_ uint64, show, episode string, from time.Duration) {
			asked <- lookup{feed: show, episode: episode, from: from}
		},
		Left: nil,
	})

	intent.At = time.Now()

	err = errors.Join(
		atomicjson.Write(sess.l.resumePath, intent, rebootMarkMode),
		atomicjson.Write(sess.l.rebootPath, refusalMark(&intent, time.Second), rebootMarkMode),
	)
	if err != nil {
		t.Fatal(err)
	}

	sess.resume(t.Context())

	select {
	case got := <-asked:
		if got != (lookup{feed: feed, episode: "1", from: intent.Position}) {
			t.Errorf("looked up %+v, want episode 1 from %v", got, intent.Position)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the episode was not looked up")
	}

	playing, err := spk.NowPlaying(t.Context())
	if err != nil || playing.Source != "UPNP" || playing.Location != "" || playing.Podcast.Feed != feed {
		t.Errorf("plays %+v, %v; want the show, waiting for its episode", playing, err)
	}

	if !strings.Contains(logged.String(), "lpm resuming") || strings.Contains(logged.String(), "s3cr3t") {
		t.Errorf("log:\n%s", logged.String())
	}
}

// intentAt is an intent from at to play slot, or source at location, at volume 3.
func intentAt(at time.Time, slot int, source, location string) resumeIntent {
	return resumeIntent{
		At: at, Slot: slot, Source: source, Location: location, Name: "", Art: "", Volume: 3, Answers: "",
	}
}

// refusalMark is the refusal path's reboot mark, written gap after intent, and answered.
func refusalMark(intent *resumeIntent, gap time.Duration) rebootMark {
	return rebootMark{Sent: intent.At.Add(gap), Why: lpmRefusedWhy, Silent: "0s", Talked: true, Answered: true}
}

// The intent plays only after the refusal reboot that wrote it, while it is fresh and names
// something, nothing plays, and the volume is the one it played at.
func TestResumeSkip(t *testing.T) {
	t.Parallel()

	now := time.Now()
	standby := speakerstate.New().StatusSnapshot()
	standby.Volume = 3

	if !standby.Standby || standby.PlayStatus != playStopped {
		t.Fatalf("a new speaker: %+v", standby)
	}

	preset := intentAt(now, 1, "", "")
	silence := refusalMark(&preset, time.Second)
	silence.Why = "processor gave up on the module"
	before, after := refusalMark(&preset, -time.Second), refusalMark(&preset, 2*lpmResumeMarkGap)

	for _, test := range []struct {
		name   string
		intent resumeIntent
		mark   *rebootMark
		status func(*speakerstate.StatusSnapshot)
		want   bool
	}{
		{"fresh", intentAt(now.Add(-time.Minute), 0, "TUNEIN", testStation), nil, nil, true},
		{"media server", intentAt(now, 0, "UPNP", testStation), nil, nil, true},
		{"preset", preset, nil, nil, true},
		{"idle", preset, nil, func(s *speakerstate.StatusSnapshot) { s.Standby, s.Source = false, "TUNEIN" }, true},
		{"silence reboot", preset, &silence, nil, false},
		{"mark before", preset, &before, nil, false},
		{"mark long after", preset, &after, nil, false},
		{"old", intentAt(now.Add(-lpmResumeWithin), 1, "", ""), nil, nil, false},
		{"ahead", intentAt(now.Add(time.Minute), 1, "", ""), nil, nil, false},
		{"airplay", intentAt(now, 0, "AIRPLAY", ""), nil, nil, false},
		{"no location", intentAt(now, 0, "TUNEIN", ""), nil, nil, false},
		{"plays", preset, nil, func(s *speakerstate.StatusSnapshot) {
			s.Standby, s.Source, s.PlayStatus = false, "TUNEIN", playBuffering
		}, false},
		{"tv", preset, nil, func(s *speakerstate.StatusSnapshot) { s.Standby, s.Source = false, SourceProduct }, false},
		{"volume", preset, nil, func(s *speakerstate.StatusSnapshot) { s.Volume = 6 }, false},
	} {
		status := standby
		if test.status != nil {
			test.status(&status)
		}

		mark := refusalMark(&test.intent, time.Second)
		if test.mark != nil {
			mark = *test.mark
		}

		if why := resumeSkip(&test.intent, &mark, &status, now); (why == "") != test.want {
			t.Errorf("%s: skip %q, want resume %v", test.name, why, test.want)
		}
	}
}

// recorder keeps what a session sends, for the order of the frames.
type recorder struct {
	mu     sync.Mutex
	frames []string
}

func (r *recorder) send(_ string, frame []byte) {
	r.mu.Lock()
	defer r.mu.Unlock()

	arg := strconv.FormatUint(uint64(binary.BigEndian.Uint32(frame[lpmPayloadAt:])), 10)

	switch frame[1] {
	case lpmVolume:
		r.frames = append(r.frames, "volume "+arg)
	case lpmActivate:
		r.frames = append(r.frames, "activate "+arg)
	default:
		r.frames = append(r.frames, "op "+strconv.Itoa(int(frame[1])))
	}
}

func (r *recorder) list() []string {
	r.mu.Lock()
	defer r.mu.Unlock()

	return slices.Clone(r.frames)
}

// resumeSession is a session past the processor's first answer, with the clock set, whose
// SoundTouch 300 is in standby at volume 3 with testStation on preset 1, and a fresh
// intent on disk to play slot (or testStation with slot 0) at 3, after its refusal reboot.
func resumeSession(t *testing.T, slot int) (*session, *speakerstate.Speaker, *recorder) {
	t.Helper()

	spk := speakerstate.New()
	sent := &recorder{mu: sync.Mutex{}, frames: nil}

	sess := newTestSession(t, spk, sent.send)
	sess.l = persistentLink(t)
	sess.l.clockSynced = func() bool { return true }
	sess.l.ResumeAfterReboot = true
	sess.l.ownsVolume.Store(true)

	intent := intentAt(time.Now(), 0, "TUNEIN", testStation)
	if slot > 0 {
		intent = intentAt(time.Now(), slot, "", "")
	}

	err := errors.Join(
		spk.StorePreset(t.Context(), 1, "TUNEIN", "stationurl", testStation, "Radio 538", ""),
		spk.SetVolume(t.Context(), 3),
		atomicjson.Write(sess.l.resumePath, intent, rebootMarkMode),
		atomicjson.Write(sess.l.rebootPath, refusalMark(&intent, time.Second), rebootMarkMode),
	)
	if err != nil {
		t.Fatal(err)
	}

	if !spk.IsStandby() {
		t.Fatal("a new speaker is not in standby")
	}

	return sess, spk, sent
}

// resumed says whether spk plays testStation at volume 3, from slot.
func resumed(t *testing.T, spk *speakerstate.Speaker, slot int) bool {
	t.Helper()

	playing, err := spk.NowPlaying(t.Context())
	if err != nil {
		t.Fatal(err)
	}

	return playing.Location == testStation && spk.StatusSnapshot().Volume == 3 && spk.SelectedSlot() == slot
}

// Both ways of resuming hand the processor the speaker's level before the activation of the
// module's input, and keep the mixer silent while the wake hands it over; then it plays at
// unity, at the level it played at.
func TestResumeVolumeBeforeSound(t *testing.T) {
	t.Parallel()

	for _, slot := range []int{0, 1} {
		sess, spk, sent := resumeSession(t, slot)

		ctx, stop := context.WithCancel(t.Context())
		follow := make(chan struct{})

		go func() {
			defer close(follow)

			sess.followPlayback(ctx)
		}()

		sess.resume(ctx)

		if level := sess.l.MixerLevel(3); level != 0 {
			t.Errorf("slot %d: the mixer plays at %d right after the resume, want 0", slot, level)
		}

		for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); {
			if slices.Contains(sent.list(), "activate 9") {
				break
			}

			time.Sleep(10 * time.Millisecond)
		}

		frames := sent.list()
		if volume, activate := slices.Index(frames, "volume 3"), slices.Index(frames, "activate 9"); volume < 0 ||
			activate < volume {
			t.Errorf("slot %d: frames %v, want volume 3 before activate 9", slot, frames)
		}

		if !resumed(t, spk, slot) {
			t.Errorf("slot %d: not resumed: %+v", slot, spk.StatusSnapshot())
		}

		sess.l.quietUntil.Store(0) // lpmResumeQuiet is over

		if level := sess.l.MixerLevel(3); level != mixerUnity {
			t.Errorf("slot %d: the mixer plays at %d after the quiet, want unity", slot, level)
		}

		stop()
		<-follow
	}
}

// processorFrame is a frame from the processor to the module: the first answer of a run.
func processorFrame() []byte {
	frame := activatedFrame(lpmSourceModule, 1)
	frame[0] = lpmProcessor<<lpmAddrBits | lpmModule

	return frame
}

// The processor back after the bar reboot plays the intent once, after the first frame's
// own work, and the intent is gone after it. A first answer that is not after a reboot
// removes an intent a run left behind, and plays nothing.
func TestResumeOnce(t *testing.T) {
	t.Parallel()

	sess, spk, _ := resumeSession(t, 0)
	sess.l.ownsVolume.Store(false)

	mark, err := sess.l.loadRebootMark()
	if err == nil {
		mark.Answered = false
		err = atomicjson.Write(sess.l.rebootPath, mark, rebootMarkMode)
	}

	if err != nil {
		t.Fatal(err)
	}

	sess.frame(t.Context(), processorFrame())

	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline) && spk.IsStandby(); {
		time.Sleep(10 * time.Millisecond)
	}

	if !resumed(t, spk, 0) {
		t.Fatalf("after the first frame: %+v", spk.StatusSnapshot())
	}

	if _, ok := loadIntent(t, sess.l); ok {
		t.Fatal("the intent is still there after the resume")
	}

	if sess.l.markAnswered(sess.log) {
		t.Fatal("markAnswered reported the processor back twice")
	}

	err = spk.EnterStandby(t.Context())
	if err != nil {
		t.Fatal(err)
	}

	sess.resume(t.Context())

	if !spk.IsStandby() {
		t.Fatal("a second resume played")
	}

	// A run whose processor was not rebooted: the intent left behind goes, unplayed.
	orphan, spk, _ := resumeSession(t, 0)
	orphan.l.ownsVolume.Store(false)
	orphan.frame(t.Context(), processorFrame())

	if _, ok := loadIntent(t, orphan.l); ok || !spk.IsStandby() {
		t.Fatalf("orphan intent: still there %v, standby %v", ok, spk.IsStandby())
	}
}

// A user action that shows (a volume change, playback), an old intent, one that is not the
// refusal reboot's, a broken file, a failed attempt or the Lifestyle plays nothing, and
// each but the Lifestyle's and the one that cannot be removed takes the intent away.
func TestResumeSkips(t *testing.T) {
	t.Parallel()

	type setup func(context.Context, *session, *speakerstate.Speaker) context.Context

	writeIntent := func(change func(*resumeIntent)) setup {
		return func(ctx context.Context, s *session, _ *speakerstate.Speaker) context.Context {
			intent, _ := loadIntent(t, s.l)
			change(&intent)
			_ = atomicjson.Write(s.l.resumePath, intent, rebootMarkMode)

			return ctx
		}
	}

	for _, test := range []struct {
		name  string
		set   setup
		stays bool
	}{
		{"volume", func(ctx context.Context, _ *session, spk *speakerstate.Speaker) context.Context {
			_ = spk.SetVolume(ctx, 6)

			return ctx
		}, false},
		{"plays", func(ctx context.Context, _ *session, spk *speakerstate.Speaker) context.Context {
			_ = spk.Select(ctx, "UPNP", "", "http://nas.example/song.flac", "Song", "", "")

			return ctx
		}, false},
		{"old", writeIntent(func(i *resumeIntent) { i.At = i.At.Add(-lpmResumeWithin - time.Second) }), false},
		{"zero time", writeIntent(func(i *resumeIntent) { i.At = time.Time{} }), false},
		{"silence reboot", func(ctx context.Context, s *session, _ *speakerstate.Speaker) context.Context {
			mark, _ := s.l.loadRebootMark()
			mark.Why = "processor gave up on the module"
			_ = atomicjson.Write(s.l.rebootPath, mark, rebootMarkMode)

			return ctx
		}, false},
		{"corrupt", func(ctx context.Context, s *session, _ *speakerstate.Speaker) context.Context {
			_ = os.WriteFile(s.l.resumePath, []byte("{"), 0o600)

			return ctx
		}, false},
		{"unremovable", func(ctx context.Context, s *session, _ *speakerstate.Speaker) context.Context {
			s.l.removeFile = func(string) error { return os.ErrPermission }

			return ctx
		}, true},
		{"failure", func(ctx context.Context, _ *session, _ *speakerstate.Speaker) context.Context {
			ended, cancel := context.WithCancel(ctx)
			cancel()

			return ended
		}, false},
		{"lifestyle", func(ctx context.Context, s *session, _ *speakerstate.Speaker) context.Context {
			s.l.ResumeAfterReboot = false

			return ctx
		}, true},
	} {
		sess, spk, _ := resumeSession(t, 0)

		sess.resume(test.set(t.Context(), sess, spk))

		_, err := os.Stat(sess.l.resumePath)
		if (err == nil) != test.stays {
			t.Errorf("%s: intent there %v, want %v", test.name, err == nil, test.stays)
		}

		if resumed(t, spk, 0) || sess.l.MixerLevel(3) == 0 {
			t.Errorf("%s: resumed, or the mixer is held: %+v", test.name, spk.StatusSnapshot())
		}
	}
}

// Before NTP has set the clock the resume waits; a clock set late still plays a fresh
// intent, and the end of the run while it waits plays nothing.
func TestResumeWaitsForTheClock(t *testing.T) {
	t.Parallel()

	late, spk, _ := resumeSession(t, 0)

	var asked atomic.Int32

	late.l.clockSynced = func() bool { return asked.Add(1) > 2 }
	late.resume(t.Context())

	if !resumed(t, spk, 0) || asked.Load() != 3 {
		t.Fatalf("clock set late: resumed %v after %d looks", resumed(t, spk, 0), asked.Load())
	}

	never, spk, _ := resumeSession(t, 0)
	never.l.clockSynced = func() bool { return false }

	ctx, stop := context.WithTimeout(t.Context(), 50*time.Millisecond)
	defer stop()

	never.resume(ctx)

	if _, ok := loadIntent(t, never.l); ok || !spk.IsStandby() {
		t.Fatalf("run ended while waiting: intent there %v, standby %v", ok, spk.IsStandby())
	}
}

// No resume while a firmware operation runs, and the intent goes all the same; a resume
// releases the operation lock after it.
func TestResumeNotDuringAnInstall(t *testing.T) { //nolint:paralleltest // swaps oplock.Path
	oplock.Path = filepath.Join(t.TempDir(), "operation.lock")
	defer func() { oplock.Path = "" }()

	sess, spk, _ := resumeSession(t, 0)

	var install oplock.Lock

	install.Lock()
	sess.resume(t.Context())
	install.Unlock()

	if !spk.IsStandby() {
		t.Fatal("resumed during an install")
	}

	if _, ok := loadIntent(t, sess.l); ok {
		t.Fatal("the intent is still there")
	}

	sess, spk, _ = resumeSession(t, 1)
	sess.resume(t.Context())

	if !resumed(t, spk, 1) || !install.TryLock() {
		t.Fatal("no resume, or the operation lock is still held after it")
	}

	install.Unlock()
}

// Right after syslogd moved a full log to soundtap.log.0 and started an empty one, the save
// takes the rest of its lpmLogKeep bytes from the moved copy: the reboot's cause is there.
func TestCopyTailReachesIntoTheRotatedLog(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	src, dst := filepath.Join(dir, "soundtap.log"), filepath.Join(dir, "current-boot.log")
	old := bytes.Repeat([]byte("old line\n"), lpmLogKeep/4)
	live := []byte("fresh line\n")

	if os.WriteFile(src+".0", old, 0o600) != nil || os.WriteFile(src, live, 0o600) != nil {
		t.Fatal("writing the logs")
	}

	err := copyTail(src, dst, lpmLogKeep)
	if err != nil {
		t.Fatal(err)
	}

	want := slices.Concat(old[len(old)-(lpmLogKeep-len(live)):], live)
	if saved, _ := os.ReadFile(dst); !bytes.Equal(saved, want) {
		t.Fatalf("saved %d bytes, want %d ending in the live log", len(saved), len(want))
	}
}

// A FIFO in place of the rotated log is not read: opening it would wait for a writer.
func TestCopyTailSkipsAFIFOForTheRotatedLog(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	src, dst := filepath.Join(dir, "soundtap.log"), filepath.Join(dir, "current-boot.log")

	if syscall.Mkfifo(src+".0", 0o600) != nil || os.WriteFile(src, []byte("line\n"), 0o600) != nil {
		t.Fatal("writing the logs")
	}

	err := copyTail(src, dst, lpmLogKeep)
	if saved, _ := os.ReadFile(dst); err != nil || string(saved) != "line\n" {
		t.Fatalf("saved %q, %v", saved, err)
	}
}
