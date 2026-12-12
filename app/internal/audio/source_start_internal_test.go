// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package audio

import (
	"io"
	"testing"
	"time"
)

// queueBlocks puts n blocks of the current flush generation in the jitter buffer.
func queueBlocks(m *Mixer, state *mixRun, n int) {
	for range n {
		state.ch <- pcmBlock{pcm: pcm(blockFrames, 1000), gen: m.flushGen.Load(), end: nil}
	}
}

// startsAfter fills the queue a block at a time after a flush and reports how many blocks
// were queued when the Mixer let the stream play.
func startsAfter(m *Mixer, state *mixRun) int {
	m.noteFlush(state)
	state.forceGap = false

	for queued := 1; queued <= cap(state.ch); queued++ {
		queueBlocks(m, state, 1)
		m.checkFill(state)

		if !state.filling {
			return queued
		}
	}

	return -1
}

// A Spotify preset pressed while radio played, or after a power-off, started behind the
// half second a track change gets. librespot's first play after a cold start came in
// slower than real time, so it stuttered for its first seconds (ST20 2026-12-12). A new
// source starts behind the model's full prebuffer, as at Run's start; a track change
// inside a source keeps the short restart.
func TestNewSourceStartsBehindTheFullPrebuffer(t *testing.T) {
	t.Parallel()

	const st20 = 6 * time.Second

	prebuffer := int(st20 / (blockFrames * time.Second / SampleRate))

	for _, tc := range []struct {
		name  string
		flush func(m *Mixer)
		want  int
	}{
		{"track change", (*Mixer).Flush, trackRestartBlocks},
		{"source switch", (*Mixer).NewSource, prebuffer},
		// The switch's later plain flush (the claim's, or a track flush before the new
		// source played) must not shorten the new source's start.
		{"source switch, then a flush", func(m *Mixer) { m.NewSource(); m.Flush() }, prebuffer},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			m := NewMixer(io.Discard, true)
			m.SetPrebuffer(st20)

			var state mixRun

			state.ch, state.seenFlush, state.fillGrew = make(chan pcmBlock, prebuffer+sourceBufferBlocks), 0, time.Now()

			tc.flush(m)

			if got := startsAfter(m, &state); got != tc.want {
				t.Fatalf("played after %d blocks queued, want %d", got, tc.want)
			}

			// An underrun in the new source's first seconds refills the full prebuffer too.
			if tc.want == prebuffer && state.settling != 0 {
				t.Fatalf("settling %d after a source switch, want 0", state.settling)
			}
		})
	}
}

// The new source's start is over once its first block played: a later track change is
// one again.
func TestNewSourceEndsWithItsFirstBlock(t *testing.T) {
	t.Parallel()

	m := NewMixer(io.Discard, true)
	var state mixRun

	state.ch, state.seenFlush, state.fillGrew = make(chan pcmBlock, sourceBufferBlocks), 0, time.Now()

	m.NewSource()

	if got := startsAfter(m, &state); got != prebufferBlocks {
		t.Fatalf("new source played after %d blocks, want %d", got, prebufferBlocks)
	}

	if block, _ := m.takeSource(t.Context(), &state); len(block) == 0 {
		t.Fatal("no block after the fill")
	}

	m.Flush()

	for len(state.ch) > 0 {
		<-state.ch
	}

	if got := startsAfter(m, &state); got != trackRestartBlocks {
		t.Fatalf("track change after the new source played after %d blocks, want %d", got, trackRestartBlocks)
	}
}
