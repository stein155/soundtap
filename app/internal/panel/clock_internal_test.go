// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package panel

import (
	"bytes"
	"context"
	"image"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stein155/soundtap/app/internal/clocksync"
	"github.com/stein155/soundtap/app/internal/display"
	"github.com/stein155/soundtap/app/internal/settings"
	"github.com/stein155/soundtap/app/oled"
	"github.com/stein155/soundtap/app/oled/screen"
)

// Turning the clock off removes the frame it had put up.
//
//nolint:paralleltest // swaps clocksync.Path, a package-level setting of another package
func TestClockOffClearsStandbyFrame(t *testing.T) {
	fbPath := filepath.Join(t.TempDir(), "fb")

	err := os.WriteFile(fbPath, make([]byte, oled.Width*oled.Height), 0o600)
	if err != nil {
		t.Fatal(err)
	}

	// Like stock, no clock before the first NTP sync of the boot.
	synced := filepath.Join(t.TempDir(), "clock-synced")
	old := clocksync.Path
	clocksync.Path = synced

	// Not t.Context(): that ends only after the test, while the temp dirs are already
	// being removed. Cleanups run last-registered first, so this one, registered after
	// both TempDir calls, stops the clock loop and the display's paint loop (which writes
	// the framebuffer back as it stops) before the files go, and before clocksync.Path,
	// which the clock loop reads, is put back.
	ctx, cancel := context.WithCancel(context.Background())
	disp := display.New(ctx, fbPath, func(context.Context) bool { return true }, slog.New(slog.DiscardHandler))
	clockDone := make(chan struct{})

	t.Cleanup(func() {
		cancel()
		<-clockDone
		<-disp.Done()

		clocksync.Path = old
	})

	var off atomic.Bool

	go func() {
		defer close(clockDone)

		clockScreenEvery(ctx, disp, func() settings.Display {
			return settings.Display{Timezone: "UTC", ClockOff: off.Load(), Hour12: false}
		}, slog.New(slog.DiscardHandler), time.Millisecond)
	}()

	wait := func(what string, cond func() bool) {
		t.Helper()

		for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); {
			if cond() {
				return
			}

			time.Sleep(5 * time.Millisecond)
		}

		t.Fatalf("timed out waiting for %s", what)
	}

	time.Sleep(50 * time.Millisecond)

	if disp.HasStandby() {
		t.Fatal("a clock before the first NTP sync")
	}

	err = os.WriteFile(synced, nil, 0o600)
	if err != nil {
		t.Fatal(err)
	}

	wait("the clock frame", disp.HasStandby)
	off.Store(true)
	wait("the clock frame to go", func() bool { return !disp.HasStandby() })
}

// The standby clock walks as stock's does: one pixel in x and one in y every walkStep, back
// on the axis that reaches an edge (staying a step at the bottom), over the whole of its area.
// A moment always lands on the same place, so a restart does not jump.
func TestStandbyClockWalksLikeStock(t *testing.T) {
	t.Parallel()

	if walkStep != 4920*time.Millisecond {
		t.Errorf("walk step %v, stock's is 41 ticks of 120 ms", walkStep)
	}

	for _, hour12 := range []bool{false, true} {
		area := walkFor(hour12)
		lastX, lastY := area.at(0)
		seenX, seenY := map[int]bool{lastX: true}, map[int]bool{lastY: true}

		for step := 1; step < 4*(area.right-area.left)*(area.bottom-area.top); step++ {
			col, row := area.at(step)
			if col < area.left || col > area.right || row < area.top || row > area.bottom {
				t.Fatalf("step %d: (%d, %d) is outside %+v", step, col, row, area)
			}

			if abs(col-lastX) != 1 || (abs(row-lastY) != 1 && (row != area.bottom || lastY != area.bottom)) {
				t.Fatalf("step %d: (%d, %d) to (%d, %d) is not one diagonal step", step, lastX, lastY, col, row)
			}

			lastX, lastY, seenX[col], seenY[row] = col, row, true, true
		}

		if len(seenX) != area.right-area.left+1 || len(seenY) != area.bottom-area.top+1 {
			t.Errorf("%+v: the walk used %d columns and %d rows", area, len(seenX), len(seenY))
		}

		start := time.Date(2026, 9, 25, 23, 40, 0, 0, time.UTC).UnixMilli()
		base := time.UnixMilli(start - start%walkStep.Milliseconds()).UTC()

		for step := range 30 {
			when := base.Add(time.Duration(step) * walkStep)
			draw, key := standbyFrame(when, hour12)
			col, row := area.at(int(when.UnixMilli() / walkStep.Milliseconds()))
			marker := ""

			if hour12 && when.Hour() >= noon {
				marker = "PM"
			}

			if !bytes.Equal(draw(), screen.Standby(clockText(when, hour12), marker, col, row).Pix(fullLevel)) {
				t.Errorf("step %d: the clock is not at (%d, %d)", step, col, row)
			}

			later := when.Add(walkStep - time.Millisecond)
			if again, againKey := standbyFrame(later, hour12); later.Minute() == when.Minute() &&
				(againKey != key || !bytes.Equal(again(), draw())) {
				t.Errorf("step %d: the same step drew a different place: a restart would jump", step)
			}
		}
	}
}

