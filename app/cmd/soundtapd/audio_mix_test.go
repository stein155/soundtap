// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package main

import (
	"bytes"
	"context"
	"encoding/binary"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/stein155/soundtap/app/internal/audio"
	"github.com/stein155/soundtap/app/internal/hw"
	"github.com/stein155/soundtap/app/internal/hw/model"
	"github.com/stein155/soundtap/app/internal/speakerstate"
	"github.com/stein155/soundtap/app/internal/testexec"
)

func TestOpenAudioSinkModes(t *testing.T) {
	log := slog.New(slog.DiscardHandler)

	discard, err := openAudioSink(context.Background(), "-", defaultSinkTiming(), log)
	if err != nil || discard.w == nil || !discard.paced || discard.close() != nil {
		t.Fatalf("discard sink = (%v, %v, %v)", discard.w, discard.paced, err)
	}

	emptySink, err := openAudioSink(context.Background(), "alsa:", defaultSinkTiming(), log)
	if err == nil || emptySink.w != nil {
		t.Fatal("empty ALSA target accepted")
	}

	dir := t.TempDir()

	err = testexec.WriteFile(filepath.Join(dir, "aplay"), []byte("#!/bin/sh\ncat >/dev/null\n"), 0o755)
	if err != nil {
		t.Fatal(err)
	}

	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))

	piped, err := openAudioSink(context.Background(), "alsa:plughw:0,0", defaultSinkTiming(), log)
	if err != nil {
		t.Fatal(err)
	}

	if piped.paced {
		t.Fatal("ALSA pipe must use hardware backpressure as its only clock")
	}

	err = piped.close()
	if err != nil {
		t.Fatal(err)
	}
}

// Each McASP card plays at its own format and rate, on firmware only.
//   - The WLA's analog card is the same 46875 Hz S32_LE link as the ST10's. Left on S16 it
//     applied low volumes in 16 bits and zeroed quiet passages at 2 %.
//   - The ST10 on the mainline kernel keeps plughw: its link runs at 46875 Hz only, so the
//     raw device at the nominal rate cannot be opened at all. Opening hw:0,0 there left
//     "Broken configuration for this PCM" in the log and restarted the mixer pump every two
//     seconds. At the card's own format and rate plughw converts nothing.
//   - The ST20's hw:0,0 accepts 48000 and quietly runs at 46875, so the rate has to be asked
//     for, not left to aplay's "nearest".
func TestFirmwareSinkFormatPerModel(t *testing.T) {
	t.Setenv("SOUNDTAP_FIRMWARE", "1")

	for _, test := range []struct {
		name, device, format string
		rate                 int
	}{
		{model.WLA, "plughw:0,0", formatS32, mcaspCardRate},
		{model.ST10, "plughw:0,0", formatS32, mcaspCardRate},
		{model.ST20, "hw:0,0", formatS32, mcaspCardRate},
		{model.ST300, "plughw:0,0", "S16_LE", audio.SinkRate},
	} {
		device, format, rate := alsaSinkFormat(test.name, "plughw:0,0")
		if device != test.device || format != test.format || rate != test.rate {
			t.Errorf("%s: %s %s %d, want %s %s %d",
				test.name, device, format, rate, test.device, test.format, test.rate)
		}
	}
}

// The format and rate the model asks for reach aplay's arguments.
func TestFirmwareSinkPassesTheFormatToAplay(t *testing.T) {
	dir := t.TempDir()
	args := filepath.Join(dir, "args")

	script := "#!/bin/sh\nprintf '%s\\n' \"$@\" >\"$ARGS\"\ncat >/dev/null\n"

	err := testexec.WriteFile(filepath.Join(dir, "aplay"), []byte(script), 0o755)
	if err != nil {
		t.Fatal(err)
	}

	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("ARGS", args)
	t.Setenv("SOUNDTAP_FIRMWARE", "1")

	opened, err := openAudioSink(context.Background(), "alsa:plughw:0,0", defaultSinkTiming(), quietLog())
	if err != nil {
		t.Fatal(err)
	}

	err = opened.close()
	if err != nil {
		t.Fatal(err)
	}

	got, err := os.ReadFile(args)
	if err != nil {
		t.Fatal(err)
	}

	device, format, rate := alsaSinkFormat(board.Name, "plughw:0,0")
	if want := fmt.Sprintf("%s\n-t\nraw\n-f\n%s\n-r\n%d\n", device, format, rate); !bytes.Contains(got, []byte(want)) {
		t.Fatalf("aplay args = %q, want %q in them", got, want)
	}
}

func TestTapFailureDoesNotBreakPrimaryAudio(t *testing.T) {
	t.Parallel()

	var primary bytes.Buffer

	pcm := []byte("pcm")

	stalls := newTapStalls(audio.BytesPerSecond, quietLog())

	n, err := newTapWriter(&primary, -1, new(atomic.Bool), stalls).Write(pcm)
	if err != nil || n != len(pcm) || !bytes.Equal(primary.Bytes(), pcm) {
		t.Fatalf("write = (%d, %v, %q)", n, err, primary.Bytes())
	}
}

