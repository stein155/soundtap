// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package audio

import (
	"context"
	"io"
	"testing"
	"time"
)

// startsAfter fills the queue a block at a time after a flush and reports how many blocks
// were queued when the Mixer let the stream play. A late source's blocks came in over
// ten seconds; the others at once.
func startsAfter(m *Mixer, state *mixRun, late bool) int {
	m.noteFlush(state)
	state.forceGap = false

	for queued := 1; queued <= cap(state.ch); queued++ {
		state.ch <- pcmBlock{pcm: pcm(blockFrames, 1000), gen: m.flushGen.Load(), end: nil}

		m.checkFill(state)

		if late && queued == 1 && state.newSource {
			state.firstQueued = state.firstQueued.Add(-10 * time.Second)
		}

		if !state.filling {
			return queued
		}
	}

	return -1
}

// A Spotify preset pressed while radio played, or after a power-off, started behind the
// half second a track change gets. librespot's first play after a cold start came in
// slower than real time, so it stuttered for its first seconds (ST20 2026-12-12). A new
// source that comes in late now waits for the model's full prebuffer; one that keeps up
// still starts after half a second, as a track change does.
func TestNewSourceWaitsForThePrebufferOnlyWhenLate(t *testing.T) {
	t.Parallel()

	const st20 = 6 * time.Second

	prebuffer := int(st20 / blockDuration)

	for _, tc := range []struct {
		name  string
		flush func(m *Mixer)
		late  bool
		want  int
	}{
		{"track change", (*Mixer).Flush, false, trackRestartBlocks},
		{"late track change", (*Mixer).Flush, true, trackRestartBlocks},
		{"source switch", (*Mixer).NewSource, false, trackRestartBlocks},
		{"late source switch", (*Mixer).NewSource, true, prebuffer},
		// The switch's later plain flush (the claim's, or a track flush before the new
		// source played) must not make it a track change.
		{"late source switch, then a flush", func(m *Mixer) { m.NewSource(); m.Flush() }, true, prebuffer},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			m := NewMixer(io.Discard, true)
			m.SetPrebuffer(st20)

			var state mixRun

			state.ch, state.seenFlush, state.fillGrew = make(chan pcmBlock, prebuffer+sourceBufferBlocks), 0, time.Now()

			tc.flush(m)

			if got := startsAfter(m, &state, tc.late); got != tc.want {
				t.Fatalf("played after %d blocks queued, want %d", got, tc.want)
			}
		})
	}
}

// A late new source whose blocks stop coming for a moment keeps filling: fillStall is
// for a source that has delivered all it has, not for one still behind real time.
func TestLateNewSourceWaitsThroughAStall(t *testing.T) {
	t.Parallel()

	m := NewMixer(io.Discard, true)

	var state mixRun

	state.ch, state.seenFlush, state.fillGrew = make(chan pcmBlock, sourceBufferBlocks), 0, time.Now()

	m.NewSource()
	m.noteFlush(&state)
	state.forceGap = false

	queue := func(n int) {
		for range n {
			state.ch <- pcmBlock{pcm: pcm(blockFrames, 1000), gen: m.flushGen.Load(), end: nil}
		}

		m.checkFill(&state)
	}

	queue(trackRestartBlocks - 1)
	state.firstQueued = state.firstQueued.Add(-5 * time.Second)
	queue(1)
	state.fillGrew = state.fillGrew.Add(-time.Second)
	m.checkFill(&state)

	if !state.filling {
		t.Fatal("a late new source played half a second after a stall")
	}

	if state.settling != 0 {
		t.Fatalf("settling %d after a source switch, want 0: an underrun refills the prebuffer", state.settling)
	}
}

// The new source's start is over once its first block played: a later track change is
// one again, however late it comes in.
func TestNewSourceEndsWithItsFirstBlock(t *testing.T) {
	t.Parallel()

	m := NewMixer(io.Discard, true)

	var state mixRun

	state.ch, state.seenFlush, state.fillGrew = make(chan pcmBlock, sourceBufferBlocks), 0, time.Now()

	m.NewSource()

	if got := startsAfter(m, &state, true); got != prebufferBlocks {
		t.Fatalf("late new source played after %d blocks, want %d", got, prebufferBlocks)
	}

	if block, _ := m.takeSource(t.Context(), &state); len(block) == 0 {
		t.Fatal("no block after the fill")
	}

	m.Flush()

	for len(state.ch) > 0 {
		<-state.ch
	}

	if got := startsAfter(m, &state, true); got != trackRestartBlocks {
		t.Fatalf("track change after the new source played after %d blocks, want %d", got, trackRestartBlocks)
	}
}

// writeLate writes blocks into w as the owner's first Spotify play came in on 2026-12-12:
// at half of real time for its first two seconds, then at four times, until ctx ends.
func writeLate(ctx context.Context, w io.Writer) {
	block := pcm(blockFrames, 1000)
	start := time.Now()

	for ctx.Err() == nil {
		gap := blockDuration * 2
		if time.Since(start) > 2*time.Second {
			gap = blockDuration / 4
		}

		_, err := w.Write(block)
		if err != nil {
			return
		}

		time.Sleep(gap)
	}
}

// A late source through the whole Mixer: after a track-change flush it ran dry and
// stuttered, after a source switch it waits until it has caught up and plays without one.
func TestLateNewSourcePlaysWithoutAnUnderrun(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name      string
		flush     func(m *Mixer)
		underruns bool
	}{
		{"track change", (*Mixer).Flush, true},
		{"source switch", (*Mixer).NewSource, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			m := NewMixer(io.Discard, true)
			ctx, cancel := context.WithCancel(t.Context())
			pr, pw := io.Pipe()
			done := make(chan struct{})

			go func() { _ = m.Run(ctx, pr); close(done) }()

			time.Sleep(100 * time.Millisecond) // Run is filling for its start
			tc.flush(m)
			time.Sleep(100 * time.Millisecond) // and has seen the flush

			go writeLate(ctx, pw)

			time.Sleep(5 * time.Second) // the source still writes, four times faster than it plays

			got := m.Health().Underruns

			cancel()
			_ = pw.Close()
			<-done

			if tc.underruns && got == 0 {
				t.Fatal("no underrun after a track-change flush: the test no longer feeds a late source")
			}

			if !tc.underruns && got != 0 {
				t.Fatalf("%d underruns in a late new source's first five seconds, want 0", got)
			}
		})
	}
}
