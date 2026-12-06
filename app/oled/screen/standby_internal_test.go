// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package screen

import (
	"fmt"
	"testing"
)

// What stock's standby clock puts on the panel, from its bitmaps (OLED_Clock_0..9.png,
// OLED_Clock_Colon.png and OLED_Clock_PM.png of 27.0.6, drawn unscaled, the panel taking
// each pixel's high four bits): white digits 20 px tall, and over the 1440 minutes of a day
// a light output of 376 white pixels on average on a 24-hour clock and 325 on a 12-hour one,
// each grey level counted by its pulse in the panel's grey table. Stock has a PM bitmap and
// none for AM: a 12-hour clock is marked in the afternoon alone.
const (
	stockClockLevel   = 15
	stockDigitHeight  = 20
	stockClockLight24 = 376
	stockClockLight12 = 325
)

// The standby clock is as bright as stock's and no brighter, on a 24-hour clock and on a
// 12-hour one with its PM: its digits and the PM are full white, as stock's are, and thin
// enough that the clock as a whole gives no more light than stock's, and at most a tenth less.
func TestStandbyIsAsBrightAsStock(t *testing.T) {
	t.Parallel()

	const (
		minutes = 24 * 60
		noon    = minutes / 2
	)

	clocks := []struct {
		name   string
		stock  float64
		hour12 bool
	}{{"24-hour", stockClockLight24, false}, {"12-hour", stockClockLight12, true}}

	for _, clock := range clocks {
		light := 0.0

		for minute := range minutes {
			text, marker := fmt.Sprintf("%02d:%02d", minute/60, minute%60), ""
			if clock.hour12 {
				text = fmt.Sprintf("%d:%02d", (minute/60+11)%12+1, minute%60)

				if minute >= noon {
					marker = "PM"
				}
			}

			light += standbyLight(t, text, marker)
		}

		light /= minutes
		if light > clock.stock || light < 0.9*clock.stock {
			t.Errorf("the %s clock gives the light of %.0f white pixels, stock's %.0f", clock.name, light, clock.stock)
		}
	}
}

// standbyLight is the light the standby clock gives showing text and marker, in white pixels.
// It fails the test when the clock's brightest pixel or its digits' height is not stock's,
// or when the marker's brightest pixel is not.
func standbyLight(t *testing.T, text, marker string) float64 {
	t.Helper()

	// The panel's grey table: how long a level's pixel is lit, white being 63.
	pulse := []float64{0, 3, 6, 8, 11, 14, 18, 22, 27, 31, 36, 41, 46, 51, 57, 63}
	digits := Standby(text, "", 0, 0).Pix(maxLevel)
	top, bottom, brightest := frameHeight, 0, 0

	for index, grey := range digits {
		if level := int(grey) / levelStep; level > 0 {
			top, bottom, brightest = min(top, index/frameWidth), max(bottom, index/frameWidth), max(brightest, level)
		}
	}

	height := bottom - top + 1
	if brightest != stockClockLevel || height < stockDigitHeight || height > stockDigitHeight+1 {
		t.Fatalf("%s: digits of grey %d, %d px tall; stock's are grey %d, %d px", text, brightest, height,
			stockClockLevel, stockDigitHeight)
	}

	light, lowest := 0.0, 0

	for index, grey := range Standby(text, marker, 0, 0).Pix(maxLevel) {
		level := int(grey) / levelStep
		light += pulse[level] / pulse[maxLevel]

		// The marker is what is lit under the digits' line.
		if marker != "" && index/frameWidth > bottom {
			lowest = max(lowest, level)
		}
	}

	if marker != "" && lowest != stockClockLevel {
		t.Fatalf("%s %s: the marker's brightest pixel is grey %d, stock's is %d", text, marker, lowest, stockClockLevel)
	}

	return light
}