func TestTapCarriesAudioBeforeTheVolume(t *testing.T) {
	t.Parallel()

	reader, writer, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer reader.Close()
	defer writer.Close()

	pcm := []byte{0x00, 0x40, 0x00, 0xc0} // two S16 samples, +0.5 and -0.5

	var primary bytes.Buffer

	stalls, _ := testTapStalls(audio.BytesPerSecond, quietLog())
	tap := newTapWriter(&primary, int(writer.Fd()), new(atomic.Bool), stalls)
	// Solo: the DAC gets its audio, the tap nothing.
	tap.Tap([]byte{1, 2, 3, 4})

	_, err = tap.WriteGain([]byte{1, 2, 3, 4}, 0.1)
	if err != nil || primary.Len() != 4 {
		t.Fatalf("solo write = %v, primary %d bytes", err, primary.Len())
	}

	tap.on.Store(true)
	tap.Tap(pcm)

	_, err = tap.WriteGain(pcm, 0.1)
	if err != nil {
		t.Fatal(err)
	}

	got := make([]byte, len(pcm))

	_, err = io.ReadFull(reader, got)
	if err != nil || !bytes.Equal(got, pcm) {
		t.Fatalf("tap = %x (%v), want the unscaled %x and nothing from the solo write", got, err, pcm)
	}
}

// blocksHealth is Mixer health with only the blocks of sound counted: source blocks in,
// sink blocks out.
func blocksHealth(source, sink uint64) audio.Health {
	return audio.Health{
		BusBytes: 0, SourceBytes: 0, SourceNonzeroBlocks: source,
		MixedBytes: 0, MixedNonzeroBlocks: 0,
		SinkBytes: 0, SinkNonzeroBlocks: sink,
		Underruns: 0, NewSourceStarts: 0,
	}
}

func TestPCMFlowRequiresSourceAndSink(t *testing.T) {
	t.Parallel()

	base := blocksHealth(4, 7)
	if pcmFlowStarted(&base, new(blocksHealth(5, 7))) {
		t.Fatal("source-only flow opened mute")
	}

	if pcmFlowStarted(&base, new(blocksHealth(4, 8))) {
		t.Fatal("sink-only flow opened mute")
	}

	if !pcmFlowStarted(&base, new(blocksHealth(5, 8))) {
		t.Fatal("source+sink flow did not open mute")
	}
}

func TestS32WriterExpandsSamples(t *testing.T) {
	t.Parallel()

	var dst bytes.Buffer

	pcm := []byte{0x01, 0x80, 0xff, 0x7f}
	n, err := audio.NewS32Writer(&dst, audio.SampleRate).Write(pcm)

	want := []byte{0, 0, 0x01, 0x80, 0, 0, 0xff, 0x7f}
	if err != nil || n != len(pcm) || !bytes.Equal(dst.Bytes(), want) {
		t.Fatalf("write = (%d, %v, %x), want %x", n, err, dst.Bytes(), want)
	}
}

func TestDelayWriter(t *testing.T) {
	t.Parallel()

	var (
		dst    bytes.Buffer
		blocks atomic.Int64
	)
	blocks.Store(1)

	delay := newDelayWriter(&dst, &blocks)

	_, err := delay.Write([]byte{1, 2})
	if err != nil {
		t.Fatal(err)
	}

	_, err = delay.Write([]byte{3, 4})
	if err != nil {
		t.Fatal(err)
	}

	if got, want := dst.Bytes(), []byte{0, 0, 1, 2}; !bytes.Equal(got, want) {
		t.Fatalf("delayed = %v, want %v", got, want)
	}
}

// TestShouldMute pins the mute decision, above all that a latched amp fault keeps the
// amp muted even when a source is playing and PCM is flowing. trackOwnership rewrites
// the mute GPIO every 50 ms, so leaving the fault out of this expression silently
// undoes the protection runAmpFault applies on the rising edge.
func TestShouldMute(t *testing.T) {
	t.Parallel()

	for _, row := range []struct {
		name                                          string
		ampFault, idle, codecReady, flowing, ampReady bool
		want                                          bool
	}{
		{"playing normally", false, false, true, true, true, false},
		{"amp fault while playing", true, false, true, true, true, true},
		{"amp fault while idle", true, true, false, false, true, true},
		{"idle", false, true, true, true, true, true},
		{"codec not ready", false, false, false, true, true, true},
		{"no pcm flowing yet", false, false, true, false, true, true},
		{"amp waking", false, false, true, true, false, true},
	} {
		t.Run(row.name, func(t *testing.T) {
			t.Parallel()

			if got := shouldMute(row.ampFault, row.idle, row.codecReady, row.flowing, row.ampReady); got != row.want {
				t.Errorf("shouldMute(fault=%v, idle=%v, codec=%v, flowing=%v) = %v, want %v",
					row.ampFault, row.idle, row.codecReady, row.flowing, got, row.want)
			}
		})
	}
}

