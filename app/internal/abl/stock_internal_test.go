// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package abl

import (
	"testing"
	"time"
)

// TestTimingIsStocks pins the bus timing to abl.ko's table for 19200 baud, which counts in
// ticks of 100 us (docs/hardware/coprocessor-facts.md): a sync after 14 ticks of silence and
// a reply slot of 4 ticks. The table's other values are not pinned: what they time was not
// worked out.
func TestTimingIsStocks(t *testing.T) {
	t.Parallel()

	const tick = 100 * time.Microsecond

	for name, pair := range map[string][2]time.Duration{
		"sync gap":   {syncGap, 14 * tick},
		"reply slot": {ownSlot, 4 * tick},
	} {
		if pair[0] != pair[1] {
			t.Errorf("%s = %v, stock has %v", name, pair[0], pair[1])
		}
	}
}

// TestOwnFrameWaitsTheReplySlot holds Cycle to the reply slot: after polling its own room the
// master waits exactly 4 ticks from the end of the poll, and only then sends its own frame.
func TestOwnFrameWaitsTheReplySlot(t *testing.T) {
	t.Parallel()

	line := newFakeLine(nil)
	master := NewMaster(line, nil)
	master.now = func() time.Time { return time.Unix(0, 0) }

	var (
		slept  []time.Duration
		before []int // frames written when each sleep began
	)

	master.sleep = func(d time.Duration) {
		slept = append(slept, d)
		before = append(before, len(line.written))
	}

	err := master.SendDatagram(Broadcast, PortDiscovery, PortDiscovery, nil)
	if err != nil {
		t.Fatal(err)
	}

	err = master.Cycle()
	if err != nil {
		t.Fatal(err)
	}

	if len(line.written) != 2 || len(slept) == 0 || slept[0] != 3*byteTime+4*100*time.Microsecond || before[0] != 1 {
		t.Fatalf("wrote %d frames, slept %v with %v frames out, want the poll and 400µs between poll and frame",
			len(line.written), slept, before)
	}
}
