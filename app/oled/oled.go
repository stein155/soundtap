// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

// Package oled draws to the SoundTouch front-panel OLED.
//
// The display is a 128x100 8-bit grayscale panel exposed through /dev/fb0 on
// stock kernels or spidev on ST20 mainline. The package provides a Framebuffer that
// preserves the previous known frame while drawing; the screens are in oled/screen.
package oled

import (
	"fmt"
	"math"
	"os"
	"sync"
)

// Panel dimensions of the SoundTouch 20 OLED.
const (
	Width  = 128
	Height = 100
)

// framePerm is the mode a framebuffer path gets when a frame write creates it.
const framePerm = 0o600

// frameSizeError is a frame of the wrong size handed to Draw.
type frameSizeError struct{ got int }

func (e frameSizeError) Error() string {
	return fmt.Sprintf("oled: frame is %d bytes, want %d", e.got, Width*Height)
}

// Framebuffer writes frames to the panel and can restore what was on it.
// The first Draw snapshots the current contents; Restore puts them back.
// Safe for concurrent use.
type Framebuffer struct {
	path string

	mu      sync.Mutex
	backup  []byte
	drawing bool
	spi     *spiOLED
	// timing outlives a reopen of the panel: a fallback to the slow line settling lasts for
	// the run.
	timing    lineTiming
	retryOpen bool
}

// NewFramebuffer targets /dev/fb0 or spidev:/dev/spidev1.0. SPI is not opened
// until the first Draw.
func NewFramebuffer(path string) *Framebuffer {
	return &Framebuffer{
		path: path,
	}
}

// Available reports whether path is a readable framebuffer with the panel's
// exact size. Only the SoundTouch 20 exposes a 128x100 grayscale panel this
// way; on other models (or off-speaker) this returns false and callers must
// skip drawing entirely.
func Available(path string) bool {
	if spiPath, ok := parseSPIPath(path); ok {
		_, err := os.Stat(spiPath)

		return err == nil
	}

	b, err := os.ReadFile(path)

	return err == nil && len(b) == Width*Height
}

// Draw writes a full frame (Width*Height bytes) to the panel, snapshotting
// the previous contents on the first call since the last Restore.
func (f *Framebuffer) Draw(pix []byte) error { return f.DrawFaded(pix, 0) }

// contrastFor is the panel contrast that shows a frame faded by fade, 0 (full brightness)
// to 1 (dark).
func (kind panelKind) contrastFor(fade float64) int {
	return int(math.Round(float64(kind.fullContrast()) * (1 - math.Max(0, math.Min(1, fade)))))
}

// fadeFrame is pix as a framebuffer without a contrast command shows it faded by fade.
func fadeFrame(pix []byte, fade float64) []byte {
	if fade <= 0 {
		return pix
	}

	keep := 1 - math.Min(1, fade)
	out := make([]byte, len(pix))

	for i, v := range pix {
		out[i] = byte(math.Round(float64(v) * keep))
	}

	return out
}

// DrawFaded is Draw with the whole panel faded by fade, 0 (full brightness) to 1 (dark).
// On spidev the fade is the panel's contrast, one command, and only the pixels that
// changed since the last frame are sent: a fade costs no redraw.
func (f *Framebuffer) DrawFaded(pix []byte, fade float64) error {
	if len(pix) != Width*Height {
		return frameSizeError{got: len(pix)}
	}

	f.mu.Lock()
	defer f.mu.Unlock()

	if spiPath, ok := parseSPIPath(f.path); ok {
		if f.spi == nil {
			spi, err := openSPIOLED(spiPath, f.path, &f.timing, f.retryOpen)
			if err != nil {
				f.retryOpen = true

				return err
			}

			f.spi = spi
		}

		if !f.drawing && len(f.spi.latest) == Width*Height {
			f.backup = append([]byte(nil), f.spi.latest...)
		}

		f.drawing = true

		return f.spi.draw(pix, f.spi.kind.contrastFor(fade))
	}

	pix = fadeFrame(pix, fade)

	if !f.drawing {
		shown, err := os.ReadFile(f.path)
		if err == nil && len(shown) == Width*Height {
			f.backup = append([]byte(nil), shown...)
		}

		f.drawing = true
	}

	err := os.WriteFile(f.path, pix, framePerm)
	if err != nil {
		return fmt.Errorf("oled: draw: %w", err)
	}

	return nil
}

// Resend makes the next draw send the whole frame, contrast and the display-on command again, as if
// the panel had just been opened: a controller that lost its RAM or display-on to a glitch
// is healed by the next draw even though the pixels did not change.
func (f *Framebuffer) Resend() {
	f.mu.Lock()
	defer f.mu.Unlock()

	if f.spi != nil {
		// Keep the last known contrast so a dimmer frame can lower it
		// before the transfer. Failed draws already marked it unknown.
		f.spi.latest, f.spi.on, f.spi.resend = f.spi.latest[:0], false, true
	}
}

// Restore writes the snapshot taken by the first Draw back to the panel.
// A no-op when nothing was drawn since the last Restore.
func (f *Framebuffer) Restore() error {
	f.mu.Lock()
	defer f.mu.Unlock()

	saved := f.backup
	wasDrawing := f.drawing
	f.drawing = false

	f.backup = nil
	if wasDrawing && len(saved) == Width*Height {
		if f.spi != nil {
			return f.spi.draw(saved, f.spi.kind.fullContrast())
		}

		err := os.WriteFile(f.path, saved, framePerm)
		if err != nil {
			return fmt.Errorf("oled: restore: %w", err)
		}
	}

	return nil
}
