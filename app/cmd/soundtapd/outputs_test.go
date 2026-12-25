// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package main

import (
	"log/slog"
	"slices"
	"sync/atomic"
	"testing"
	"time"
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

// The mix is tapped and the speaker's own sound delayed while either kind of device plays
// along: a Snapcast listener or an output.
func TestPlaysAlongWithEitherKind(t *testing.T) {
	t.Parallel()

	var (
		output atomic.Bool
		set    []bool
	)

	along := &playsAlong{outputs: output.Load, set: func(on bool) { set = append(set, on) }}

	along.listener(false)
	output.Store(true)
	along.apply()
	along.listener(true)
	output.Store(false)
	along.apply()
	along.listener(false)

	if want := []bool{false, true, true, true, false}; !slices.Equal(set, want) {
		t.Fatalf("switched %v, want %v", set, want)
	}
}
