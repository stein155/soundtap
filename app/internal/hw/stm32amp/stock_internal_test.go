// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package stm32amp

import "testing"

// TestRegistersAreStocks pins the register numbers, sizes and bus timing to what stock's
// snd-burnspa.ko holds (docs/hardware/coprocessor-facts.md): a change here is a change away
// from the driver the controller was built for.
func TestRegistersAreStocks(t *testing.T) {
	t.Parallel()

	for name, pair := range map[string][2]int64{
		"address":            {Address, 0x1d},
		"version":            {RegVersion, 0x01},
		"ampState":           {RegAmpState, 0x04},
		"i2sClocksValid":     {RegI2SClocksValid, 0x06},
		"thermalAttenuation": {RegThermalAttenuation, 0x10},
		"sourceSelect":       {RegSourceSelect, 0x11},
		"interruptStatus":    {RegInterruptStatus, 0x12},
		"amp fault bit":      {interruptFault, 1 << 4},
		"version size":       {versionLen, 64},
		"attenuation size":   {attenuationLen, 4},
		"i2c_delay, in us":   {stepDelay.Microseconds(), 200},
		"max_retry":          {maxRounds, 5},
	} {
		if pair[0] != pair[1] {
			t.Errorf("%s = %#x, stock has %#x", name, pair[0], pair[1])
		}
	}

	for reg := range 0x100 {
		want := reg == 0x06 || reg == 0x11
		if writable(byte(reg)) != want {
			t.Errorf("writable(%#02x) = %v, stock writes only 0x06 and 0x11", reg, !want)
		}
	}
}
