// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package audio

import (
	"context"
	"errors"
	"io"
	"os"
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

// The feeder must place the marker after even a partial final FIFO block.
func TestStreamEndMarkerFollowsFIFOAudio(t *testing.T) {
	t.Parallel()

	reader, writer, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer reader.Close()

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	mixer := NewMixer(io.Discard, false)
	blocks := make(chan pcmBlock, 8)

	go mixer.feed(ctx, reader, blocks)

	data := make([]byte, blockBytes+frameBytes)

	_, err = writer.Write(data)
	if err != nil {
		t.Fatal(err)
	}

	err = writer.Close()
	if err != nil {
		t.Fatal(err)
	}

	done := mixer.MarkStreamEnd()
	got := 0

	for {
		select {
		case block := <-blocks:
			if block.end != nil {
				if got != len(data) {
					t.Fatalf("marker followed %d bytes, want %d", got, len(data))
				}

				if block.end != done {
					t.Fatal("wrong marker")
				}

				return
			}

			got += len(block.pcm)
		case <-time.After(3 * time.Second):
			t.Fatal("marker did not arrive")
		}
	}
}

// A read of the bus that an end request's deadline cut short while audio still waits in the
// pipe must not queue the marker: it would overtake that audio.
func TestStreamEndMarkerWaitsForQueuedAudio(t *testing.T) {
	t.Parallel()

	reader, writer, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer reader.Close()

	_, err = writer.Write(make([]byte, blockBytes))
	if err != nil {
		t.Fatal(err)
	}

	err = writer.Close()
	if err != nil {
		t.Fatal(err)
	}

	mixer := NewMixer(io.Discard, false)
	blocks := make(chan pcmBlock, 1)
	done := mixer.MarkStreamEnd()
	request := mixer.endRequest.Load()

	mixer.settleEnd(t.Context(), reader, request, os.ErrDeadlineExceeded, 0, blocks)

	select {
	case <-blocks:
		t.Fatal("marker queued ahead of audio still in the pipe")
	default:
	}

	if mixer.endRequest.Load() != request {
		t.Fatal("the end request was dropped")
	}

	_ = done
}

var errSinkClosed = errors.New("sink closed")

// gatedSink hands each write to the test and waits for it to be allowed; stop ends the wait.
type gatedSink struct {
	stop   <-chan struct{}
	blocks chan []byte
	allow  chan struct{}
}

func (s *gatedSink) Write(pcm []byte) (int, error) {
	select {
	case s.blocks <- append([]byte(nil), pcm...):
	case <-s.stop:
		return 0, errSinkClosed
	}

	select {
	case <-s.allow:
		return len(pcm), nil
	case <-s.stop:
		return 0, errSinkClosed
	}
}

func TestStreamEndWaitsForOutputWriter(t *testing.T) {
	t.Parallel()

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	reader, writer, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer reader.Close()

	sink := &gatedSink{stop: ctx.Done(), blocks: make(chan []byte), allow: make(chan struct{})}
	mixer := NewMixer(sink, false)
	mixer.SetPrebuffer(20 * time.Millisecond)

	go func() { _ = mixer.Run(ctx, reader) }()

	data := make([]byte, 2*blockBytes)
	for i := range data {
		data[i] = 1
	}

	// The whole track fits in the pipe, as when the decoder is long gone.
	_, err = writer.Write(data)
	if err != nil {
		t.Fatal(err)
	}

	err = writer.Close()
	if err != nil {
		t.Fatal(err)
	}

	done := mixer.MarkStreamEnd()
	played := 0
	deadline := time.After(4 * time.Second)

	for {
		select {
		case block := <-sink.blocks:
			// The source's blocks end on its samples; the fade-out the Mixer writes once it
			// took the marker ends on silence, and a loaded runner may hand it over first.
			if nonzeroPCM(block[len(block)-frameBytes:]) {
				played++
				// A slow output: the marker must not fire while this write is pending.
				select {
				case <-done:
					t.Fatal("marker fired while source output was blocked")
				case <-time.After(300 * time.Millisecond):
				}
			}

			sink.allow <- struct{}{}
		case <-done:
			if played < 2 {
				t.Fatalf("marker fired after %d source blocks, want 2", played)
			}

			return
		case <-deadline:
			t.Fatalf("marker timed out after %d source blocks", played)
		}
	}
}

// A UPnP folder queue counted one underrun per track change (ST10 2026-12-02): the next
// track was selected as soon as the end marker fired, and the player cleared the ended
// flag before the Mixer saw the queue run dry. The marker itself keeps that gap from
// counting; once the next stream's audio comes, a stall counts again.
func TestGapAfterEndMarkerIsNoUnderrun(t *testing.T) {
	t.Parallel()

	mixer := NewMixer(io.Discard, false)
	mixer.SetStreamEnded(true)

	var state mixRun

	state.ch = make(chan pcmBlock, 1)
	state.wait = time.NewTimer(time.Hour)
	state.wait.Stop()

	end := make(chan struct{})
	state.ch <- pcmBlock{pcm: nil, gen: 0, end: end}

	if _, done := mixer.takeSource(context.Background(), &state); done {
		t.Fatal("done on the end marker")
	}

	<-end
	// The folder queue starts the next track: the player says a stream plays again
	// before its decoder has written anything.
	mixer.SetStreamEnded(false)

	stall := func() {
		t.Helper()

		state.filling = false
		if _, done := mixer.takeSource(context.Background(), &state); done || !state.filling {
			t.Fatalf("done %v filling %v, want a stall that refills", done, state.filling)
		}
	}

	stall()

	if got := mixer.Health().Underruns; got != 0 {
		t.Fatalf("gap between tracks: underruns %d, want 0", got)
	}

	state.ch <- pcmBlock{pcm: make([]byte, blockBytes), gen: 0, end: nil}

	state.filling = false
	if _, done := mixer.takeSource(context.Background(), &state); done {
		t.Fatal("done on the next track's audio")
	}

	stall()

	if got := mixer.Health().Underruns; got != 1 {
		t.Errorf("stall inside the next track: underruns %d, want 1", got)
	}
}
