// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package audio

import (
	"context"
	"io"
	"testing"
	"time"
)

// A UPnP queue ended on one underrun: its last track's tail played out with nothing
// behind it. A source that said its stream ended runs dry without counting one; a
// source that did not still counts every stall.
func TestEndedStreamRunningDryIsNoUnderrun(t *testing.T) {
	t.Parallel()

	for _, ended := range []bool{true, false} {
		mixer := NewMixer(io.Discard, false)
		mixer.SetStreamEnded(ended)

		var state mixRun

		state.ch = make(chan pcmBlock, 1)
		state.wait = time.NewTimer(time.Hour)
		state.wait.Stop()

		_, done := mixer.takeSource(context.Background(), &state)
		if done || !state.filling {
			t.Fatalf("ended %v: done %v filling %v, want a stall that refills", ended, done, state.filling)
		}

		want := uint64(1)
		if ended {
			want = 0
		}

		if got := mixer.Health().Underruns; got != want {
			t.Errorf("ended %v: underruns %d, want %d", ended, got, want)
		}
	}
}