// The walk takes the clock as far as stock's goes and no further: whatever the time, and
// with PM, no lit pixel leaves columns 3 to 124 and rows 7 to 99 (stock's clock group at
// the ends of its walk), so the clock never leaves the panel, and the widest and tallest
// times reach each of those edges.
func TestStandbyWalkStaysInStocksArea(t *testing.T) {
	t.Parallel()

	stock := image.Rect(3, 7, 124, 99)
	day := time.Date(2026, 9, 25, 0, 0, 0, 0, time.UTC)

	for _, hour12 := range []bool{false, true} {
		area := walkFor(hour12)
		reach := image.Rectangle{Min: image.Pt(oled.Width, oled.Height), Max: image.Pt(-1, -1)}

		for minute := range 24 * 60 {
			when := day.Add(time.Duration(minute) * time.Minute)
			marker := ""

			if hour12 && when.Hour() >= noon {
				marker = "PM"
			}

			for _, corner := range [][2]int{{area.left, area.top}, {area.right, area.bottom}} {
				frame := screen.Standby(clockText(when, hour12), marker, corner[0], corner[1]).Pix(fullLevel)
				box := litBox(frame)

				if box.Min.X < stock.Min.X || box.Max.X > stock.Max.X ||
					box.Min.Y < stock.Min.Y || box.Max.Y > stock.Max.Y {
					t.Fatalf("%s at (%d, %d) lights %v, outside stock's %v", when.Format("15:04"), corner[0], corner[1],
						box, stock)
				}

				reach = image.Rect(min(reach.Min.X, box.Min.X), min(reach.Min.Y, box.Min.Y),
					max(reach.Max.X, box.Max.X), max(reach.Max.Y, box.Max.Y))
			}
		}

		if reach != stock {
			t.Errorf("hour12 %v: the walk reaches %v, stock's %v", hour12, reach, stock)
		}
	}
}

// The standby screen is the time alone, as stock's: on a 12-hour clock PM sits under it in
// the afternoon and nothing else is drawn. The morning has no marker, as on stock.
func TestStandbyIsTheTimeAlone(t *testing.T) {
	t.Parallel()

	evening := time.Date(2026, 9, 25, 20, 42, 0, 0, time.UTC)
	draw24, key24 := standbyFrame(evening, false)
	draw12, key12 := standbyFrame(evening, true)
	tall24 := litBox(draw24()).Dy()

	tall12 := litBox(draw12()).Dy()
	if tall24 >= tall12 {
		t.Errorf("24-hour clock %d rows tall, 12-hour with PM %d: want PM on a line under it", tall24, tall12)
	}

	if !strings.Contains(key12, "PM") || strings.Contains(key24, "PM") {
		t.Errorf("keys: 24-hour %q, 12-hour %q", key24, key12)
	}

	morning := evening.Add(-12 * time.Hour)
	drawAM, keyAM := standbyFrame(morning, true)

	if tallAM := litBox(drawAM()).Dy(); tallAM != tall24 || strings.Contains(keyAM, "M") {
		t.Errorf("12-hour morning clock %d rows tall (key %q), 24-hour %d: want no marker", tallAM, keyAM, tall24)
	}
}

// litBox is the box around the lit pixels, its corners inclusive: Max is the last lit
// column and row, not one past them.
func litBox(frame []byte) image.Rectangle {
	box := image.Rectangle{Min: image.Pt(oled.Width, oled.Height), Max: image.Pt(-1, -1)}

	for i, v := range frame {
		if v != 0 {
			x, y := i%oled.Width, i/oled.Width
			box.Min.X, box.Max.X = min(box.Min.X, x), max(box.Max.X, x)
			box.Min.Y, box.Max.Y = min(box.Min.Y, y), max(box.Max.Y, y)
		}
	}

	return box
}

func abs(v int) int { return max(v, -v) }
