// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package audio

import (
	"context"
	"io"
	"testing"
	"testing/synctest"
	"time"
)

// lateStart is how far a late source's first block is moved back: its blocks then came in
// at a fraction of real time.
const lateStart = 10 * time.Second

// newFillState is a Run state with room for queue blocks.
func newFillState(queue int) mixRun {
	var state mixRun

	state.ch, state.seenFlush, state.fillGrew = make(chan pcmBlock, queue), 0, time.Now()

	return state
}

// queueBlock queues one block of the current flush generation and lets checkFill look.
func queueBlock(mixer *Mixer, state *mixRun) {
	state.ch <- pcmBlock{pcm: pcm(blockFrames, 1000), gen: mixer.flushGen.Load(), end: nil}

	mixer.checkFill(state)
}

// startsAfter fills the queue a block at a time after a flush and reports how many blocks
// were queued when the Mixer let the stream play. A new source's first block is moved
// back by earlier, so its blocks came in that much later than real time.
func startsAfter(mixer *Mixer, state *mixRun, earlier time.Duration) int {
	mixer.noteFlush(state)
	state.forceGap = false

	for queued := 1; queued <= cap(state.ch); queued++ {
		queueBlock(mixer, state)

		if queued == 1 && state.newSource {
			state.firstQueued = state.firstQueued.Add(-earlier)
		}

		if !state.filling {
			return queued
		}
	}

	return -1
}

// switchThenFlush is a source switch and the plain flush that can follow it.
func switchThenFlush(mixer *Mixer) {
	mixer.NewSource()
	mixer.Flush()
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

	for _, scenario := range []struct {
		name    string
		flush   func(mixer *Mixer)
		earlier time.Duration
		want    int
	}{
		{"track change", (*Mixer).Flush, 0, trackRestartBlocks},
		{"late track change", (*Mixer).Flush, lateStart, trackRestartBlocks},
		{"source switch", (*Mixer).NewSource, 0, trackRestartBlocks},
		{"late source switch", (*Mixer).NewSource, lateStart, prebuffer},
		// The switch's later plain flush (the claim's, or a track flush before the new
		// source played) must not make it a track change.
		{"late source switch, then a flush", switchThenFlush, lateStart, prebuffer},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			t.Parallel()

			mixer := NewMixer(io.Discard, true)
			mixer.SetPrebuffer(st20)

			state := newFillState(prebuffer + sourceBufferBlocks)

			scenario.flush(mixer)

			if got := startsAfter(mixer, &state, scenario.earlier); got != scenario.want {
				t.Fatalf("played after %d blocks queued, want %d", got, scenario.want)
			}
		})
	}
}

// A late new source whose blocks stop coming for a moment keeps filling: fillStall is
// for a source that has delivered all it has, not for one still behind real time.
func TestLateNewSourceWaitsThroughAStall(t *testing.T) {
	t.Parallel()

	mixer := NewMixer(io.Discard, true)
	state := newFillState(sourceBufferBlocks)

	mixer.NewSource()
	mixer.noteFlush(&state)

	state.forceGap = false

	for range trackRestartBlocks - 1 {
		queueBlock(mixer, &state)
	}

	state.firstQueued = state.firstQueued.Add(-5 * time.Second)

	queueBlock(mixer, &state)

	state.fillGrew = state.fillGrew.Add(-time.Second)

	mixer.checkFill(&state)

	if !state.filling {
		t.Fatal("a late new source played half a second after a stall")
	}

	if state.settling != 0 {
		t.Fatalf("settling %d after a source switch, want 0: an underrun refills the prebuffer", state.settling)
	}
}

// A track change whose source hands over a few blocks and pauses keeps filling until it
// holds fillReserveBlocks, the stream ended, or the queue stood still for fillGiveUp: a
// blip of a few blocks and a gap after it was one more underrun per next (ST20 2027-01-02).
func TestStalledFillWaitsForAReserve(t *testing.T) {
	t.Parallel()

	for _, scenario := range []struct {
		name   string
		queued int
		idle   time.Duration
		ended  bool
		plays  bool
	}{
		{"a few blocks, paused", 3, fillStall + 100*time.Millisecond, false, false},
		{"the reserve, paused", fillReserveBlocks, fillStall, false, true},
		{"a few blocks, stopped", 3, fillGiveUp, false, true},
		{"a short clip's end", 3, fillStall, true, true},
		{"a few blocks, still coming", 3, fillStall - 100*time.Millisecond, true, false},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			t.Parallel()

			mixer := NewMixer(io.Discard, true)
			state := newFillState(sourceBufferBlocks)

			mixer.Flush()
			mixer.noteFlush(&state)

			state.forceGap = false

			for range scenario.queued {
				queueBlock(mixer, &state)
			}

			mixer.ended.Store(scenario.ended)
			state.fillGrew = time.Now().Add(-scenario.idle)

			mixer.checkFill(&state)

			if state.filling == scenario.plays {
				t.Fatalf("filling %v with %d blocks queued %v ago, want %v",
					state.filling, scenario.queued, scenario.idle, !scenario.plays)
			}
		})
	}
}

