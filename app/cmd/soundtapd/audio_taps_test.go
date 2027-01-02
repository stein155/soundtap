// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package main

import (
	"bytes"
	"encoding/binary"
	"io"
	"log/slog"
	"math"
	"os"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/stein155/soundtap/app/internal/audio"
)

// fullScale is n stereo frames at the edges of S16: left at +32767, right at -32768, then
// tail: bytes after the last whole frame.
func fullScale(n int, tail ...byte) []byte {
	pcm := make([]byte, 0, n*4+len(tail))
	for range n {
		pcm = binary.LittleEndian.AppendUint16(pcm, 0x7fff)
		pcm = binary.LittleEndian.AppendUint16(pcm, 0x8000)
	}

	return append(pcm, tail...)
}

func sample(pcm []byte, frame, channel int) int16 {
	var value int16

	_, err := binary.Decode(pcm[frame*4+channel*2:], binary.LittleEndian, &value)
	if err != nil {
		panic(err)
	}

	return value
}

func TestFadeRampsEachChannelFromOrToSilence(t *testing.T) {
	t.Parallel()

	const frames = 5
	for _, direction := range []fadeDirection{fadeFromSilence, fadeToSilence} {
		pcm := fullScale(frames, 0xab, 0xcd)
		fade(pcm, direction, nil)

		for frame := range frames {
			gain := float64(frame) / (frames - 1)
			if direction == fadeToSilence {
				gain = 1 - gain
			}

			want := [2]int16{int16(math.Round(32767 * gain)), int16(math.Round(-32768 * gain))}
			if got := [2]int16{sample(pcm, frame, 0), sample(pcm, frame, 1)}; got != want {
				t.Errorf("direction %v frame %d: got %v, want %v", direction, frame, got, want)
			}
		}

		if pcm[len(pcm)-2] != 0xab || pcm[len(pcm)-1] != 0xcd {
			t.Errorf("direction %v: the half frame at the end changed: % x", direction, pcm[len(pcm)-2:])
		}
	}
	// The ends: fade in starts at zero and ends untouched, fade out the other way round.
	fadedIn, fadedOut := fullScale(frames), fullScale(frames)
	fade(fadedIn, fadeFromSilence, nil)
	fade(fadedOut, fadeToSilence, nil)

	if sample(fadedIn, 0, 1) != 0 || sample(fadedIn, frames-1, 1) != -32768 ||
		sample(fadedOut, 0, 0) != 32767 || sample(fadedOut, frames-1, 0) != 0 {
		t.Errorf("ends: in % x, out % x", fadedIn, fadedOut)
	}
}

func TestFadeOfOneFrameAndOfNothing(t *testing.T) {
	t.Parallel()

	one := fullScale(1)
	fade(one, fadeFromSilence, nil)

	if sample(one, 0, 0) != 0 || sample(one, 0, 1) != 0 {
		t.Errorf("one frame faded in: % x, want silence", one)
	}

	if got := fade([]byte{1, 2, 3}, fadeFromSilence, nil); len(got) != 0 {
		t.Errorf("no whole frame: %d samples", len(got))
	}
}

//nolint:paralleltest // testing.AllocsPerRun panics in a parallel test
func TestFadeReusesItsScratchSpace(t *testing.T) {
	pcm := fullScale(938)
	samples := fade(pcm, fadeToSilence, nil)

	if allocs := testing.AllocsPerRun(10, func() { samples = fade(pcm, fadeToSilence, samples) }); allocs != 0 {
		t.Errorf("fade allocated %v times with scratch space given", allocs)
	}
}

// testTapStalls is a tapStalls that counts into counters of its own, and what they read:
// stalls, dropped frames, late frames.
func testTapStalls(bytesPerSecond int, log *slog.Logger) (*tapStalls, func() [3]uint64) {
	var own [3]atomic.Uint64

	stalls := newTapStalls(bytesPerSecond, log)
	stalls.count = tapCounters{stalls: &own[0], dropped: &own[1], late: &own[2]}

	return stalls, func() [3]uint64 { return [3]uint64{own[0].Load(), own[1].Load(), own[2].Load()} }
}

