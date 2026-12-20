// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package main

import (
	"io"
	"testing"
	"time"

	"github.com/stein155/soundtap/app/internal/audio"
	"github.com/stein155/soundtap/app/internal/speakerstate"
)

func TestBluetoothPauseDropsIncomingAudioUntilPlay(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	speaker := speakerstate.New()

	err := speaker.SetSource(ctx, sourceBluetooth)
	if err != nil {
		t.Fatal(err)
	}

	speaker.ApplyKey("PAUSE")
	mix, _ := newArbiterMixer(speaker)
	mix.SetSink(io.Discard, true)
	mix.SetPrebuffer(20 * time.Millisecond)

	reader, writer := io.Pipe()
	defer reader.Close()
	defer writer.Close()

	go func() { _ = mix.Run(ctx, reader) }()
	// Two seconds of nonzero stereo PCM arrive after the local pause.
	pcm := make([]byte, audio.BytesPerSecond*2)
	for i := range pcm {
		pcm[i] = 1
	}

	done := make(chan error, 1)

	go func() { _, err := writer.Write(pcm); done <- err }()

	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("paused input was not drained")
	}

	time.Sleep(300 * time.Millisecond)

	if got := mix.Health().SourceNonzeroBlocks; got != 0 {
		t.Fatalf("paused audio reached output: %d blocks", got)
	}

	// The phone confirms pause and resumes without an intervening A2DP idle.
	speaker.BluetoothStatusChanged("playing") // stale tail report

	if got := speaker.StatusSnapshot().PlayStatus; got != statusPaused {
		t.Fatalf("stale playing reopened gate: %s", got)
	}

	speaker.BluetoothStatusChanged("paused")
	speaker.BluetoothStatusChanged("playing")

	go func() { _, err := writer.Write(pcm); done <- err }()

	deadline := time.Now().Add(5 * time.Second)
	for mix.Health().SourceNonzeroBlocks == 0 {
		if time.Now().After(deadline) {
			t.Fatal("audio did not resume on phone play")
		}

		time.Sleep(10 * time.Millisecond)
	}
}