func TestMuteDelay(t *testing.T) {
	t.Parallel()

	now := time.Unix(100, 0)

	mute := muteDelay{muted: true, wantSince: time.Time{}}
	if !mute.step(true, false, now) {
		t.Fatal("a muted amp was unmuted")
	}

	if mute.step(false, false, now) {
		t.Fatal("unmute was delayed")
	}

	stop := now.Add(time.Minute)
	if mute.step(true, false, stop) || mute.step(true, false, stop.Add(ampMuteDelay-time.Millisecond)) {
		t.Fatal("muted before the delay, on the tail of the audio")
	}

	if !mute.step(true, false, stop.Add(ampMuteDelay)) {
		t.Fatal("not muted after the delay")
	}

	mute.step(false, false, stop.Add(2*time.Second))

	if mute.step(true, false, stop.Add(3*time.Second)) || mute.step(false, false, stop.Add(3500*time.Millisecond)) {
		t.Fatal("a quick source switch muted the amp")
	}

	if mute.step(true, false, stop.Add(4*time.Second)) || !mute.step(true, true, stop.Add(4050*time.Millisecond)) {
		t.Fatal("a fault or power loss did not mute at once")
	}
}

// enabledAmpSequence is the amp power sequence of a board with an amp-power GPIO, before
// its first step.
func enabledAmpSequence() ampSequence {
	return ampSequence{
		enabled: true, delay: ampPowerDelay, initialized: false, idle: false, powered: false, ready: false, warm: false,
		changedAt: time.Time{},
	}
}

func TestAmpSequenceStandbyAndWake(t *testing.T) {
	t.Parallel()

	now := time.Unix(100, 0)

	amp := enabledAmpSequence()
	if changed, powered, ready := amp.step(true, now); !changed || !powered || ready {
		t.Fatalf("initial standby = changed %v powered %v ready %v", changed, powered, ready)
	}

	if changed, _, _ := amp.step(true, now.Add(ampPowerDelay-time.Millisecond)); changed {
		t.Fatal("amp powered down before standby delay")
	}

	if changed, powered, ready := amp.step(true, now.Add(ampPowerDelay)); !changed || powered || ready {
		t.Fatalf("power-down = changed %v powered %v ready %v", changed, powered, ready)
	}

	wake := now.Add(4 * time.Second)
	if changed, powered, ready := amp.step(false, wake); !changed || !powered || ready {
		t.Fatalf("wake edge = changed %v powered %v ready %v", changed, powered, ready)
	}

	if _, _, ready := amp.step(false, wake.Add(ampPowerDelay-time.Millisecond)); ready {
		t.Fatal("amp became ready before wake delay")
	}

	if changed, powered, ready := amp.step(false, wake.Add(ampPowerDelay)); changed || !powered || !ready {
		t.Fatalf("wake complete = changed %v powered %v ready %v", changed, powered, ready)
	}
}

// The SoundTouch 30's amplifier stays muted, and powered, for its own four seconds.
func TestAmpSequenceTakesTheModelsDelay(t *testing.T) {
	t.Parallel()

	const st30Delay = 4 * time.Second

	now := time.Unix(400, 0)
	amp := enabledAmpSequence()
	amp.delay = st30Delay
	amp.step(false, now)

	if _, _, ready := amp.step(false, now.Add(st30Delay-time.Millisecond)); ready {
		t.Fatal("unmuted before the model's delay")
	}

	if _, _, ready := amp.step(false, now.Add(st30Delay)); !ready {
		t.Fatal("still not ready after the model's delay")
	}

	idle := now.Add(time.Minute)
	amp.step(true, idle)

	if changed, _, _ := amp.step(true, idle.Add(st30Delay-time.Millisecond)); changed {
		t.Fatal("powered down before the model's delay")
	}

	if changed, powered, _ := amp.step(true, idle.Add(st30Delay)); !changed || powered {
		t.Fatal("not powered down after the model's delay")
	}
}

func TestAmpSequenceExplicitlyPowersOnAfterRestart(t *testing.T) {
	t.Parallel()

	amp := enabledAmpSequence()

	now := time.Unix(300, 0)
	if changed, powered, ready := amp.step(false, now); !changed || !powered || ready {
		t.Fatalf("initial wake = changed %v powered %v ready %v", changed, powered, ready)
	}

	if _, _, ready := amp.step(false, now.Add(ampPowerDelay)); !ready {
		t.Fatal("initial wake did not become ready after delay")
	}
}

func TestAmpSequenceCancelsShortStandby(t *testing.T) {
	t.Parallel()

	now := time.Unix(200, 0)
	amp := enabledAmpSequence()
	amp.step(false, now)
	amp.step(false, now.Add(ampPowerDelay))
	amp.step(true, now.Add(4*time.Second))

	if changed, powered, ready := amp.step(false, now.Add(5*time.Second)); changed || !powered || !ready {
		t.Fatalf("short standby wake = changed %v powered %v ready %v", changed, powered, ready)
	}
}

func TestAmpSequenceEarlyWakeStillWarmsUp(t *testing.T) {
	t.Parallel()

	now := time.Unix(250, 0)
	amp := enabledAmpSequence()
	amp.step(true, now)

	if changed, powered, ready := amp.step(false, now.Add(time.Second)); changed || !powered || ready {
		t.Fatalf("early wake = changed %v powered %v ready %v", changed, powered, ready)
	}
}

