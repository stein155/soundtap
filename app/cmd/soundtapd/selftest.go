// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package main

import (
	"context"
	"log/slog"
	"time"

	"github.com/stein155/soundtap/app/internal/web"
)

// selfTestAfter is how long soundtapd has run before the self-test after an update looks
// (ADR 0158): librespot waits up to 70 s for a route and a host name, NTP and Bluetooth's
// attach take their time, and the boot is confirmed after a minute.
const selfTestAfter = 3 * time.Minute

// selfTester is the web server's side of the self-test.
type selfTester interface {
	BootConfirmed() bool
	RunSelfTest(ctx context.Context, sink web.SinkFlow)
}

// selfTestAfterUpdate runs the self-test once this boot is confirmed and soundtapd has run
// selfTestAfter. An unconfirmed boot is U-Boot's to judge (ADR 0010) and gets none. The web
// server runs it only on a version that has none yet, so a soundtapd restarted within the
// boot does not run it again.
func selfTestAfterUpdate(
	ctx context.Context, srv selfTester, gate *bootGate, started time.Time, pump audioHealth, log *slog.Logger,
) {
	select {
	case <-gate.attempted:
	case <-ctx.Done():
		return
	}

	if !srv.BootConfirmed() {
		log.Info("no self-test: the boot is not confirmed")

		return
	}

	if !sleepCtx(ctx, time.Until(started.Add(selfTestAfter))) {
		return
	}

	var sink web.SinkFlow
	if pump != nil {
		sink = func() (uint64, bool) {
			resting, _, _ := pumpRest.state()

			return pump().SinkBytes, resting
		}
	}

	srv.RunSelfTest(ctx, sink)
}