// A stall counts once, at its start, adds what the full pipe dropped and what went in behind
// more than tapLateAfter as it goes, and logs one line with its length a second after the
// reader has caught up: from when the pipe began to rise above where it stood to when it was
// last that high. At 4000 B/s a byte is a quarter of a millisecond, a frame one millisecond:
// each write is a 20 ms block.
func TestTapStallCountsAndLogsOneLine(t *testing.T) {
	t.Parallel()

	var logged bytes.Buffer

	stalls, tapCounts := testTapStalls(4000, slog.New(slog.NewTextHandler(&logged, nil)))
	before := tapCounts()
	t0 := time.Unix(1000, 0)
	after := func(ms int) time.Time { return t0.Add(time.Duration(ms) * time.Millisecond) }

	stalls.observe(after(0), 80, 0, 400) // 100 ms waiting: a reader that keeps up

	if got := tapCounts(); got != before || logged.Len() != 0 {
		t.Fatalf("100 ms backlog: counts %v -> %v, log %q", before, got, logged.String())
	}

	stalls.observe(after(100), 80, 0, 2000)   // 500 ms waiting: 400 ms more than where the pipe stood
	stalls.observe(after(500), 80, 0, 3000)   // still filling
	stalls.observe(after(1000), 0, 800, 4000) // full: 200 ms dropped
	stalls.observe(after(1100), 80, 0, 4000)

	// Three blocks went in late, 20 ms each; the dropped one is not late but lost.
	if got := tapCounts(); got != [3]uint64{before[0] + 1, before[1] + 200, before[2] + 60} {
		t.Fatalf("during the stall: counts %v -> %v", before, got)
	}

	if logged.Len() != 0 {
		t.Fatalf("logged before the stall ended: %q", logged.String())
	}

	stalls.observe(after(1200), 80, 0, 80) // caught up: 20 ms waiting
	stalls.observe(after(1220), 80, 0, 80)

	if logged.Len() != 0 {
		t.Fatalf("logged before the reader kept up for a second: %q", logged.String())
	}

	stalls.observe(after(2200), 80, 0, 80)

	if got := tapCounts(); got != [3]uint64{before[0] + 1, before[1] + 200, before[2] + 60} {
		t.Fatalf("after the stall: counts %v -> %v", before, got)
	}

	line := logged.String()
	if strings.Count(line, "\n") != 1 ||
		!strings.Contains(line, `msg="multiroom tap stall" lasted=1.4s late=1s dropped=200ms`) {
		t.Fatalf("log %q, want one stall line of 1.4 s, 1 s late, 200 ms dropped", line)
	}
}

// A reader that keeps up, but with a backlog standing in the pipe, crosses tapLateAfter with
// every burst of the DAC: each of those is not a stall of its own. The stall that left the
// backlog standing ends with it, and the backlog counts with that stall and logs a line when
// it begins. A stall on top of it still shows at once, and the backlog's own stall line comes
// a minute after it last crossed. Every block that goes in behind more than tapLateAfter counts
// as late, however long the backlog stands. At 4000 B/s a byte is a quarter of a millisecond,
// a frame one millisecond.
func TestTapStandingBacklogIsOneStall(t *testing.T) {
	t.Parallel()

	var logged bytes.Buffer

	stalls, tapCounts := testTapStalls(4000, slog.New(slog.NewTextHandler(&logged, nil)))
	now := time.Unix(1000, 0)
	bytesOf := func(ms int) int { return 4 * ms }
	// periods is n DAC periods of 80 ms: the reader leaves base ms in the pipe, and the Mixer
	// hands over four 20 ms blocks at once.
	periods := func(base, n int) {
		for range n {
			for i := 1; i <= 4; i++ {
				stalls.observe(now.Add(time.Duration(i)*time.Millisecond), bytesOf(20), 0, bytesOf(base+20*i))
			}

			now = now.Add(80 * time.Millisecond)
		}
	}

	periods(40, 125) // 10 s with the pipe near empty

	if got := tapCounts(); got != [3]uint64{} || logged.Len() != 0 {
		t.Fatalf("a reader that keeps up: counts %v, log %q", got, logged.String())
	}

	periods(180, 2625) // 3.5 minutes with 180 ms standing: each burst's last block goes in at 260 ms

	// Each burst's last block, 20 ms, went in late.
	standingLate := uint64(2625 * 20)
	if got, lines := tapCounts(), strings.Count(logged.String(), "\n"); got != [3]uint64{1, 0, standingLate} ||
		lines != 2 ||
		!strings.Contains(logged.String(), `msg="multiroom tap stall" lasted=`) ||
		!strings.Contains(logged.String(), `msg="multiroom tap backlog" standing=200ms late=260ms`) {
		t.Fatalf("a standing backlog: counts %v, %d lines: %q", got, lines, logged.String())
	}

	logged.Reset()

	for i := range 25 { // the reader stops for 500 ms: the pipe fills on top of the backlog
		now = now.Add(20 * time.Millisecond)
		stalls.observe(now, bytesOf(20), 0, bytesOf(280+20*i))
	}

	periods(180, 1) // and catches up

	if logged.Len() != 0 {
		t.Fatalf("a stall ended before the reader kept up for a second: %q", logged.String())
	}

	periods(180, 13)

	// The stall's 25 blocks and the 14 bursts since went in late too.
	if got := tapCounts(); got[0] != 2 || got[2] != standingLate+(25+14)*20 ||
		strings.Count(logged.String(), "\n") != 1 ||
		!strings.Contains(logged.String(), `msg="multiroom tap stall" lasted=`) ||
		!strings.Contains(logged.String(), `late=760ms dropped=0s`) {
		t.Fatalf("a stall on top of the backlog: counts %v, log %q", got, logged.String())
	}

	periods(180, 100)

	logged.Reset()

	late := tapCounts()[2]

	periods(40, 740) // under a minute since the last crossing: the backlog still stands

	if logged.Len() != 0 {
		t.Fatalf("the backlog ended within a minute of its last crossing: %q", logged.String())
	}

	periods(40, 20)

	// Its peak: the pipe rose to 300 ms, a burst above where it stood, before the stall. Nothing
	// went in late since the pipe stood at 40 ms.
	if got := tapCounts(); got[0] != 2 || got[2] != late || strings.Count(logged.String(), "\n") != 1 ||
		!strings.Contains(logged.String(), `msg="multiroom tap stall" lasted=`) ||
		!strings.Contains(logged.String(), `late=300ms dropped=0s standing=200ms`) {
		t.Fatalf("the backlog's end: counts %v (late %d before), log %q", got, late, logged.String())
	}
}

