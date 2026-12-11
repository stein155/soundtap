// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package main

import (
	"context"
	"io"
	"log/slog"
	"os"
	"sync/atomic"
	"time"
)

// A McASP that clocks a codec over I2S must keep its transmit clocks running when playback
// stops: on an underrun, and once the pump closes aplay in standby. Kernel patch 0012 does
// that where the tree asks for it (ti,keep-tx-clocks). Without it the codec loses MCLK,
// BCLK and WCLK for the gap and the speaker plops (the ST20, 2026-12-11). This checks the
// running kernel does it, so a build that lost the patch or the property shows up as an
// error in the log and the support bundle instead of as plops.

// mcaspTxClocks are GBLCTLX's high-frequency clock, bit clock and frame sync bits.
const mcaspTxClocks = 1<<9 | 1<<8 | 1<<12

// mcaspOpMode is McASP0's op-mode in the running tree: 4 bytes, 0 for I2S, 1 for S/PDIF.
const mcaspOpMode = "/sys/bus/platform/devices/48038000.mcasp/of_node/op-mode"

// mcaspRestCheckAfter gives the pump time to close aplay after the rest began.
const mcaspRestCheckAfter = 2 * time.Second

// mcaspI2S reports whether McASP0 clocks a codec over I2S on this board.
func mcaspI2S() bool {
	b, err := os.ReadFile(mcaspOpMode)

	return err == nil && len(b) == 4 && b[0]|b[1]|b[2]|b[3] == 0
}

// xrunSignal sends on ch, without blocking, after each Write that counted an underrun.
type xrunSignal struct {
	w     io.Writer
	count *atomic.Uint64
	ch    chan<- struct{}
}

func (x xrunSignal) Write(p []byte) (int, error) {
	before := x.count.Load()
	n, err := x.w.Write(p)

	if x.count.Load() != before {
		select {
		case x.ch <- struct{}{}:
		default:
		}
	}

	return n, err //nolint:wrapcheck // a pass-through writer
}

// mcaspXruns carries the sink's underruns to watchMcASPClocks; nil where nothing watches.
//
//nolint:gochecknoglobals // process-wide: set before the pump starts, read by every sink open
var mcaspXruns chan struct{}

// mcaspClocksStopped is the reason the transmit clocks are not running, or "" when they are.
func mcaspClocksStopped(gblctlx uint32, idle bool) string {
	switch {
	case idle:
		return "module idle"
	case gblctlx&mcaspTxClocks != mcaspTxClocks:
		return "clocks in reset"
	default:
		return ""
	}
}

// watchMcASPClocks reads McASP0's transmit control after every underrun and each time the
// pump has rested, and logs an error the first time of each that the clocks had stopped.
func watchMcASPClocks(ctx context.Context, read func() (uint32, bool, error), xruns <-chan struct{}, log *slog.Logger) {
	reported := map[string]bool{}
	check := func(when string) {
		gblctlx, idle, err := read()
		if err != nil {
			if !reported["read"] {
				reported["read"] = true

				log.Warn("McASP clock check unavailable", "err", err)
			}

			return
		}

		why := mcaspClocksStopped(gblctlx, idle)
		if why == "" && !reported["ok "+when] {
			reported["ok "+when] = true

			log.Info("McASP transmit clocks kept", "when", when, "gblctlx", gblctlx)
		}

		if why != "" && !reported[when] {
			reported[when] = true

			log.Error("McASP transmit clocks stopped: the codec loses its clocks and the speaker plops",
				"when", when, "why", why, "gblctlx", gblctlx)
		}
	}

	for {
		_, _, changed := pumpRest.state()
		select {
		case <-ctx.Done():
			return
		case <-xruns:
			check("underrun")
		case <-changed:
			// The pump closes aplay when it rests; give it time, then look.
			if rest, _, _ := pumpRest.state(); rest && sleepUnlessDone(ctx, mcaspRestCheckAfter) {
				if still, _, _ := pumpRest.state(); still {
					check("standby")
				}
			}
		}
	}
}
