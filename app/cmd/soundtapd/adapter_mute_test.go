// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package main

import (
	"context"
	"log/slog"
	"testing"
	"time"

	"github.com/stein155/soundtap/app/internal/speakerstate"
)

// The host's level comes with its mute flag clear: the host plays it, so SoundTap's mute
// ends, also at a level below the one stored for the unmute.
func TestAdapterHostLevelEndsTheMute(t *testing.T) {
	t.Parallel()

	spk := speakerstate.New() // level 30
	spk.ApplyKey("MUTE")

	adapterSpeaker{ctx: t.Context(), speaker: spk, do: nil}.SetVolume(12)

	if st := spk.StatusSnapshot(); st.Volume != 12 || st.Muted {
		t.Fatalf("after the host's unmuted 12: %+v, want 12 unmuted", st)
	}
}

// The host's requests run in order and never hold up the caller, which is the bus.
func TestTheHostsRequestsRunInOrderAwayFromTheBus(t *testing.T) {
	t.Parallel()

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	release, ran := make(chan struct{}), make(chan int, 2*adapterActions)
	do := newAdapterWorker(ctx, slog.New(slog.DiscardHandler))
	do(func() { <-release; ran <- 0 })

	for i := 1; i < 2*adapterActions; i++ { // more than fits: the rest is dropped, not waited for
		do(func() { ran <- i })
	}

	close(release)

	for want := range adapterActions {
		select {
		case got := <-ran:
			if got != want {
				t.Fatalf("request %d ran as number %d", got, want)
			}
		case <-time.After(5 * time.Second):
			t.Fatalf("request %d did not run", want)
		}
	}
}