func TestAmpSequenceWaitsAfterPowerWriteRecovers(t *testing.T) {
	t.Parallel()

	now := time.Unix(275, 0)
	amp := enabledAmpSequence()
	amp.step(false, now)
	amp.powerUnavailable(now.Add(ampPowerDelay))

	if _, _, ready := amp.step(false, now.Add(2*ampPowerDelay-time.Millisecond)); ready {
		t.Fatal("amp became ready before three seconds of successfully applied power")
	}

	if _, _, ready := amp.step(false, now.Add(2*ampPowerDelay)); !ready {
		t.Fatal("amp did not become ready after recovered power delay")
	}
}

func TestWaitForAudioReady(t *testing.T) {
	t.Parallel()

	var ready atomic.Bool

	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()

	go func() {
		time.Sleep(20 * time.Millisecond)
		ready.Store(true)
	}()

	if !waitForAudioReady(ctx, &ready) {
		t.Fatal("readiness wait did not observe ready state")
	}

	ready.Store(false)

	cancelled, stop := context.WithCancel(context.Background())
	stop()

	if waitForAudioReady(cancelled, &ready) {
		t.Fatal("readiness wait ignored cancellation")
	}
}

func TestAnnouncementReplacementCancelsPreviousLifetime(t *testing.T) {
	t.Parallel()

	ctx := t.Context()

	var lifetime announcementLifetime

	started := make(chan struct{})
	stopped := make(chan struct{})

	lifetime.Start(ctx, func(ctx context.Context) {
		close(started)
		<-ctx.Done()
		close(stopped)
	})
	<-started
	lifetime.Start(ctx, func(context.Context) {})

	select {
	case <-stopped:
	case <-time.After(time.Second):
		t.Fatal("replaced announcement lifetime leaked")
	}
}

func TestAnnouncementStopEndsThePlayingOne(t *testing.T) {
	t.Parallel()

	var lifetime announcementLifetime
	lifetime.Stop() // nothing playing yet: a no-op

	started, stopped := make(chan struct{}), make(chan struct{})

	lifetime.Start(context.Background(), func(ctx context.Context) {
		close(started)
		<-ctx.Done()
		close(stopped)
	})
	<-started
	lifetime.Stop()

	select {
	case <-stopped:
	case <-time.After(time.Second):
		t.Fatal("standby left the announcement playing")
	}
}

// The rate converter that feeds this writer emits 937 and 938 frame blocks in turn, so
// the delay queue is handed blocks of two sizes. It used to copy each new block into the
// slot the previous one left behind: a longer block lost its tail while Write still
// claimed the whole of it, and a shorter one left the previous block's tail in place. The
// delayed stream then carried audio that was never written, or was written twice.
func TestDelayWriterHandlesBlocksOfDifferentSizes(t *testing.T) {
	t.Parallel()

	var (
		dst    bytes.Buffer
		blocks atomic.Int64
	)
	blocks.Store(1)

	w := newDelayWriter(&dst, &blocks)

	long, short, again := []byte{1, 2, 3, 4}, []byte{5, 6}, []byte{7, 8, 9, 10}
	for _, block := range [][]byte{long, short, again} {
		written, err := w.Write(block)
		if err != nil {
			t.Fatal(err)
		}

		if written != len(block) {
			t.Fatalf("Write(%d bytes) = %d; a short count would be a silent drop", len(block), written)
		}
	}

	// One block of delay: silence, then each block in turn, whole and unmixed.
	want := []byte{0, 0, 0, 0, 1, 2, 3, 4, 5, 6}
	if got := dst.Bytes(); !bytes.Equal(got, want) {
		t.Fatalf("delayed stream = %v, want %v", got, want)
	}
}

func TestHoldForStartKeepsAPlayingAmpOpenAcrossASwitch(t *testing.T) {
	t.Parallel()

	for _, row := range []struct {
		idle, muted, held bool
		since             time.Duration
		want              bool
	}{
		{false, false, false, 2 * time.Second, true},  // TuneIn -> Spotify preset, still loading
		{false, false, false, sourceStartHold, false}, // a source that never starts may still mute
		{false, false, true, 10 * time.Second, true},  // a follower held until in sync
		{false, true, true, 0, false},                 // from standby: stays muted until sound
		{false, true, false, 0, false},
		{true, false, false, 0, false}, // going to standby mutes as before
	} {
		if got := holdForStart(row.idle, row.muted, row.held, row.since); got != row.want {
			t.Errorf("holdForStart(%v, %v, %v, %v) = %v, want %v",
				row.idle, row.muted, row.held, row.since, got, row.want)
		}
	}
}

