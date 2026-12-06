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
