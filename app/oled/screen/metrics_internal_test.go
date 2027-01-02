// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package screen

import (
	"math"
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

// nibbleAt reads the left pixel of a byte from its high nibble, each row starting on a byte of
// its own, as atlas.py packs them.
func TestNibbleAt(t *testing.T) {
	t.Parallel()

	pix := "\x08\xf0\x01\x20" // rows of 3 pixels, 2 bytes: 0 8 15, 0 1 2
	want := [2][3]uint8{{0, 8, 15}, {0, 1, 2}}

	for y, row := range want {
		for x, level := range row {
			if got := nibbleAt(pix, 2, x, y); got != level {
				t.Errorf("nibbleAt(%d, %d) = %d, want %d", x, y, got, level)
			}
		}
	}
}

// The embedded atlas is whole rows of atlasWidth pixels, and its glyphs lie inside it.
func TestAtlasHoldsGlyphs(t *testing.T) {
	t.Parallel()

	LoadFonts()

	rows := len(atlasPix) / atlasStride
	if len(atlasPix)%atlasStride != 0 {
		t.Fatalf("atlas is %d bytes, not whole rows of %d", len(atlasPix), atlasStride)
	}

	for name, fontFace := range fontAtlas.faces {
		if want := fontFace.phases * (len(fontFace.glyphs) + len(fontFace.thai)); len(fontFace.forms) != want {
			t.Errorf("%s: %d glyphs, want %d phases of %d runes and %d Thai forms",
				name, len(fontFace.forms), fontFace.phases, len(fontFace.glyphs), len(fontFace.thai))
		}

		for i, packed := range fontFace.forms {
			g := packed.glyph()
			if g.x < 0 || g.y < 0 || g.x+g.w > atlasWidth || g.y+g.h > rows {
				t.Fatalf("%s glyph %d at %d,%d %dx%d is outside the %dx%d atlas",
					name, i, g.x, g.y, g.w, g.h, atlasWidth, rows)
			}
		}
	}
}

// coord reads whole pixels an int16 holds and refuses the rest: a glyph past them would be
// drawn from the wrong place in the atlas.
func TestCoord(t *testing.T) {
	t.Parallel()

	for _, s := range []string{"0", "-11", "8485", "32767"} {
		want, _ := strconv.Atoi(s)
		if got := coord([]byte(s)); int(got) != want {
			t.Errorf("coord(%q) = %d, want %d", s, got, want)
		}
	}

	for _, bad := range []string{"32768", "-32769", "1.5"} {
		func() {
			defer func() {
				if recover() == nil {
					t.Errorf("coord(%q) did not panic", bad)
				}
			}()

			coord([]byte(bad))
		}()
	}
}

// Every screen's cached shapes fit the stroke cache twice over, so drawing a screen again
// finds them all, and an animation that adds a shape a frame never holds more than its bound.
//
//nolint:paralleltest // reads the process-wide stroke cache, which parallel tests fill
func TestStrokeCacheHoldsEveryScreen(t *testing.T) {
	reset := func() {
		strokes.Lock()
		strokes.m, strokes.pixels = nil, 0
		strokes.Unlock()
	}
	held := func() (int, int) {
		strokes.Lock()
		defer strokes.Unlock()

		return len(strokes.m), strokes.pixels
	}

	for name, draw := range goldenScreens() {
		reset()
		draw()

		shapes, pixels := held()
		if pixels > maxCachedPixels/2 {
			t.Errorf("%s: %d cached pixels, more than half of %d", name, pixels, maxCachedPixels)
		}

		draw()

		if again, _ := held(); again != shapes {
			t.Errorf("%s: drawn again, the cache went from %d shapes to %d", name, shapes, again)
		}
	}

	reset()

	for step := range 400 {
		Boot(float64(step) / 400)

		if _, pixels := held(); pixels > maxCachedPixels {
			t.Fatalf("boot bar at %d/400: the cache holds %d pixels, past %d", step, pixels, maxCachedPixels)
		}
	}
}

// A face keeps a rune's phases one after another; an atlas that writes them otherwise is
// refused rather than drawn from the wrong glyphs.
func TestParseMetricsPhases(t *testing.T) {
	t.Parallel()

	faces := map[string]face{}
	parseMetrics([]byte("f x 2 F.ttf 400 10\ng 41 0 1 2 3 4 0 4 5\ng 41 1 9 2 3 4 0 4 5\ng 42 0 5 6 1 1 0 1 2\n"+
		"g 42 1 7 6 1 1 0 1 2\n"), faces)

	parsed := faces["x"]
	if got := parsed.glyphFor('A', 1); got.x != 9 || got.adv != 5 {
		t.Errorf("A phase 1 = %+v, want x 9 advance 5", got)
	}

	if got := parsed.glyphFor('B', 0); got.x != 5 || len(parsed.forms) != 4 || cap(parsed.forms) != 4 {
		t.Errorf("B phase 0 = %+v with %d forms (cap %d), want x 5 of 4", got, len(parsed.forms), cap(parsed.forms))
	}

	for _, broken := range []string{
		"g 41 1 1 2 3 4 0 4 5\n", // a rune that starts past phase 0
		"g 41 0 1 2 3 4 0 4 5\ng 42 0 1 2 3 4 0 4 5\ng 41 1 1 2 3 4 0 4 5\n", // a rune's phases apart
		"g 41 0 1 2 3 4 0 4 5\ng 42 0 1 2 3 4 0 4 5\ng 42 1 1 2 3 4 0 4 5\n", // a rune without its last phase
		"g 41 0 1 2 3 4 0 4 5\ng 41 1 1 2 3 4 0 4 5\ng 42 0 1 2 3 4 0 4 5\n", // the face's last rune short
	} {
		func() {
			defer func() {
				if recover() == nil {
					t.Errorf("an atlas with broken phases was read: %q", broken)
				}
			}()

			parseMetrics([]byte("f y 2 F.ttf 400 10\n"+broken), map[string]face{})
		}()
	}
}

// Pix rounds every luminance and every dimmed level as math.Round does.
func TestPixRoundsAsMathRound(t *testing.T) {
	t.Parallel()

	var frame Frame

	for idx := range frame.lum {
		frame.lum[idx] = float64(idx%2551) / 10 // 0 to 255 in steps of a tenth
	}

	frame.lum[0] = fullScale

	for dim := range maxLevel + 1 {
		got := frame.Pix(dim)

		for idx, lum := range &frame.lum {
			grey := int(math.Round(lum / fullScale * maxLevel))
			if dim < maxLevel {
				grey = int(math.Round(float64(grey*dim) / maxLevel))
			}

			if want := byte(grey * levelStep); got[idx] != want {
				t.Fatalf("dim %d, luminance %v: %d, want %d", dim, lum, got[idx], want)
			}
		}
	}
}