// A follower stays silent until it is in sync, often longer than sourceStartHold. The amp
// that played the previous source must stay open through that, as it does for a local
// source that is still loading, rather than mute and unmute again at the fade-in.
func TestFollowerStartDoesNotToggleTheMute(t *testing.T) {
	t.Parallel()

	mutes := func(held bool) int {
		mute := muteDelay{muted: false, wantSince: time.Time{}} // unmuted: the previous source was playing
		start := time.Unix(0, 0)
		toggles := 0

		for since := time.Duration(0); since < 10*time.Second; since += 50 * time.Millisecond {
			flowing := since >= 8*time.Second // in sync and fading in after 8 s
			starting := holdForStart(false, mute.muted, held && !flowing, since)

			want := shouldMute(false, false, true, flowing || starting, true)
			if was := mute.muted; mute.step(want, false, start.Add(since)) != was {
				toggles++
			}
		}

		return toggles
	}
	if n := mutes(true); n != 0 {
		t.Errorf("held follower: mute changed %d times, want 0", n)
	}
	// The same silence from a source that is not held still mutes once sourceStartHold is
	// out, and unmutes when sound comes: what the follower did before.
	if n := mutes(false); n != 2 {
		t.Errorf("unheld start: mute changed %d times, want 2", n)
	}
}

// Past tapSilenceHold of digital silence (a leader in standby) the tap stays quiet, and the
// first block with sound goes out again at once.
func TestTapHoldsBackLongSilence(t *testing.T) {
	t.Parallel()

	reader, writer, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer reader.Close()
	defer writer.Close()

	rfd := int(reader.Fd()) // once: every Fd call puts the file back in blocking mode

	nonblockErr := syscall.SetNonblock(rfd, true)
	if nonblockErr != nil {
		t.Fatal(nonblockErr)
	}

	stalls, _ := testTapStalls(audio.BytesPerSecond, quietLog())
	tap := newTapWriter(io.Discard, int(writer.Fd()), new(atomic.Bool), stalls)
	tap.on.Store(true)

	block := make([]byte, 3840) // 20 ms
	drain := func() int {
		drained, buf := 0, make([]byte, 65536)
		for {
			k, err := syscall.Read(rfd, buf)
			if k <= 0 || err != nil {
				return drained
			}

			drained += k
		}
	}

	tap.Tap(block)

	if n := drain(); n != 0 {
		t.Fatalf("tap passed %d bytes of startup silence", n)
	}

	block[100] = 1
	tap.Tap(block)

	if n := drain(); n != len(block) {
		t.Fatalf("tap passed %d bytes at startup, want %d", n, len(block))
	}

	block[100] = 0
	sent := 0

	for range 2 * tapSilenceHold / len(block) {
		tap.Tap(block)

		sent += drain()
	}

	if sent > tapSilenceHold || sent < tapSilenceHold-len(block) {
		t.Fatalf("tap passed %d bytes of silence, want about %d", sent, tapSilenceHold)
	}

	tap.Tap(block)

	if n := drain(); n != 0 {
		t.Fatalf("tap passed %d bytes of silence after the hold", n)
	}

	block[100] = 1
	tap.Tap(block)

	if n := drain(); n != len(block) {
		t.Fatalf("tap passed %d bytes of the first block with sound, want %d", n, len(block))
	}
}

// The amp is powered and warm before the mute opens, and on standby the mute closes
// before the power goes: the order a pop is read from.
//
//nolint:paralleltest // sets the process-wide codecGainReady, which other tests read
func TestTrackOwnershipPowersBeforeUnmuteAndMutesBeforePowerOff(t *testing.T) {
	// A model with an amp-power line.
	amp, edges := recordAmpLines(newAmpControl(hw.NewAmp("", "", "test"), filepath.Join(t.TempDir(), "amp-parked")))

	codecGainReady.Store(true)
	t.Cleanup(func() { codecGainReady.Store(false) })

	speaker := speakerstate.New()

	err := speaker.Select(context.Background(), sourceUPnP, "", "http://192.168.1.10/a.flac", "track", "", "")
	if err != nil {
		t.Fatal(err)
	}

	var blocks atomic.Uint64

	health := func() audio.Health { // sound flows from the start
		n := blocks.Add(1)

		return blocksHealth(n, n)
	}
	arb := audio.NewArbiter(audio.NewMixer(io.Discard, false), nil)
	ctx, cancel := context.WithCancel(context.Background())

	done := make(chan struct{})
	go func() {
		defer close(done)

		var (
			shuttingDown, ready atomic.Bool
			auxOwns             atomic.Bool
			demand              atomic.Int32
		)

		quiet := slog.New(slog.DiscardHandler)
		flags := ownershipFlags{
			shuttingDown: &shuttingDown, ampDemand: &demand, notificationReady: &ready, auxOwnsSink: &auxOwns,
		}
		trackOwnership(ctx, speaker, arb, health, amp, flags, func() {}, quiet)
	}()

	waitEdges := func(want ...string) {
		t.Helper()

		deadline := time.Now().Add(ampPowerDelay + ampMuteDelay + 3*time.Second)
		for !slices.Equal(edges(), want) {
			if time.Now().After(deadline) {
				t.Fatalf("amp edges %v, want %v", edges(), want)
			}

			time.Sleep(20 * time.Millisecond)
		}
	}
	waitEdges("amp on", "muted", "unmuted")

	err = speaker.EnterStandby(context.Background())
	if err != nil {
		t.Fatal(err)
	}

	waitEdges("amp on", "muted", "unmuted", "muted", "amp off")
	cancel()
	<-done

	if got := edges(); len(got) != 5 {
		t.Fatalf("shutdown changed the lines again: %v", got)
	}
}

