// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package main

import (
	"context"
	"runtime/debug"
	"runtime/metrics"
	"time"
)

const (
	// giveBackEvery is how often a speaker in standby looks for free heap to hand back.
	giveBackEvery = 10 * time.Minute
	// giveBackMin is the free heap worth a collection to hand back.
	giveBackMin = 1 << 20
)

// runGiveBack hands the heap's free pages back to the kernel while the speaker stays in
// standby. The Go runtime keeps freed pages up to about its heap goal, twice the live heap,
// for reuse: a burst of work, such as the nightly preset prewarm or a support read, leaves a
// speaker that plays nothing holding megabytes it does not use. Only in standby, seen at two
// ticks in a row, so nothing that plays pays for the collection. Live memory is not touched:
// growth of that still shows.
func runGiveBack(ctx context.Context, every time.Duration, standby func() bool, giveBack func()) {
	ticker := time.NewTicker(every)
	defer ticker.Stop()

	was := false

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}

		now := standby()
		if was && now {
			giveBack()
		}

		was = now
	}
}

// giveBackFreeHeap returns the heap's free pages to the kernel when there are enough of them
// to be worth a collection.
func giveBackFreeHeap() {
	free := []metrics.Sample{{Name: "/memory/classes/heap/free:bytes"}}
	metrics.Read(free)

	if free[0].Value.Uint64() >= giveBackMin {
		debug.FreeOSMemory()
	}
}
