// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package main

import (
	"io"
	"log/slog"
	"os"
	"slices"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/stein155/soundtap/app/internal/audio"
)

// An output of another kind plays a block when the leader sounds it: the blocks the leader
// holds and its measured sink after the Mixer wrote it. Before the chain is measured that
// is what the first guess aims at, and a closed tap forgets the last group's.
func TestSoundDelayIsTheLeadersBlocksAndSink(t *testing.T) {
	t.Parallel()

	milli := time.Millisecond

	var (
		state  chainState
		report chainReport
		tapOn  atomic.Bool
		blocks atomic.Int64
	)

	delay := newLeaderDelay(&tapOn, &blocks)
	out := chainOut{unhold: func() {}, delay: delay, downstream: &report, log: slog.New(slog.DiscardHandler)}

	if got := report.SoundDelay(); got != snapcastBuffer {
		t.Fatalf("unmeasured: %v, want %v", got, snapcastBuffer)
	}

	delay.on()

	_, gen := delay.state()
	state.observe(chainSignals{held: false, tap: true, tapGen: gen, session: 0})
	state.publish(chainSample{sink: 585 * milli, upstream: 0, backlog: 0}, out)

	// 1000 ms less the 585 ms sink is 415 ms: 21 blocks, and 420 ms + 585 ms.
	if got := report.SoundDelay(); blocks.Load() != 21 || got != 1005*milli {
		t.Fatalf("measured: %v at %d blocks, want 1.005s at 21", got, blocks.Load())
	}

	delay.off()

	_, gen = delay.state()
	state.observe(chainSignals{held: false, tap: false, tapGen: gen, session: 0})
	state.publish(chainSample{sink: 585 * milli, upstream: 0, backlog: 0}, out)

	if got := report.SoundDelay(); got != snapcastBuffer {
		t.Fatalf("after the tap closed: %v, want %v", got, snapcastBuffer)
	}
}

// A listener joining or leaving while an output keeps the speaker leading, between a window's
// last look and its publish, has the window not move the delay. The outputs still sound with
// the delay that holds: not the 1 s of an unmeasured chain, which would move their hold.
func TestFeedEdgeKeepsTheSoundDelay(t *testing.T) {
	t.Parallel()

	var (
		state           chainState
		report          chainReport
		leads, snapcast atomic.Bool
		blocks          atomic.Int64
	)

	delay := newLeaderDelay(&leads, &blocks)
	out := chainOut{unhold: func() {}, delay: delay, downstream: &report, log: slog.New(slog.DiscardHandler)}
	window := chainSample{sink: 585 * time.Millisecond, upstream: 0, backlog: 0}

	delay.on()

	_, gen := delay.state()
	state.observe(chainSignals{held: false, tap: true, tapGen: gen, session: 0})
	state.publish(window, out)

	measured := report.SoundDelay()

	_, gen = delay.state()
	state.observe(chainSignals{held: false, tap: true, tapGen: gen, session: 0})
	delay.feed(&snapcast, true)
	state.publish(window, out)

	if got := report.SoundDelay(); got != measured {
		t.Fatalf("after a feed edge: %v, want %v", got, measured)
	}

	_, gen = delay.state()
	state.observe(chainSignals{held: false, tap: true, tapGen: gen, session: 0})
	delay.off()
	delay.on()
	state.publish(window, out)

	if got := report.SoundDelay(); got != snapcastBuffer {
		t.Fatalf("after the tap closed and opened again: %v, want %v", got, snapcastBuffer)
	}
}

// The speaker's own sound is delayed while either kind of device plays along, a Snapcast
// listener or an output, and snapserver is fed only while a listener does.
func TestPlaysAlongWithEitherKind(t *testing.T) {
	t.Parallel()

	var (
		output atomic.Bool
		set    [][2]bool
	)

	along := &playsAlong{outputs: output.Load, set: func(lead, listeners bool) {
		set = append(set, [2]bool{lead, listeners})
	}}

	along.listener(false)
	output.Store(true)
	along.apply()
	along.listener(true)
	output.Store(false)
	along.apply()
	along.listener(false)

	want := [][2]bool{{false, false}, {true, false}, {true, true}, {true, true}, {false, false}}
	if !slices.Equal(set, want) {
		t.Fatalf("switched %v, want %v", set, want)
	}
}

