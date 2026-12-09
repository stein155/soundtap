// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package screen

import (
	"bytes"
	"image"
	"strconv"
	"testing"
)

// number must read the metrics exactly as strconv does, or text moves by a pixel.
func TestNumberMatchesStrconv(t *testing.T) {
	t.Parallel()

	for _, s := range []string{"0", "-3", "17", "4.5625", "-0.1234", "7.0003", "1000", "12.9999"} {
		want, _ := strconv.ParseFloat(s, 64)
		if got := number([]byte(s)); got != want {
			t.Errorf("number(%q) = %v, want %v", s, got, want)
		}
	}

	if hex([]byte("1f60a")) != 0x1f60a {
		t.Error("hex")
	}
}

// The kerning table must give each pair its adjustment, negative ones included, and 0 to a
// pair without one.
func TestKernTable(t *testing.T) {
	t.Parallel()

	faces := map[string]face{}
	parseMetrics([]byte("w F.ttf 400 1000\nk 56 41 -80\nk 41 56 -140\nk 20 41 5\nf x 1 F.ttf 400 10\n"), faces)

	kern := faces["x"].kern
	for _, pair := range []struct {
		a, b rune
		want int
	}{
		{'A', 'V', -140},
		{'V', 'A', -80},
		{' ', 'A', 5},
		{'A', ' ', 0},
		{'A', 'A', 0},
		{'ก', 'A', 0},
		{'A', 'ก', 0},
		{-1, 'A', 0},
	} {
		if got := kern.adjust(pair.a, pair.b); got != pair.want {
			t.Errorf("adjust(%q, %q) = %d, want %d", pair.a, pair.b, got, pair.want)
		}
	}

	parseMetrics([]byte("w G.ttf 400 1000\nf y 1 G.ttf 400 10\n"), faces)

	if got := faces["y"].kern.adjust('A', 'V'); got != 0 {
		t.Errorf("a font without kerning: adjust = %d, want 0", got)
	}
}

// packAtlas keeps two pixels a byte at the panel's 16 levels, rounded (8 is level 0, 9 is
// level 1), each row starting on a byte of its own.
func TestPackAtlas(t *testing.T) {
	t.Parallel()

	gray := image.NewGray(image.Rect(0, 0, 3, 2))
	copy(gray.Pix, []byte{0, 136, 255, 8, 9, 26})

	pix, stride := packAtlas(gray)
	if want := []byte{0x08, 0xf0, 0x01, 0x20}; stride != 2 || !bytes.Equal(pix, want) {
		t.Errorf("packAtlas = %x, stride %d; want %x, stride 2", pix, stride, want)
	}
}
