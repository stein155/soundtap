// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package battery

import (
	"testing"
	"time"
)

// TestThresholdsAreStocks pins the thresholds that were read back out of stock's
// BatteryMonitor (docs/hardware/coprocessor-facts.md). Both pack personalities hold the
// same values. The low-battery warning at 20 % and the read retries are not in this list:
// they were not traced in the binary.
func TestThresholdsAreStocks(t *testing.T) {
	t.Parallel()

	for name, pair := range map[string][2]int64{
		"over-voltage, above this many mV": {overVoltageMV, 13000},
		"over-voltage hold, in s":          {int64(overVoltageHold.Seconds()), 1},
		"critical RSOC, at or below":       {criticalRSOC, 1},
	} {
		if pair[0] != pair[1] {
			t.Errorf("%s = %d, stock has %d", name, pair[0], pair[1])
		}
	}
}

// TestStockBoundaries holds Step to the edges of stock's comparisons: on DC, 13000 mV held for
// the second does not ship the pack and 13001 mV does; on battery, 2 % does not and 1 % does.
func TestStockBoundaries(t *testing.T) {
	t.Parallel()

	for _, edge := range []struct {
		volt, rsoc uint16
		dc         int
		ships      bool
	}{
		{volt: 13000, rsoc: 90, dc: 0, ships: false},
		{volt: 13001, rsoc: 90, dc: 0, ships: true},
		{volt: 11000, rsoc: 2, dc: 1, ships: false},
		{volt: 11000, rsoc: 1, dc: 1, ships: true},
	} {
		bus := pack(edge.volt, edge.rsoc, statusDischarging, 0)
		now := time.Unix(0, 0)
		mon := monitor(bus, line(edge.dc), line(0), true)
		mon.cfg.Now = func() time.Time { return now }

		for range criticalReadings {
			mon.Step("BOSE_ICC")

			now = now.Add(overVoltageHold)
		}

		if shipped := len(bus.writes) > 0; shipped != edge.ships {
			t.Errorf("%d mV, %d %%, DC line %d: shipped %v, want %v",
				edge.volt, edge.rsoc, edge.dc, shipped, edge.ships)
		}
	}
}