// A follower leaves its group when it picks a source of its own with a key or in the app:
// one that kept following in the group's standby and then played the radio rested its
// outputs, so a Cast device switched on beside it stayed silent (2026-12-26).
//
//nolint:paralleltest // switchSource clears the process-wide followYielded, which another test sets
func TestFollowerLeavesWhenItPicksItsOwnSource(t *testing.T) {
	cases := []struct {
		name  string
		steps []string
		want  int
	}{
		{"radio picked from the group's standby", []string{sourceStandby, sourceTuneIn}, 1},
		{"an input picked from the group's standby", []string{sourceStandby, sourceProduct}, 1},
		{"radio picked after a restart", []string{sourceTuneIn}, 1},
		{"radio while following", []string{sourceMultiroom, sourceTuneIn}, 1},
		{"the group's standby", []string{sourceMultiroom, sourceStandby}, 1},
		{"joins the playing leader", []string{sourceStandby, sourceMultiroom}, 0},
		{"standby after a restart", []string{sourceStandby}, 0},
	}

	for _, step := range cases {
		t.Run(step.name, func(t *testing.T) {
			amp := newAmpControl(hw.NewAmp("", "", "test"), filepath.Join(t.TempDir(), "amp-parked"))
			leaves := 0

			var auxOwns atomic.Bool

			tracker := ownershipTracker{ //nolint:exhaustruct // the rest starts at zero, as in trackOwnership
				arb:            audio.NewArbiter(audio.NewMixer(io.Discard, false), nil),
				lines:          amp,
				health:         func() audio.Health { return audio.Health{} },
				auxOwnsSink:    &auxOwns,
				leaveMultiroom: func() { leaves++ },
				log:            slog.New(slog.DiscardHandler),
			}

			for _, source := range step.steps {
				tracker.switchSource(source, "key")
			}

			if leaves != step.want {
				t.Errorf("%v: left the group %d times, want %d", step.steps, leaves, step.want)
			}
		})
	}
}

// A follower in its group's standby leaves the group only for a source somebody picked on
// it: a key, or the app. An alarm, a wake nobody asked for, the TV or the adapter's host
// woke it into its last source and ended a group the owner kept (2026-12-26). Half of a
// stereo pair never leaves this way.
//
//nolint:paralleltest // switchSource clears the process-wide followYielded, which another test sets
func TestFollowerKeepsItsGroupForWhatNobodyPicked(t *testing.T) {
	inApp := speakerstate.WithOrigin(context.Background(), "web", "192.0.2.7")
	alarm := speakerstate.WithOrigin(context.Background(), "alarm", "")
	host := speakerstate.WithOrigin(context.Background(), "host link", "")
	cases := []struct {
		name string
		act  func(spk *speakerstate.Speaker, tick func())
		want int
	}{
		{"an alarm", func(spk *speakerstate.Speaker, _ func()) { _ = spk.PlayPreset(alarm, 1) }, 0},
		{"a wake", func(spk *speakerstate.Speaker, _ func()) { spk.Wake(context.Background()) }, 0},
		{"the TV", func(spk *speakerstate.Speaker, _ func()) {
			tv := speakerstate.WithOrigin(context.Background(), "lpm", "")
			_ = spk.Select(tv, sourceProduct, "", "", "TV", "", "")
		}, 0},
		{"AirPlay from a phone", func(spk *speakerstate.Speaker, _ func()) {
			_ = spk.SetSource(speakerstate.WithOrigin(context.Background(), "airplay", ""), sourceAirPlay)
		}, 0},
		{"the adapter host's preset key", func(spk *speakerstate.Speaker, _ func()) { _ = spk.PlayPreset(host, 1) }, 0},
		{"the adapter host's power key", func(spk *speakerstate.Speaker, _ func()) {
			spk.ApplyKeyFrom("host link", "POWER")
		}, 0},
		{"the power key", func(spk *speakerstate.Speaker, _ func()) { spk.ApplyKey("POWER") }, 1},
		{"a preset key after an alarm", func(spk *speakerstate.Speaker, tick func()) {
			spk.Wake(alarm)
			tick()
			spk.ApplyKey("PRESET_1")
		}, 1},
		{"a preset in the app", func(spk *speakerstate.Speaker, _ func()) { _ = spk.PlayPreset(inApp, 1) }, 1},
		{"AUX in the app", func(spk *speakerstate.Speaker, _ func()) { _ = spk.Key(inApp, "AUX_INPUT") }, 1},
		{"a pair's power key", func(spk *speakerstate.Speaker, _ func()) { spk.ApplyKey("POWER") }, 0},
		{"a preset in the app for a pair", func(spk *speakerstate.Speaker, _ func()) {
			_ = spk.PlayPreset(inApp, 1)
		}, 0},
	}

	for _, step := range cases {
		t.Run(step.name, func(t *testing.T) {
			leaves := 0
			spk := speakerstate.New()
			tracker := followerTracker(t, func() { leaves++ })
			tracker.paired = func() bool { return strings.Contains(step.name, "pair") }
			tick := func() {
				snap := spk.StatusSnapshot()
				tracker.tick(&snap)
			}

			err := spk.StorePreset(context.Background(), 1, sourceTuneIn, "stationurl",
				"http://192.0.2.9/jazz", "Jazz", "")
			if err != nil {
				t.Fatal(err)
			}

			err = spk.EnterStandby(context.Background())
			if err != nil {
				t.Fatal(err)
			}

			tick()
			step.act(spk, tick)
			tick()

			if snap := spk.StatusSnapshot(); snap.Standby || leaves != step.want {
				t.Errorf("%s: on %s the follower left its group %d times, want %d",
					step.name, snap.Source, leaves, step.want)
			}
		})
	}
}

