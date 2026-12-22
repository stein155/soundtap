// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package panel

import (
	"context"
	"log/slog"
	"strconv"
	"time"
	_ "time/tzdata" // the rootfs ships no zoneinfo

	"github.com/stein155/soundtap/app/internal/clocksync"
	"github.com/stein155/soundtap/app/internal/display"
	"github.com/stein155/soundtap/app/internal/settings"
	"github.com/stein155/soundtap/app/oled/screen"
)

// clockScreenTick is how often the standby screen looks at the clock: often enough to
// catch the minute rollover promptly.
const clockScreenTick = time.Second

// noon is the hour from which a 12-hour clock is marked PM.
const noon = 12

// RunClockScreen drives the ST20 standby screen: the time alone, shown while the speaker is
// in standby (the display manager only paints standby content in standby). No-op without
// the panel.
//
// It re-registers the screen only when the rendered content actually changes — once a
// minute — so the frame stays byte-stable between updates. That is what
// keeps the old flicker (frame churning every tick) away: soundtapd is the sole writer to
// /dev/fb0, so an unchanging frame simply never flickers.
//
// cfg is read every tick rather than captured, so a settings change lands on the panel
// without a restart. With the clock switched off, or no timezone known, the standby screen
// is dropped entirely, restoring the framebuffer that existed before SoundTap drew on it.
func RunClockScreen(ctx context.Context, disp *display.Manager, cfg func() settings.Display, log *slog.Logger) {
	clockScreenEvery(ctx, disp, cfg, clocksync.Synced, log, clockScreenTick)
}

// clockScreenEvery is RunClockScreen looking at the clock every period, with synced
// telling whether NTP has set the clock this boot (clocksync.Synced).
func clockScreenEvery(
	ctx context.Context, disp *display.Manager, cfg func() settings.Display, synced func() bool,
	log *slog.Logger, period time.Duration,
) {
	if !disp.Available() {
		return
	}

	log.Info("oled standby screen up")

	tick := time.NewTicker(period)
	defer tick.Stop()

	var lastCfg settings.Display

	last := ""
	// Whether a standby frame is registered. Kept apart from last, which a settings
	// change resets to force a repaint: turning the clock off is such a change, and the
	// frame it left was never cleared.
	shown := false
	// The zone is loaded on a settings change only: LoadLocation parses the embedded
	// zoneinfo, and this loop ran it every second. "" is UTC, as clockZone has it.
	zone := time.UTC

	for {
		now := cfg()
		if now != lastCfg {
			zone = clockZone(now.Timezone)
			lastCfg = now
			last = "" // force a repaint in the new format
		}
		// Like stock, no clock before the first NTP sync: the one restored from flash can
		// be hours behind after a power cut.
		if !now.ClockOn() || !synced() {
			if shown {
				disp.ClearStandby()

				shown = false
			}

			last = ""
		} else {
			at := time.Now().In(zone)
			if draw, key := standbyFrame(at, now.Hour12); key != last {
				disp.SetStandby(display.Content{Frame: draw(), Fade: 0})

				last, shown = key, true
			}
		}

		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}

// walkStep is how long the standby clock stays put before it takes the next step of its walk:
// stock's, an interval of 5000 ms counted in whole ticks of 120 ms, 41 of them.
const walkStep = 4920 * time.Millisecond

// walkArea is how far the standby clock walks from its place, in pixels: dx from left to
// right, dy from top to bottom.
type walkArea struct{ left, right, top, bottom int }

// walkFor is the standby clock's walk for a 12-hour or a 24-hour clock: as far as the widest
// and tallest time of that clock (and its PM) can go without a lit pixel leaving stock's
// area, columns 3 to 124 and rows 7 to 99 (TestStandbyWalkStaysInStocksArea holds it there).
//
//nolint:mnd,revive // the bounds TestStandbyWalkStaysInStocksArea measures; hour12 is the owner's setting
func walkFor(hour12 bool) walkArea {
	if hour12 {
		return walkArea{left: -22, right: 23, top: -26, bottom: 32}
	}

	return walkArea{left: -19, right: 18, top: -26, bottom: 46}
}

// at is where the clock stands at the step-th step of its walk. As stock's
// (CWalkingClockItem in BoseApp), it moves one pixel in x and one in y each step and turns
// back on the axis that reaches an edge; at the bottom it stays a step, as stock's does.
func (area walkArea) at(step int) (int, int) {
	width, height := area.right-area.left, area.bottom-area.top

	return area.left + bounce(step, width+width), area.top + bounce(step, height+height+1)
}

// bounce is step folded into a round trip of period steps: up from 0, then back down. An odd
// period stays two steps at the top.
func bounce(step, period int) int {
	if period == 0 {
		return 0
	}

	step = (step%period + period) % period

	return min(step, period-step)
}

// standbyFrame is the standby clock: the time alone, so as few pixels as possible stay lit on
// the OLED, at full white in a thin face, as bright as stock's
// (docs/hardware/st20/standby-clock.md). A 12-hour clock puts PM on the line under it.
//
// Against burn-in it walks the panel as stock's does, one pixel diagonally every walkStep
// over the whole of its walkFor area. Its place follows from the time alone: a restart or a
// repaint lands on the same pixel. It returns the frame as a func, so the caller draws it
// only when key changed.
//
//nolint:revive // flag-parameter: hour12 is the owner's clock setting, passed through as data
func standbyFrame(now time.Time, hour12 bool) (func() []byte, string) {
	clock := clockText(now, hour12)

	// Stock marks the afternoon alone (it has a PM bitmap and none for AM). An AM that is
	// lit all morning where PM is lit all afternoon would keep their shared M lit all day.
	marker := ""
	if hour12 && now.Hour() >= noon {
		marker = "PM"
	}

	dx, dy := walkFor(hour12).at(int(now.UnixMilli() / walkStep.Milliseconds()))
	key := clock + "|" + marker + "|" + strconv.Itoa(dx) + "," + strconv.Itoa(dy)

	return func() []byte { return screen.Standby(clock, marker, dx, dy).Pix(fullLevel) }, key
}

// clockZone resolves the town's IANA zone; SetDisplay already refused unknown names.
func clockZone(name string) *time.Location {
	loc, err := time.LoadLocation(name)
	if err != nil {
		return time.UTC
	}

	return loc
}
