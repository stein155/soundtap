// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package audio

import (
	"io"
	"testing"
)

// A line input is never all zeros, so the Mixer counts as loud only the source blocks
// whose peak reaches the quiet level, and only while one is set. The highest peak is kept
// for the log until it is taken.
func TestSourceLoudBlocksCountOnlyPeaksAtTheQuietLevel(t *testing.T) {
	t.Parallel()

	mixer := NewMixer(io.Discard, false)
	state := mixRun{out: make([]byte, BlockBytes)}
	play := func(v int16) { mixer.shapeSource(&state, pcm(blockFrames, v)) }

	play(1000) // no level set: nothing measured

	if got := mixer.Health().SourceLoudBlocks; got != 0 {
		t.Fatalf("%d loud blocks counted with no quiet level set", got)
	}

	mixer.SetQuietLevel(33)
	play(-20) // the noise floor
	play(32)

	if got := mixer.Health().SourceLoudBlocks; got != 0 {
		t.Fatalf("%d loud blocks counted below the quiet level", got)
	}

	if got := mixer.TakeSourcePeak(); got != 32 {
		t.Fatalf("peak = %d, want 32", got)
	}

	play(-33)
	play(4000)

	if got := mixer.Health().SourceLoudBlocks; got != 2 {
		t.Fatalf("%d loud blocks, want 2", got)
	}

	if got, again := mixer.TakeSourcePeak(), mixer.TakeSourcePeak(); got != 4000 || again != 0 {
		t.Fatalf("peaks taken = %d then %d, want 4000 then 0", got, again)
	}
}
