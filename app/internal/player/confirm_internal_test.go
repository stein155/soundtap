// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package player

import (
	"context"
	"log/slog"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stein155/soundtap/app/internal/audio"
	"github.com/stein155/soundtap/app/internal/speakerstate"
)

// confirmOutcome runs confirmPlayback for a buffering TuneIn attempt whose source delivers
// bytesPerPoll bytes of digital silence at every look, and reports whether the player was
// told the stream produced no audio.
func confirmOutcome(t *testing.T, bytesPerPoll uint64) (bool, string) {
	t.Helper()

	spk := speakerstate.New()

	err := spk.Select(context.Background(), "TUNEIN", "", "/station/s1", "One", "", "")
	if err != nil {
		t.Fatal(err)
	}

	gen := spk.BeginBuffering("TUNEIN")

	var bytes atomic.Uint64

	health := func() audio.Health {
		return audio.Health{
			BusBytes: 0, SourceBytes: bytes.Add(bytesPerPoll), SourceNonzeroBlocks: 0,
			MixedBytes: 0, MixedNonzeroBlocks: 0,
			SinkBytes: 0, SinkNonzeroBlocks: 0, Underruns: 0, NewSourceStarts: 0,
		}
	}

	reports := make(chan uint64, 1)

	log := slog.New(slog.DiscardHandler)

	confirmPlayback(context.Background(), spk, health, gen, 500*time.Millisecond, reports, log)

	return len(reports) == 1, spk.StatusSnapshot().PlayStatus
}

// A live stream that plays true zeros (a quiet passage, a silent track) delivers PCM all
// the time. It used to be reported as "stream produced no audio" once the deadline passed,
// because only non-zero blocks confirmed playback.
func TestConfirmPlaybackLiveDigitalSilence(t *testing.T) {
	t.Parallel()

	failed, status := confirmOutcome(t, confirmBlocks*audio.BlockBytes)
	if failed || status != "PLAY_STATE" {
		t.Fatalf("live digital silence: failed=%v status=%q, want playing", failed, status)
	}
}

// A source that delivers nothing is dead, and is still reported as such.
func TestConfirmPlaybackDeadSource(t *testing.T) {
	t.Parallel()

	failed, status := confirmOutcome(t, 0)
	if !failed || status == "PLAY_STATE" {
		t.Fatalf("dead source: failed=%v status=%q, want failed and not playing", failed, status)
	}
}