// A follower that reconnects stays a listener: the tap and the leader's delay stay on for
// listenerHold after it was last seen, and go off at the first look after that.
func TestListenerHeldThroughAReconnect(t *testing.T) {
	t.Parallel()

	var set [][2]bool

	heard := time.Unix(1000, 0)
	clock := heard
	along := &playsAlong{
		outputs: func() bool { return false }, hold: listenerHold, now: func() time.Time { return clock },
		set: func(lead, listeners bool) { set = append(set, [2]bool{lead, listeners}) },
	}

	along.listener(false) // nobody was ever heard: off at once
	along.listener(true)

	for _, after := range []time.Duration{3 * time.Second, listenerHold - time.Millisecond, listenerHold} {
		clock = heard.Add(after)

		along.listener(false) // the follower reconnects, and at the end is gone for good
	}

	// A follower that leaves the group, or is taken out of it, is not held.
	along.listener(true)
	along.left()

	clock = clock.Add(3 * time.Second)

	along.listener(false)

	want := [][2]bool{
		{false, false}, {true, true}, {true, true}, {true, true}, {false, false}, {true, true}, {false, false},
	}
	if !slices.Equal(set, want) {
		t.Fatalf("switched %v, want %v", set, want)
	}
}

// With only an output playing along, the mix still reaches the output (audio.MixTapper) and
// the speaker's own sound is delayed for it, but snapserver gets nothing to read and encode
// for nobody. A Snapcast listener that joins is fed from its next block.
func TestOutputsAloneLeaveSnapserverQuiet(t *testing.T) {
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

	var (
		leads, snapcast, output atomic.Bool
		blocks                  atomic.Int64
	)

	delay := newLeaderDelay(&leads, &blocks)
	along := &playsAlong{outputs: output.Load, set: switchMultiroom(delay, &snapcast)}
	stalls, _ := testTapStalls(audio.BytesPerSecond, quietLog())
	tap := newTapWriter(io.Discard, wfd, &snapcast, stalls)

	sound := make([]byte, audio.BlockBytes)
	sound[100] = 1
	tapped := func() int {
		tap.Tap(sound)

		n, _ := syscall.Read(rfd, make([]byte, 4*audio.BlockBytes))

		return max(n, 0)
	}

	output.Store(true)
	along.apply()

	if on, _ := delay.state(); !on || blocks.Load() == 0 {
		t.Fatalf("output alone: delay on %v at %d blocks, want on", on, blocks.Load())
	}

	if n := tapped(); n != 0 {
		t.Fatalf("output alone: snapserver got %d bytes, want none", n)
	}

	// The backlog the chain meter reads comes and goes with the feed: each edge is another
	// tap to it, while the delay itself stays where it was.
	held := blocks.Load()
	_, gen := delay.state()

	along.listener(true)

	if n := tapped(); n != audio.BlockBytes {
		t.Fatalf("with a listener: snapserver got %d bytes, want %d", n, audio.BlockBytes)
	}

	if _, now := delay.state(); now == gen || blocks.Load() != held {
		t.Fatalf("listener joined: gen %d -> %d, blocks %d -> %d; want a new gen, same blocks",
			gen, now, held, blocks.Load())
	}

	_, gen = delay.state()

	along.listener(false)

	if n := tapped(); n != 0 {
		t.Fatalf("listener gone, output on: snapserver got %d bytes, want none", n)
	}

	if _, now := delay.state(); now == gen || blocks.Load() != held {
		t.Fatalf("listener left: gen %d -> %d, blocks %d -> %d; want a new gen, same blocks",
			gen, now, held, blocks.Load())
	}

	output.Store(false)
	along.apply()

	if on, _ := delay.state(); on || blocks.Load() != 0 {
		t.Fatalf("nobody plays along: delay on %v at %d blocks, want off", on, blocks.Load())
	}
}
