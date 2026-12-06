// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package battery

import "testing"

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