// The new source's start is over once its first block played: a later track change is
// one again, however late it comes in.
func TestNewSourceEndsWithItsFirstBlock(t *testing.T) {
	t.Parallel()

	mixer := NewMixer(io.Discard, true)
	state := newFillState(sourceBufferBlocks)

	mixer.NewSource()

	if got := startsAfter(mixer, &state, lateStart); got != prebufferBlocks {
		t.Fatalf("late new source played after %d blocks, want %d", got, prebufferBlocks)
	}

	if block, _ := mixer.takeSource(t.Context(), &state); len(block) == 0 {
		t.Fatal("no block after the fill")
	}

	mixer.Flush()

	for len(state.ch) > 0 {
		<-state.ch
	}

	if got := startsAfter(mixer, &state, lateStart); got != trackRestartBlocks {
		t.Fatalf("track change after the new source played after %d blocks, want %d", got, trackRestartBlocks)
	}
}

// writeLate writes blocks into bus as the owner's first Spotify play came in on 2026-12-12:
// at half of real time for its first slow, then at four times, until ctx ends.
func writeLate(ctx context.Context, bus io.Writer, slow time.Duration) {
	block := pcm(blockFrames, 1000)
	start := time.Now()

	for ctx.Err() == nil {
		gap := blockDuration * 2
		if time.Since(start) > slow {
			gap = blockDuration / 4
		}

		_, err := bus.Write(block)
		if err != nil {
			return
		}

		select {
		case <-ctx.Done():
		case <-time.After(gap):
		}
	}
}

// lateSourceHealth runs a Mixer, flushes it with flush and feeds it writeLate's
// source; it reports the Mixer's health after the source's first five seconds. It runs on
// a fake clock: on a loaded runner the source's sleeps overshot, so it came in later than
// writeLate says, and the Mixer's own pacing slipped as well (CI 2026-12-19: 1 underrun
// after a source switch).
func lateSourceHealth(t *testing.T, flush func(mixer *Mixer)) Health {
	t.Helper()

	var got Health

	synctest.Test(t, func(t *testing.T) {
		mixer := NewMixer(io.Discard, true)
		ctx, cancel := context.WithCancel(t.Context())
		busReader, busWriter := io.Pipe()
		done := make(chan struct{})

		go func() { _ = mixer.Run(ctx, busReader); close(done) }()

		// A flush before Run has published its queue is not one it sees.
		synctest.Wait()

		if mixer.queue.Load() == nil {
			t.Fatal("Run has not published its queue")
		}

		flush(mixer)
		time.Sleep(100 * time.Millisecond) // and Run has seen the flush

		// A track change plays its 25 blocks from the half-rate source for one second, then
		// the 25 queued blocks last another second: a source that turns fast after 2 s would
		// leave that to a block's jitter, so the slow part runs a second longer.
		go writeLate(ctx, busWriter, 3*time.Second)

		time.Sleep(5 * time.Second) // the source still writes, four times faster than it plays

		got = mixer.Health()

		cancel()

		_ = busWriter.Close()

		<-done
	})

	return got
}

// A late source through the whole Mixer: after a track-change flush it ran dry and
// stuttered, after a source switch it waits until it has caught up and plays without one.
func TestLateNewSourcePlaysWithoutAnUnderrun(t *testing.T) {
	t.Parallel()

	t.Run("track change", func(t *testing.T) {
		t.Parallel()

		got := lateSourceHealth(t, (*Mixer).Flush)
		if got.Underruns == 0 {
			t.Fatal("no underrun after a track-change flush: the test no longer feeds a late source")
		}

		if got.NewSourceStarts != 0 {
			t.Errorf("a track change counted %d new-source starts, want 0", got.NewSourceStarts)
		}
	})

	t.Run("source switch", func(t *testing.T) {
		t.Parallel()

		got := lateSourceHealth(t, (*Mixer).NewSource)
		if got.Underruns != 0 {
			t.Fatalf("%d underruns in a late new source's first five seconds, want 0", got.Underruns)
		}
		// soundtapd's "source audio plays" line waits for this count, not for any audio
		if got.NewSourceStarts != 1 {
			t.Errorf("%d new-source starts counted, want 1", got.NewSourceStarts)
		}
	})
}

