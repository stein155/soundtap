// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package main

import (
	"context"
	"runtime"
	"runtime/metrics"
	"testing"
	"time"
)

func freeHeap() uint64 {
	free := []metrics.Sample{{Name: "/memory/classes/heap/free:bytes"}}
	metrics.Read(free)

	return free[0].Value.Uint64()
}

// allocateGarbage allocates n bytes in 1 KiB pieces and drops them.
func allocateGarbage(n int) {
	garbage := make([][]byte, 0, n/1024)
	for range n / 1024 {
		garbage = append(garbage, make([]byte, 1024))
	}

	runtime.KeepAlive(garbage)
}

// A burst of garbage leaves free pages the runtime keeps; giveBackFreeHeap hands them back.
//
//nolint:paralleltest // it reads the process-wide heap, which other tests move
func TestGiveBackFreeHeapReturnsFreePages(t *testing.T) {
	allocateGarbage(16 << 20)
	runtime.GC() //nolint:revive // the burst must be collected before the heap is read

	before := freeHeap()
	if before < 4*giveBackMin {
		t.Fatalf("free heap after a 16 MiB burst = %d bytes, want at least %d to test with", before, 4*giveBackMin)
	}

	giveBackFreeHeap()

	// Not zero: whatever else runs in the process may free pages meanwhile.
	if after := freeHeap(); after > before/4 {
		t.Errorf("free heap after giving back = %d bytes, want under a quarter of the %d before", after, before)
	}
}

// It gives back only while standby holds at two ticks in a row.
func TestRunGiveBackOnlyInStandby(t *testing.T) {
	t.Parallel()

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	seen := []bool{false, true, true, true, false, true, false, true, true}
	tick, gave := 0, 0

	standby := func() bool {
		if tick == len(seen) {
			cancel()

			return false
		}

		tick++

		return seen[tick-1]
	}

	runGiveBack(ctx, time.Millisecond, standby, func() { gave++ })

	if gave != 3 {
		t.Errorf("gave back %d times, want 3 (ticks 3, 4 and 9)", gave)
	}
}
