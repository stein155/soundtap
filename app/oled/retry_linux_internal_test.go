// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

//go:build linux

package oled

import (
	"bytes"
	"errors"
	"testing"
)

func TestFailedFadeRestoresContrastOnRevert(t *testing.T) {
	t.Parallel()

	for _, kind := range []panelKind{panel0, panel1} {
		bus := &fakeBus{events: nil, failWrite: 2, writes: 0, written: 0}

		var (
			timing lineTiming
			panel  spiOLED
		)

		panel.wire, _, _ = testWire(bus, &timing)
		frame := make([]byte, Width*Height)
		panel.drawn(frame, kind.fullContrast())

		frame[0] = 255

		err := panel.draw(frame, 10)
		if !errors.Is(err, errBusFault) {
			t.Fatalf("failed transfer: %v", err)
		}

		frame[0] = 0

		steps := drawSteps(&panel.panelState, frame, kind.fullContrast())
		if len(steps) != 3 || len(steps[1].buf) != Width*Height/2 ||
			!bytes.Equal(steps[2].buf, []byte{cmdContrast, kind.oledInit()[8], cmdOn}) {
			t.Fatalf("panel %d: reverted frame lacks full repair", kind)
		}

		err = panel.draw(frame, kind.fullContrast())
		if err != nil {
			t.Fatal(err)
		}

		if len(drawSteps(&panel.panelState, frame, kind.fullContrast())) != 0 {
			t.Fatal("cache not restored")
		}
	}
}
