// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package main

import (
	"context"
	"log/slog"
	"testing"
	"time"

	"github.com/stein155/soundtap/app/internal/audio"
	"github.com/stein155/soundtap/app/internal/web"
)

type selfTestRecorder struct {
	confirmed bool
	ran       chan web.SinkFlow
}

func (r *selfTestRecorder) BootConfirmed() bool { return r.confirmed }

func (r *selfTestRecorder) RunSelfTest(_ context.Context, sink web.SinkFlow) {
	r.ran <- sink
}

// The self-test waits for the boot confirmation and runs only on a confirmed boot, with
// the Mixer's count of bytes sent to the DAC.
func TestSelfTestOnlyAfterTheConfirmation(t *testing.T) {
	t.Parallel()

	for _, confirmed := range []bool{true, false} {
		gate := newBootGate()
		srv := &selfTestRecorder{confirmed: confirmed, ran: make(chan web.SinkFlow, 1)}
		pump := func() audio.Health { return audio.Health{SinkBytes: 42} }
		done := make(chan struct{})

		go func() {
			defer close(done)

			// Started long enough ago that only the confirmation is waited for.
			started := time.Now().Add(-selfTestAfter)
			selfTestAfterUpdate(t.Context(), srv, gate, started, pump, slog.New(slog.DiscardHandler))
		}()

		select {
		case <-srv.ran:
			t.Fatal("ran before the boot was confirmed")
		case <-time.After(20 * time.Millisecond):
		}

		close(gate.attempted)
		<-done

		select {
		case sink := <-srv.ran:
			if !confirmed {
				t.Error("ran on an unconfirmed boot")
			} else if sink == nil {
				t.Error("not given the DAC's byte count")
			} else if bytes, _ := sink(); bytes != 42 {
				t.Error("not given the DAC's byte count")
			}
		default:
			if confirmed {
				t.Error("did not run on a confirmed boot")
			}
		}
	}
}
