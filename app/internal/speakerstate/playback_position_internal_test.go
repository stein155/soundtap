// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package speakerstate

import (
	"testing"
	"time"
)

func TestPositionStopsWhereThePauseFoundIt(t *testing.T) {
	t.Parallel()

	spk := New()

	err := spk.Select(t.Context(), "AIRPLAY", "", "", "", "", "")
	if err != nil {
		t.Fatal(err)
	}

	spk.SetPosition("AIRPLAY", 1000, 60000)
	spk.lock()
	spk.positionAt = spk.positionAt.Add(-5 * time.Second)
	spk.unlock()
	spk.SetPaused("AIRPLAY", true)

	_, pos, dur := spk.Position()
	if pos < 6000 || pos > 7000 || dur != 60000 {
		t.Fatalf("paused at %d of %d, want about 6000", pos, dur)
	}

	spk.SetPaused("AIRPLAY", false)

	if _, again, _ := spk.Position(); again < pos || again > pos+1000 {
		t.Fatalf("resumed at %d after pausing at %d", again, pos)
	}
}

func TestUPnPPositionStartsWithTheDecoderAndResumesFromPause(t *testing.T) {
	t.Parallel()

	spk := New()
	ctx := t.Context()

	_, err := spk.SelectUPnP(ctx, "http://192.0.2.1/tone.wav", "Tone", "", time.Minute)
	if err != nil {
		t.Fatal(err)
	}

	attempt := spk.BeginBuffering(sourceUPnP)
	if _, pos, dur := spk.Position(); pos != 0 || dur != 60000 {
		t.Fatalf("buffering at %d of %d, want 0 of 60000", pos, dur)
	}

	spk.ConfirmPlaying(attempt)
	spk.lock()
	spk.upnp.startedAt = spk.upnp.startedAt.Add(-5 * time.Second)
	spk.unlock()

	_, pos, dur := spk.Position()
	if pos < 5000 || pos >= 6000 || dur != 60000 {
		t.Fatalf("playing at %d of %d, want about 5000 of 60000", pos, dur)
	}

	err = spk.Key(ctx, "PAUSE")
	if err != nil {
		t.Fatal(err)
	}

	_, paused, _ := spk.Position()
	if paused < 5000 || spk.StartAt().Milliseconds() != int64(paused) {
		t.Fatalf("paused at %d, decoder offset = %s", paused, spk.StartAt())
	}

	err = spk.Key(ctx, "PLAY")
	if err != nil {
		t.Fatal(err)
	}

	if _, resumed, _ := spk.Position(); resumed != paused {
		t.Fatalf("buffering at %d after pausing at %d", resumed, paused)
	}
}

// Folder metadata can arrive before the decoder starts the first track.
func TestUPnPFolderFirstTrackPositionProgresses(t *testing.T) {
	t.Parallel()

	spk := New()
	ctx := t.Context()

	gen, err := spk.SelectUPnP(ctx, "http://192.0.2.1/first.wav", "First", "", 0)
	if err != nil {
		t.Fatal(err)
	}

	attempt := spk.BeginBuffering(sourceUPnP)
	spk.SetUPnPDuration(gen, time.Minute)

	err = spk.SetTrackMeta(ctx, sourceUPnP, "", "Artist", "")
	if err != nil {
		t.Fatal(err)
	}

	_, pos, _ := spk.Position()
	if pos != 0 {
		t.Fatalf("before decoder confirmation position = %d, want 0", pos)
	}

	spk.ConfirmPlaying(attempt)
	spk.lock()
	spk.upnp.startedAt = spk.upnp.startedAt.Add(-5 * time.Second)
	spk.unlock()

	if _, pos, dur := spk.Position(); pos < 5000 || pos >= 6000 || dur != 60000 {
		t.Fatalf("first folder track position = %d of %d, want about 5000 of 60000", pos, dur)
	}
}