// followerTracker is a source tracker as trackOwnership starts one, which calls leave for
// each leave of the group.
func followerTracker(t *testing.T, leave func()) *ownershipTracker {
	t.Helper()

	dir := t.TempDir()
	power := hw.NewAmp("", "", filepath.Join(dir, "amp-power"))

	var (
		demand         atomic.Int32
		ready, auxOwns atomic.Bool
	)

	return &ownershipTracker{ //nolint:exhaustruct // the rest starts at zero, as in trackOwnership
		arb:               audio.NewArbiter(audio.NewMixer(io.Discard, false), nil),
		lines:             newAmpControl(power, filepath.Join(dir, "amp-parked")),
		health:            func() audio.Health { return audio.Health{} },
		ampDemand:         &demand,
		notificationReady: &ready,
		auxOwnsSink:       &auxOwns,
		leaveMultiroom:    leave,
		log:               slog.New(slog.DiscardHandler),
	}
}

// Fd() silently turns an os.File pipe into a blocking fd. The source-bus flush
// relies on deadlines, so sizing the pipe must leave runtime polling intact.
func TestPipeSizingPreservesFlushDeadline(t *testing.T) {
	t.Parallel()

	reader, writer, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer reader.Close()
	defer writer.Close()

	setPipeSize(reader, audio.BusPipeBytes, "test bus", quietLog())

	deadlineErr := reader.SetReadDeadline(time.Now())
	if deadlineErr != nil {
		t.Fatal(deadlineErr)
	}

	done := make(chan error, 1)

	go func() { var b [1]byte; _, err := reader.Read(b[:]); done <- err }()

	select {
	case err := <-done:
		if !os.IsTimeout(err) {
			t.Fatalf("reader did not observe deadline: %v", err)
		}
	case <-time.After(time.Second):
		// Supply a byte as well as closing: a read made blocking through Fd cannot
		// always be interrupted by Close on every Go/runtime combination.
		_, _ = writer.Write([]byte{0})

		t.Fatal("pipe sizing made the reader uninterruptible")
	}
}

func TestLogHealthWindowThinsCleanPlayback(t *testing.T) {
	t.Parallel()

	for _, row := range []struct {
		name               string
		owner, loggedOwner string
		silence            int64
		underruns          uint64
		since              time.Duration
		want               bool
	}{
		{"clean, logged 10 s ago", "TUNEIN", "TUNEIN", 0, 0, 10 * time.Second, false},
		{"clean, a minute on", "TUNEIN", "TUNEIN", 0, 0, time.Minute, true},
		{"silence", "TUNEIN", "TUNEIN", 3, 0, 10 * time.Second, true},
		{"underrun", "TUNEIN", "TUNEIN", 0, 1, 10 * time.Second, true},
		{"new owner", "AIRPLAY", "TUNEIN", 0, 0, 10 * time.Second, true},
	} {
		if got := logHealthWindow(row.owner, row.loggedOwner, row.silence, row.underruns, row.since); got != row.want {
			t.Errorf("%s: got %v, want %v", row.name, got, row.want)
		}
	}
}

// A follower counts the blocks of a window it played without sound while its leader plays,
// from the source: a muted follower mixes zeros all along and counts nothing. A window
// silent all through counts in full, a paused leader's counts nothing, and another
// source's silence is not a follower's.
func TestFollowerSilenceCountsTheHoles(t *testing.T) {
	t.Parallel()

	for _, row := range []struct {
		name          string
		owner         string
		plays         bool
		mixed, source uint64
		want          uint64
	}{
		{"clean, muted or not", sourceMultiroom, true, 500, 500, 0},
		{"holes of 2.4 s", sourceMultiroom, true, 500, 380, 120},
		{"silent all through", sourceMultiroom, true, 500, 0, 500},
		{"a source block ahead", sourceMultiroom, true, 500, 501, 0},
		{"the leader pauses", sourceMultiroom, false, 500, 0, 0},
		{"another source", "TUNEIN", true, 500, 380, 0},
		{"nothing owns", "", true, 500, 380, 0},
	} {
		if got := followerSilence(row.owner, row.plays, row.mixed, row.source); got != row.want {
			t.Errorf("%s: got %d, want %d", row.name, got, row.want)
		}
	}
}