// Through a real pipe nobody reads, writeTap drops what does not fit and counts it; once
// the pipe has been read empty for a second, the next write ends the stall.
func TestWriteTapCountsWhatAFullPipeDrops(t *testing.T) {
	t.Parallel()

	reader, writer, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer reader.Close()
	defer writer.Close()

	wfd, rfd := int(writer.Fd()), int(reader.Fd()) // once: every Fd call puts the file back in blocking mode

	for _, fd := range []int{wfd, rfd} {
		nonblockErr := syscall.SetNonblock(fd, true)
		if nonblockErr != nil {
			t.Fatal(nonblockErr)
		}
	}

	var logged bytes.Buffer

	stalls, tapCounts := testTapStalls(audio.BytesPerSecond, slog.New(slog.NewTextHandler(&logged, nil)))
	before := tapCounts()
	block := make([]byte, 3840) // 20 ms

	for range 100 { // 2 s, more than a default 64 KiB pipe holds
		writeTap(wfd, block, stalls)
	}

	got := tapCounts()
	if got[0] != before[0]+1 || got[1] == before[1] {
		t.Fatalf("full pipe: counts %v -> %v, want one stall and dropped frames", before, got)
	}

	for buf := make([]byte, 65536); ; {
		n, _ := syscall.Read(rfd, buf)
		if n <= 0 {
			break
		}
	}

	writeTap(wfd, block, stalls)
	stalls.observe(time.Now().Add(time.Second), len(block), 0, len(block))

	if !strings.Contains(logged.String(), `msg="multiroom tap stall"`) {
		t.Fatalf("no stall line once the pipe was read: %q", logged.String())
	}
}

// A tap that stops writing, as when the last follower leaves, ends the stall it was in: left
// open, it would end at the next group's first block, hours long.
func TestTapOffEndsItsStall(t *testing.T) {
	t.Parallel()

	var logged bytes.Buffer

	stalls, _ := testTapStalls(audio.BytesPerSecond, slog.New(slog.NewTextHandler(&logged, nil)))
	tap := newTapWriter(io.Discard, -1, new(atomic.Bool), stalls)

	stalls.observe(time.Now(), 0, 3840, 65536)
	tap.Tap(make([]byte, 3840)) // off: not written

	if !stalls.since.IsZero() || !strings.Contains(logged.String(), `msg="multiroom tap stall"`) {
		t.Fatalf("stall still on after the tap went off; log %q", logged.String())
	}
}

func TestTapCountsDropsFromFirstSound(t *testing.T) {
	t.Parallel()

	stalls, tapCounts := testTapStalls(audio.BytesPerSecond, quietLog())
	tap := newTapWriter(io.Discard, -1, new(atomic.Bool), stalls)
	tap.on.Store(true)

	before := tapCounts()
	block := make([]byte, 3840)
	tap.Tap(block)

	if got := tapCounts(); got != before {
		t.Fatalf("startup silence changed counts from %v to %v", before, got)
	}

	block[100] = 1
	tap.Tap(block)

	want := before
	want[0]++
	want[1] += uint64(len(block) / tapFrameBytes)

	if got := tapCounts(); got != want {
		t.Fatalf("first sound with failed write: counts %v, want %v", got, want)
	}
}

// A muted leader feeds its tap only while a Snapcast listener takes it, or an output of another
// kind: the hub's own answer, also for an output that is being called again, is the hub test's.
func TestTapWantedFollowsTheListener(t *testing.T) {
	t.Parallel()

	if mixOutputs.Load() != nil {
		t.Skip("a hub runs in this process")
	}

	var snapcast atomic.Bool

	wanted := tapWanted(&snapcast)
	if wanted() {
		t.Fatal("tap wanted with nothing playing along")
	}

	snapcast.Store(true)

	if !wanted() {
		t.Fatal("tap not wanted with a Snapcast listener")
	}
}