// switchStorm calls NewSource and Flush from several goroutines for a second, as presets
// pressed in a row and the plain flushes after them do, and fails if a call does not return.
func switchStorm(t *testing.T, mixer *Mixer) {
	t.Helper()

	const callers = 4

	returned := make(chan struct{})
	stop := time.Now().Add(time.Second)

	for range callers {
		go func() {
			for time.Now().Before(stop) {
				switchThenFlush(mixer)
				time.Sleep(time.Millisecond)
			}

			returned <- struct{}{}
		}()
	}

	for range callers {
		select {
		case <-returned:
		case <-time.After(5 * time.Second):
			t.Fatal("NewSource or Flush did not return: the Mixer hangs")
		}
	}
}

// TestNewSourceStormDoesNotHang: source switches and flushes at any rate never block their
// callers, and Run plays the source on after them.
func TestNewSourceStormDoesNotHang(t *testing.T) {
	t.Parallel()

	mixer := NewMixer(io.Discard, true)
	ctx, cancel := context.WithCancel(t.Context())
	busReader, busWriter := io.Pipe()
	done := make(chan struct{})

	go func() { _ = mixer.Run(ctx, busReader); close(done) }()
	go writeLate(ctx, busWriter, 2*time.Second)

	switchStorm(t, mixer)

	before := mixer.Health().SourceNonzeroBlocks

	// The last switch's source reaches its prebuffer and plays: about 2 s after the storm on
	// an idle machine, but the source's sleeps and the Mixer's pacing overshoot on a loaded
	// runner, and a fixed 3 s ran out there. Waiting for it still fails a Mixer that hangs.
	for deadline := time.Now().Add(30 * time.Second); time.Now().Before(deadline); {
		if mixer.Health().SourceNonzeroBlocks != before {
			break
		}

		time.Sleep(10 * time.Millisecond)
	}

	if mixer.Health().SourceNonzeroBlocks == before {
		t.Error("the Mixer played none of the source after the switches")
	}

	cancel()

	_ = busWriter.Close()

	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("Run did not stop after its context ended")
	}
}

// realtimeHealth runs a Mixer on a source that comes in at real time, from a source switch
// made before Run started, and reports its health after played. It runs twice on the same
// Mixer, as the pump does after a sink error: only the first Run is the source's start.
func realtimeHealth(t *testing.T, played time.Duration) (Health, Health) {
	t.Helper()

	var first, again Health

	synctest.Test(t, func(t *testing.T) {
		mixer := NewMixer(io.Discard, true)
		mixer.SetPrebuffer(6 * time.Second) // the ST20's

		// The switch while the pump rests in standby: no Run sees it as a flush.
		mixer.NewSource()

		run := func() Health {
			ctx, cancel := context.WithCancel(t.Context())
			busReader, busWriter := io.Pipe()
			done, wrote := make(chan struct{}), make(chan struct{})

			go func() { _ = mixer.Run(ctx, busReader); close(done) }()

			// The writer is waited for too: one still asleep when the bubble ends is a
			// goroutine synctest calls blocked.
			go func() {
				defer close(wrote)

				block := pcm(blockFrames, 1000)

				for ctx.Err() == nil {
					_, err := busWriter.Write(block)
					if err != nil {
						return
					}

					time.Sleep(blockDuration)
				}
			}()

			time.Sleep(played)

			got := mixer.Health()

			cancel()

			_ = busWriter.Close()

			<-done
			<-wrote

			return got
		}

		first = run()
		again = run()
	})

	return first, again
}

// A source switch while the pump rested in standby started its source behind the full
// prebuffer, 6 s on the ST20, and "source audio plays" was never logged: the Run that
// woke after it had not seen its flush (WLA and ST20, 2026-12-29). It starts after half a
// second, as a switch with the pump running does, and a Run restarted later does not
// count the same source again.
func TestSourceSwitchBeforeRunStartsAsANewSource(t *testing.T) {
	t.Parallel()

	first, again := realtimeHealth(t, 1500*time.Millisecond)

	if first.NewSourceStarts != 1 {
		t.Errorf("%d new-source starts after a switch before Run, want 1", first.NewSourceStarts)
	}

	if first.SourceBytes == 0 {
		t.Error("nothing of a real-time source played 1.5 s after a switch before Run: it waits for the full prebuffer")
	}

	if again.NewSourceStarts != 1 {
		t.Errorf("%d new-source starts after Run restarted, want still 1", again.NewSourceStarts)
	}
}