// ampRecorder is amp with its mute and amp-power lines replaced by a recorder of their
// edges; like the real lines' caches, a repeated value is not an edge.
type ampRecorder struct {
	*ampControl

	mu    sync.Mutex
	last  map[string]string
	edges []string
}

func (r *ampRecorder) add(line, value string) {
	r.mu.Lock()
	defer r.mu.Unlock()

	if r.last[line] != value {
		r.last[line] = value
		r.edges = append(r.edges, value)
	}
}

func (r *ampRecorder) setMute(m bool, _ *slog.Logger) {
	r.add("mute", map[bool]string{true: "muted", false: "unmuted"}[m])
}

func (r *ampRecorder) setPowered(p bool, _ *slog.Logger) bool {
	r.add("power", map[bool]string{true: "amp on", false: "amp off"}[p])

	return true
}

// recordAmpLines is amp with its lines recorded, and the edges so far.
func recordAmpLines(amp *ampControl) (*ampRecorder, func() []string) {
	rec := &ampRecorder{ampControl: amp, mu: sync.Mutex{}, last: map[string]string{}, edges: nil}

	return rec, func() []string {
		rec.mu.Lock()
		defer rec.mu.Unlock()

		return slices.Clone(rec.edges)
	}
}

// A change of the leader's delay while music plays is a jump in the stream, and a jump
// cut off mid-waveform clicks (the pop at the start of multiroom on the ST20, 2026-11-22).
// The block cut off fades to zero and the first one after the jump rises from zero, both
// when the delay grows and when it shrinks.
func TestDelayWriterFadesEveryJump(t *testing.T) {
	t.Parallel()

	const frames = 8

	block := func(value int16) []byte {
		pcm := make([]byte, frames*4)
		for i := 0; i < len(pcm); i += 2 {
			binary.LittleEndian.PutUint16(pcm[i:], uint16(value))
		}

		return pcm
	}
	sample := func(p []byte, frame int) int16 { return int16(binary.LittleEndian.Uint16(p[frame*4:])) }

	var (
		dst    bytes.Buffer
		blocks atomic.Int64
	)

	w := newDelayWriter(&dst, &blocks)
	write := func(value int16) []byte {
		dst.Reset()

		n, err := w.Write(block(value))
		if err != nil || n != frames*4 {
			t.Fatalf("Write = %d, %v", n, err)
		}

		return slices.Clone(dst.Bytes())
	}

	if got := write(1000); !bytes.Equal(got, block(1000)) {
		t.Fatalf("no delay: %v", got)
	}

	blocks.Store(2) // multiroom on: the delay grows while playing

	out := write(2000)
	if sample(out, 0) != 2000 || sample(out, frames-1) != 0 {
		t.Fatalf("the block cut off is not faded out: %v", out)
	}

	if got := write(3000); !bytes.Equal(got, make([]byte, frames*4)) {
		t.Fatalf("while the delay fills: %v", got)
	}

	risen := write(4000)
	if sample(risen, 0) != 0 || sample(risen, frames-1) != 2000 {
		t.Fatalf("the first block after the jump does not rise from zero: %v", risen)
	}

	if got := write(5000); !bytes.Equal(got, block(3000)) {
		t.Fatalf("delayed by two blocks: %v", got)
	}

	blocks.Store(0) // multiroom off: the delay shrinks, the waiting blocks are skipped

	out = write(6000)
	if sample(out, 0) != 4000 || sample(out, frames-1) != 0 {
		t.Fatalf("the block cut off on shrinking is not faded out: %v", out)
	}

	risen = write(7000)
	if sample(risen, 0) != 0 || sample(risen, frames-1) != 7000 {
		t.Fatalf("the first block after shrinking does not rise from zero: %v", risen)
	}

	if got := write(8000); !bytes.Equal(got, block(8000)) {
		t.Fatalf("no delay again: %v", got)
	}
}

// A radio station with a small connect burst sits in BUFFERING_STATE for up to 8 s while
// its read-ahead fills, longer than sourceStartHold. Switching to it from a playing source
// must not mute the amp and unmute it when the station plays.
func TestRadioStartDoesNotToggleTheMute(t *testing.T) {
	t.Parallel()

	mute := muteDelay{muted: false, wantSince: time.Time{}} // the previous source was playing
	start := time.Unix(0, 0)
	toggles := 0

	for since := time.Duration(0); since < 12*time.Second; since += 50 * time.Millisecond {
		flowing := since >= 10*time.Second // the read-ahead let go after 8 s, sound 2 s later
		status := playBuffering

		if flowing {
			status = playPlaying
		}

		starting := holdForStart(false, mute.muted, stillStarting(false, status), since)

		want := shouldMute(false, false, true, flowing || starting, true)
		if was := mute.muted; mute.step(want, false, start.Add(since)) != was {
			toggles++
		}
	}

	if toggles != 0 {
		t.Errorf("mute changed %d times while the station buffered, want 0", toggles)
	}
}
