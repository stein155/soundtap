// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

// Package screen draws the SoundTouch 20 panel screens of the project's design
// (app/oled/design/design-screens.js) the way a browser canvas does: anti-aliased shapes and
// text composited on a black 128x100 surface, then rounded to the panel's 16 grey levels.
// Tests hold every screen to Chromium's rendering of the design.
package screen

import (
	"bytes"
	"compress/gzip"
	_ "embed"
	"fmt"
	"io"
	"math"
	"slices"
	"strconv"
	"sync"
)

// The panel's size in pixels.
const (
	frameWidth  = 128
	frameHeight = 100
)

const (
	// maxLevel is the panel's brightest grey level: it shows 16, 0 to 15.
	maxLevel = 15
	// halfLevel rounds a whole number divided by maxLevel: maxLevel is odd, so no quotient
	// ends in a half.
	halfLevel = maxLevel / 2
	// levelStep is a grey level's byte on the panel: level*17, so 15 is 255.
	levelStep = 17
	// fullScale is a pixel's full light, and a glyph's full coverage in the atlas.
	fullScale = 255
	// half is a half: of a width, a side, or a pixel (its centre).
	half = 0.5
	// fullTurn is a whole circle in radians.
	fullTurn = 2 * math.Pi
)

// Frame is one screen being drawn: linear light, 0..255 per pixel.
type Frame struct {
	lum [frameWidth * frameHeight]float64
}

// newFrame is a black frame.
func newFrame() *Frame {
	return &Frame{}
}

// Rect is fillRect.
func (f *Frame) Rect(x, y, w, h float64, grey int) {
	inside := func(px, py float64) bool { return px >= x && px < x+w && py >= y && py < y+h }
	f.fill(box{minX: x, minY: y, maxX: x + w, maxY: y + h}, grey, convex(inside), inside)
}

// RRect is roundRect + fill.
func (f *Frame) RRect(left, top, width, height, radius float64, grey int) {
	radius = math.Min(radius, math.Min(width, height)*half)
	inside := func(sampleX, sampleY float64) bool {
		if sampleX < left || sampleX >= left+width || sampleY < top || sampleY >= top+height {
			return false
		}

		nearX := math.Max(left+radius, math.Min(sampleX, left+width-radius))
		nearY := math.Max(top+radius, math.Min(sampleY, top+height-radius))

		return (sampleX-nearX)*(sampleX-nearX)+(sampleY-nearY)*(sampleY-nearY) <= radius*radius
	}
	area := box{minX: left, minY: top, maxX: left + width, maxY: top + height}
	f.fillCached(fmt.Sprint("R", left, top, width, height, radius), area, grey, convex(inside), inside)
}

// Pt is a point in panel pixels.
type Pt struct{ X, Y float64 }

// Poly fills a closed polygon (non-zero rule; the design's are simple).
func (f *Frame) Poly(pts []Pt, grey int) {
	f.fillCached(fmt.Sprint("P", pts), bounds(pts, 0), grey, nil, func(sampleX, sampleY float64) bool {
		odd := false

		for cur, prev := 0, len(pts)-1; cur < len(pts); prev, cur = cur, cur+1 {
			from, to := pts[cur], pts[prev]
			if (from.Y > sampleY) != (to.Y > sampleY) &&
				sampleX < (to.X-from.X)*(sampleY-from.Y)/(to.Y-from.Y)+from.X {
				odd = !odd
			}
		}

		return odd
	})
}

// Cap is how Line ends a stroke.
type Cap int

// Line caps, as canvas lineCap.
const (
	ButtCap  Cap = iota // cut square at the end points
	RoundCap            // a half circle past each end point
)

// Line strokes an open polyline with the given caps; joins are always round, which is what
// the design's two multi-segment strokes ask for.
func (f *Frame) Line(pts []Pt, width float64, caps Cap, grey int) {
	halfWidth := width * half
	round := caps == RoundCap
	dist := func(sampleX, sampleY float64) float64 {
		nearest := math.Inf(1)

		for seg := 1; seg < len(pts); seg++ {
			from, to := pts[seg-1], pts[seg]
			stepX, stepY := to.X-from.X, to.Y-from.Y
			along := math.Max(0, math.Min(1, ((sampleX-from.X)*stepX+(sampleY-from.Y)*stepY)/(stepX*stepX+stepY*stepY)))
			nearest = math.Min(nearest, math.Hypot(sampleX-(from.X+along*stepX), sampleY-(from.Y+along*stepY)))
		}

		return nearest
	}
	inside := func(sampleX, sampleY float64) bool {
		for seg := 1; seg < len(pts); seg++ {
			from, to := pts[seg-1], pts[seg]
			stepX, stepY := to.X-from.X, to.Y-from.Y
			along := ((sampleX-from.X)*stepX + (sampleY-from.Y)*stepY) / (stepX*stepX + stepY*stepY)

			capped := (seg == 1 && along < 0) || (seg == len(pts)-1 && along > 1)
			if capped && !round {
				continue
			}

			along = math.Max(0, math.Min(1, along))

			offX, offY := sampleX-(from.X+along*stepX), sampleY-(from.Y+along*stepY)
			if offX*offX+offY*offY <= halfWidth*halfWidth {
				return true
			}
		}

		return false
	}
	key := fmt.Sprint("L", pts, width, round)
	f.fillCached(key, bounds(pts, halfWidth+1), grey, byDistance(dist, halfWidth, round), inside)
}

// Arc strokes a circle arc from start to end radians (clockwise, as canvas) with the
// given caps.
func (f *Frame) Arc(centreX, centreY, radius, start, end, width float64, caps Cap, grey int) {
	halfWidth := width * half
	full := end-start >= fullTurn
	round := caps == RoundCap && !full
	capAt := func(angle float64) Pt {
		return Pt{centreX + radius*math.Cos(angle), centreY + radius*math.Sin(angle)}
	}
	ends := [2]Pt{capAt(start), capAt(end)}
	nearCap := func(sampleX, sampleY float64) float64 {
		return math.Min(math.Hypot(sampleX-ends[0].X, sampleY-ends[0].Y),
			math.Hypot(sampleX-ends[1].X, sampleY-ends[1].Y))
	}
	ring := func(sampleX, sampleY float64) float64 {
		d := math.Abs(math.Hypot(sampleX-centreX, sampleY-centreY) - radius)
		if round {
			d = math.Min(d, nearCap(sampleX, sampleY))
		}

		return d
	}
	inside := func(sampleX, sampleY float64) bool {
		if round && nearCap(sampleX, sampleY) <= halfWidth {
			return true
		}

		distSq := (sampleX-centreX)*(sampleX-centreX) + (sampleY-centreY)*(sampleY-centreY)
		if distSq > (radius+halfWidth)*(radius+halfWidth) ||
			(radius > halfWidth && distSq < (radius-halfWidth)*(radius-halfWidth)) {
			return false
		}

		if full {
			return true
		}

		angle := math.Atan2(sampleY-centreY, sampleX-centreX)
		for angle < start {
			angle += fullTurn
		}

		return angle <= end
	}
	area := box{
		minX: centreX - radius - halfWidth,
		minY: centreY - radius - halfWidth,
		maxX: centreX + radius + halfWidth + 1,
		maxY: centreY + radius + halfWidth + 1,
	}
	key := fmt.Sprint("A", centreX, centreY, radius, start, end, width, round)
	f.fillCached(key, area, grey, byDistance(ring, halfWidth, full), inside)
}

// Disk fills a circle: arc(x, y, r, 0, 2π) + fill.
func (f *Frame) Disk(centreX, centreY, radius float64, grey int) {
	inside := func(sampleX, sampleY float64) bool {
		return (sampleX-centreX)*(sampleX-centreX)+(sampleY-centreY)*(sampleY-centreY) <= radius*radius
	}
	area := box{minX: centreX - radius, minY: centreY - radius, maxX: centreX + radius + 1, maxY: centreY + radius + 1}
	f.fillCached(fmt.Sprint("D", centreX, centreY, radius), area, grey, convex(inside), inside)
}

// StrokeRect is strokeRect: the rectangle's outline, width wide and centred on its edges,
// with round joins (as the icons draw it) or square ones (canvas's default miter).
//
//nolint:revive // flag-parameter: round is the stroke's join, part of what is drawn
func (f *Frame) StrokeRect(left, top, width, height, lineWidth float64, round bool, grey int) {
	halfWidth := lineWidth * half
	edge := func(sampleX, sampleY float64) float64 {
		outX := math.Max(math.Max(left-sampleX, sampleX-(left+width)), 0)
		outY := math.Max(math.Max(top-sampleY, sampleY-(top+height)), 0)

		if outX > 0 || outY > 0 {
			if !round {
				return math.Max(outX, outY)
			}

			return math.Hypot(outX, outY)
		}

		return math.Min(math.Min(sampleX-left, left+width-sampleX), math.Min(sampleY-top, top+height-sampleY))
	}
	inside := func(sampleX, sampleY float64) bool { return edge(sampleX, sampleY) <= halfWidth }
	area := strokeBox(left, top, width, height, halfWidth)
	f.fillCached(fmt.Sprint("S", left, top, width, height, lineWidth, round), area, grey, nil, inside)
}

// rounded is a rounded rectangle.
type rounded struct{ left, top, width, height, radius float64 }

// holds says the point is inside the rounded rectangle.
func (r rounded) holds(sampleX, sampleY float64) bool {
	if sampleX < r.left || sampleX >= r.left+r.width || sampleY < r.top || sampleY >= r.top+r.height {
		return false
	}

	radius := math.Max(r.radius, 0)
	nearX := math.Max(r.left+radius, math.Min(sampleX, r.left+r.width-radius))
	nearY := math.Max(r.top+radius, math.Min(sampleY, r.top+r.height-radius))

	return (sampleX-nearX)*(sampleX-nearX)+(sampleY-nearY)*(sampleY-nearY) <= radius*radius
}

// strokeBox is the area a rectangle's outline halfWidth either side of its edges covers.
func strokeBox(left, top, width, height, halfWidth float64) box {
	return box{
		minX: left - halfWidth, minY: top - halfWidth,
		maxX: left + width + halfWidth + 1, maxY: top + height + halfWidth + 1,
	}
}

// StrokeRRect is roundRect + stroke: the band between the rounded rectangle grown and shrunk
// by half the line width.
func (f *Frame) StrokeRRect(left, top, width, height, radius, lineWidth float64, grey int) {
	halfWidth := lineWidth * half
	radius = math.Min(radius, math.Min(width, height)*half)
	outer := rounded{left - halfWidth, top - halfWidth, width + lineWidth, height + lineWidth, radius + halfWidth}
	inner := rounded{left + halfWidth, top + halfWidth, width - lineWidth, height - lineWidth, radius - halfWidth}
	inside := func(sampleX, sampleY float64) bool {
		return outer.holds(sampleX, sampleY) && !inner.holds(sampleX, sampleY)
	}
	area := strokeBox(left, top, width, height, halfWidth)
	f.fillCached(fmt.Sprint("O", left, top, width, height, radius, lineWidth), area, grey, nil, inside)
}

// Pix is the frame as the panel shows it: 16 levels, each written as level*17. dim is
// the brightest level allowed (15 for none); every level is scaled down to it.
//
// It rounds as math.Round does, without it: a luminance is never negative, so adding a half
// and truncating through int32 is the same, and 32-bit ARM does that in one instruction where
// math.Round is a call. A level scaled to dim is a whole number over 15, which never ends in
// exactly a half, so integer division rounds it. math.Round here was 3 % of soundtapd's
// processor on an ST20 leading a group (2027-01-02).
func (f *Frame) Pix(dim int) []byte {
	out := make([]byte, frameWidth*frameHeight)

	for idx, lum := range &f.lum {
		grey := int(int32(lum/fullScale*maxLevel + half))
		if dim < maxLevel {
			grey = (grey*dim + halfLevel) / maxLevel
		}

		out[idx] = byte(grey * levelStep) //nolint:gosec // grey is a grey level, 0..15
	}

	return out
}

// paint composites colour level grey over the pixel at the given coverage, as canvas
// source-over does.
func (f *Frame) paint(pixX, pixY, grey int, cover float64) {
	if pixX < 0 || pixY < 0 || pixX >= frameWidth || pixY >= frameHeight || cover <= 0 {
		return
	}

	if cover > 1 {
		cover = 1
	}

	pixel := &f.lum[pixY*frameWidth+pixX]
	*pixel = *pixel*(1-cover) + level(grey)*cover
}

// fill paints every pixel in the box whose samples fall inside the shape. class, when
// not nil, settles a pixel from its centre before sampling it 64 times: the ST20's CPU
// took ~100 ms a frame sampling every pixel of a bar or an icon.
func (f *Frame) fill(area box, grey int, class func(cx, cy float64) int, inside func(x, y float64) bool) {
	f.fillMask(coverage(area, class, inside), grey)
}

func (f *Frame) fillMask(mask []covered, grey int) {
	for _, c := range mask {
		f.paint(int(c.x), int(c.y), grey, float64(c.samples)*sampleWeight)
	}
}

// fillCached is fill for a shape that key names completely.
func (f *Frame) fillCached(
	key string, area box, grey int, class func(cx, cy float64) int, inside func(x, y float64) bool,
) {
	strokes.Lock()
	mask, ok := strokes.m[key]
	strokes.Unlock()

	if !ok {
		mask = coverage(area, class, inside)

		strokes.Lock()
		if strokes.m == nil || len(strokes.m) >= maxCachedShapes || strokes.pixels+len(mask) > maxCachedPixels {
			strokes.m, strokes.pixels = map[string][]covered{}, 0
		}

		strokes.m[key] = mask
		strokes.pixels += len(mask)
		strokes.Unlock()
	}

	f.fillMask(mask, grey)
}

func level(grey int) float64 { return float64(grey * levelStep) }

// superSamples is the supersampling grid per axis for shapes.
const superSamples = 8

// sampleWeight is one sample's share of a pixel: a power of two, so multiplying by it is
// exactly dividing by superSamples², without a division per pixel.
const sampleWeight = 1.0 / (superSamples * superSamples)

// Pixel classes for fill's quick test: wholly outside, sampled, wholly inside.
const (
	pxOut = iota - 1
	pxSample
	pxIn
)

// sampleInset is how far a pixel's outermost sample lies from its centre along each axis.
const sampleInset = half - half/superSamples

// sampleReach is how far a pixel's outermost sample lies from its centre.
const sampleReach = math.Sqrt2 * sampleInset

// box is the area a shape is drawn in, in panel pixels.
type box struct{ minX, minY, maxX, maxY float64 }

// covered is one pixel of a shape and how many of its superSamples² samples the shape
// covers. 6 bytes, not the 16 of two ints and a float64: the stroke cache holds thousands.
type covered struct {
	x, y    int16 // inside the frame: coverage clips to it
	samples uint8
}

// maxCachedShapes bounds the stroke cache's shapes: progress bars add one shape per width.
const maxCachedShapes = 256

// maxCachedPixels bounds the pixels the stroke cache holds, about 100 KB. An animation adds
// a shape a frame that no other screen draws (the boot bar filling, the mark drawing
// itself): a power-on left 158 shapes, 0.6 MB, on the heap for good. A screen's own
// shapes take a few thousand at most (TestStrokeCacheHoldsEveryScreen).
const maxCachedPixels = 16384

// strokes keeps the coverage of the icons' strokes and rounded bars: the same few shapes
// on every screen, and the slowest thing the ST20 draws (a Bluetooth logo took ~80 ms).
//
//nolint:gochecknoglobals // one process-wide cache shared by every frame, guarded by its mutex
var strokes struct {
	sync.Mutex

	m      map[string][]covered
	pixels int // the covered pixels m holds
}

// samples counts the pixel's samples inside the shape, of superSamples squared.
func samples(pixX, pixY int, inside func(x, y float64) bool) int {
	count := 0

	for subY := range superSamples {
		for subX := range superSamples {
			sampleX := float64(pixX) + (float64(subX)+half)/superSamples
			if inside(sampleX, float64(pixY)+(float64(subY)+half)/superSamples) {
				count++
			}
		}
	}

	return count
}

// coverage is the pixels of the frame inside area that the shape covers; paint draws none
// outside the frame.
func coverage(area box, class func(cx, cy float64) int, inside func(x, y float64) bool) []covered {
	var mask []covered

	minX, maxX := max(int(math.Floor(area.minX)), 0), min(int(math.Ceil(area.maxX)), frameWidth)
	minY, maxY := max(int(math.Floor(area.minY)), 0), min(int(math.Ceil(area.maxY)), frameHeight)

	for pixY := minY; pixY < maxY; pixY++ {
		for pixX := minX; pixX < maxX; pixX++ {
			pixel := covered{x: int16(pixX), y: int16(pixY)} //nolint:gosec // inside the 128x100 frame
			if class != nil {
				kind := class(float64(pixX)+half, float64(pixY)+half)
				if kind == pxOut {
					continue
				}

				if kind == pxIn {
					pixel.samples = superSamples * superSamples
					mask = append(mask, pixel)

					continue
				}
			}

			if count := samples(pixX, pixY, inside); count > 0 {
				pixel.samples = uint8(count) //nolint:gosec // at most superSamples², 64
				mask = append(mask, pixel)
			}
		}
	}

	return mask
}

// convex settles a pixel of a convex shape: one whose corner samples are all inside is
// wholly inside.
func convex(inside func(x, y float64) bool) func(cx, cy float64) int {
	return func(cx, cy float64) int {
		if inside(cx-sampleInset, cy-sampleInset) && inside(cx+sampleInset, cy-sampleInset) &&
			inside(cx-sampleInset, cy+sampleInset) && inside(cx+sampleInset, cy+sampleInset) {
			return pxIn
		}

		return pxSample
	}
}

// byDistance settles a pixel by its centre's distance dist to a stroke's middle: further
// than half the width plus a pixel's reach, no sample can be inside; nearer than half the
// width less that reach (only when solid, i.e. no cut caps or arc ends), all are.
func byDistance(dist func(cx, cy float64) float64, halfWidth float64, solid bool) func(cx, cy float64) int {
	return func(cx, cy float64) int {
		d := dist(cx, cy)
		switch {
		case d > halfWidth+sampleReach:
			return pxOut
		case solid && d < halfWidth-sampleReach:
			return pxIn
		default:
			return pxSample
		}
	}
}

func bounds(pts []Pt, pad float64) box {
	minX, minY, maxX, maxY := math.Inf(1), math.Inf(1), math.Inf(-1), math.Inf(-1)
	for _, pt := range pts {
		minX, minY = math.Min(minX, pt.X), math.Min(minY, pt.Y)
		maxX, maxY = math.Max(maxX, pt.X), math.Max(maxY, pt.Y)
	}

	return box{minX: minX - pad, minY: minY - pad, maxX: maxX + pad + 1, maxY: maxY + pad + 1}
}

// --- text -----------------------------------------------------------------------------

// atlasPix is the glyph atlas, atlasWidth pixels wide, at the panel's 16 levels: two pixels
// a byte, the left one in the high nibble. It is read where it is embedded, so it takes no
// heap. Decoded from a PNG into the heap it took 4.2 MiB for good, about as much again of GC
// headroom at GOGC 100, a 30 MB heap peak while it loaded, and seconds of the ST20's CPU.
//
//go:embed assets/st20-atlas.4bit
var atlasPix string

//go:embed assets/st20-atlas.txt.gz
var atlasTxt []byte

// glyph is a glyph's place and size in the atlas and how it sits on the pen, in pixels.
type glyph struct {
	x, y, w, h, left, top int
	adv                   float64 // pixels
}

// atlasGlyph is a glyph as a face keeps it: 20 bytes on the speaker instead of 32, for the
// 51,000 the faces hold. Every place and size in the atlas fits an int16 (coord checks).
type atlasGlyph struct {
	x, y, w, h, left, top int16
	adv                   float64 // pixels
}

func (g atlasGlyph) glyph() glyph {
	return glyph{
		x: int(g.x), y: int(g.y), w: int(g.w), h: int(g.h), left: int(g.left), top: int(g.top), adv: g.adv,
	}
}

// face holds each glyph at phases sub-pixel offsets: glyph i of a rune is drawn i/phases
// of a pixel to the right. Nothing in it but kern holds a pointer, so the GC does not scan
// its 12,000 runes: as a map of slices they took most of a GC cycle's mark work on the ST20.
type face struct {
	phases int
	forms  []atlasGlyph   // every glyph of the face, the phases of each one after another
	glyphs map[rune]int32 // where a rune's phases start in forms
	kern   *kernTable     // pair adjustments in font units; nil for none
	scale  float64        // pixels per font unit
	// thai holds where the other forms of Thai marks start in forms, by {tall consonant,
	// upper vowel, mark} (see thaiForm); a mark without one here is drawn as glyphs has it.
	thai map[[3]rune]int32
}

// at is the glyph of phase at start in forms, as glyphs and thai give the start; the zero
// glyph for a phase the face does not have.
func (fc face) at(start int32, phase int) glyph {
	if phase < 0 || phase >= fc.phases {
		return glyph{}
	}

	return fc.forms[int(start)+phase].glyph()
}

// addForm appends the glyph of phase to forms under key in starts. atlas.py writes all of a
// rune's phases in order, one after another; anything else is a broken atlas, which at would
// read another rune's glyphs from.
func addForm[K comparable](fontFace *face, starts map[K]int32, key K, phase int, form atlasGlyph) {
	start, ok := starts[key]
	if !ok {
		wholeRunes(fontFace.forms, fontFace.phases)

		start = int32(len(fontFace.forms)) //nolint:gosec // a face holds tens of thousands of glyphs
		starts[key] = start
	}

	if phase >= fontFace.phases || int(start)+phase != len(fontFace.forms) {
		panic("st20 atlas: a glyph's phases are not in order")
	}

	fontFace.forms = append(fontFace.forms, form)
}

// wholeRunes panics unless every rune read so far into forms has all phases.
func wholeRunes(forms []atlasGlyph, phases int) {
	if len(forms)%phases != 0 {
		panic("st20 atlas: a glyph lacks some of its phases")
	}
}

// newFace is the face an f line names: f <name> <phases> <font file> <weight> <pixel size>,
// with its font's kerning and units per em as the w and k lines before it gave them.
func newFace(cols *[metricFields][]byte, kerns map[string]*fontKern, upems map[string]float64) *face {
	font := string(cols[3]) + string(cols[4])
	fontFace := &face{
		phases: max(1, int(number(cols[2]))),
		glyphs: map[rune]int32{},
		kern:   kerns[font].build(),
		thai:   map[[3]rune]int32{},
	}

	if u := upems[font]; u > 0 {
		fontFace.scale = number(cols[5]) / u
	}

	return fontFace
}

// kernTable is a font's kerning pairs: start[a] to start[a+1] is left rune a's run in pairs,
// each the right rune in bits 16-31 and the adjustment in font units as an int16 in bits 0-15,
// sorted. As a map the 81,000 pairs took 1.7 MiB of the heap; here they take 0.3, and a
// lookup searches only its left rune's run (75 pairs on average).
type kernTable struct {
	start []uint32
	pairs []uint32
}

const (
	nibbleBits    = 4                          // bits an atlas pixel takes
	pixelsPerByte = 2                          // atlas pixels a byte holds
	atlasWidth    = 1024                       // the atlas's width in pixels (atlas.py WIDTH)
	atlasStride   = atlasWidth / pixelsPerByte // bytes a row of atlasPix
)

const (
	kernRuneBits  = 16                  // bits a rune takes in a kerning pair
	kernMaxRune   = 1<<kernRuneBits - 1 // the highest rune a kerning pair can hold
	kernLeftShift = 2 * kernRuneBits    // where fontKern keeps the left rune
	kernValueMask = 0xffff              // the adjustment's bits in a pair
)

// adjust is the pair adjustment between left and right, in font units; 0 for a pair without
// one, and for every pair of a font without kerning (t nil).
func (t *kernTable) adjust(left, right rune) int {
	if t == nil || left < 0 || int(left) >= len(t.start)-1 || right < 0 || right > kernMaxRune {
		return 0 // no pair starts with a rune past the table's last (Thai, Greek)
	}

	run := t.pairs[t.start[left]:t.start[left+1]]
	key := uint32(right) << kernRuneBits

	i, _ := slices.BinarySearch(run, key)
	if i < len(run) && run[i]&^kernValueMask == key {
		return int(int16(uint16(run[i]))) //nolint:gosec // the low 16 bits are an int16 by construction
	}

	return 0
}

// fontKern collects a font's kerning lines as they are read, and builds its kernTable once
// for every face of the font. atlas.py writes a font's kerning before the faces of it.
type fontKern struct {
	raw   []uint64 // left<<32 | right<<16 | adjustment, in the order read
	table *kernTable
}

func (k *fontKern) add(a, b rune, units float64) {
	if a < 0 || a > kernMaxRune || b < 0 || b > kernMaxRune {
		panic("st20 atlas: a kerning pair past U+FFFF")
	}

	k.raw = append(k.raw, uint64(a)<<kernLeftShift|uint64(b)<<kernRuneBits|
		uint64(uint16(int16(units)))) //nolint:gosec // the int16's bits, as kernTable keeps them
}

// build is the font's kernTable, shared by its faces; nil for a font without kerning.
func (k *fontKern) build() *kernTable {
	if k == nil || (k.table == nil && len(k.raw) == 0) {
		return nil
	}

	if k.table == nil {
		slices.Sort(k.raw)

		last := k.raw[len(k.raw)-1] >> kernLeftShift
		table := &kernTable{
			start: make([]uint32, last+2), //nolint:mnd // a run's start for every left rune, and the last run's end
			pairs: make([]uint32, len(k.raw)),
		}

		for i, e := range k.raw {
			table.pairs[i] = uint32(e) //nolint:gosec // the right rune and adjustment, the low 32 bits
			table.start[e>>kernLeftShift+1]++
		}

		for a := 1; a < len(table.start); a++ {
			table.start[a] += table.start[a-1]
		}

		k.table, k.raw = table, nil
	}

	return k.table
}

// fontAtlas is the atlas's faces, read from the embedded metrics on first use.
//
//nolint:gochecknoglobals // the embedded metrics, read once and shared by every frame
var fontAtlas struct {
	once  sync.Once
	faces map[string]face
}

// atlasAlpha is the atlas's coverage at x, y, 0 to fullScale.
func atlasAlpha(x, y int) uint8 { return nibbleAt(atlasPix, atlasStride, x, y) * levelStep }

// nibbleAt is the level, 0 to 15, of pixel x, y of pix: rows stride bytes long, two pixels a
// byte, the left one in the high nibble.
func nibbleAt(pix string, stride, x, y int) uint8 {
	return pix[y*stride+x/pixelsPerByte] >> (nibbleBits * (1 - x%pixelsPerByte)) & maxLevel
}

func loadAtlas() {
	if atlasPix == "" || len(atlasPix)%atlasStride != 0 {
		panic("st20 atlas: not whole rows of " + strconv.Itoa(atlasWidth) + " pixels")
	}

	zr, err := gzip.NewReader(bytes.NewReader(atlasTxt))
	if err != nil {
		panic("st20 atlas: " + err.Error())
	}

	txt, err := io.ReadAll(zr)
	if err != nil {
		panic("st20 atlas: " + err.Error())
	}

	fontAtlas.faces = map[string]face{}

	parseMetrics(txt, fontAtlas.faces)
}

// metricFields is the most fields a metrics line has (a Thai mark form).
const metricFields = 11

// parseMetrics reads the atlas metrics into faces: ~91,000 lines, which strings.Fields and
// strconv took 1.7 s to parse on the ST20, so it splits and converts the bytes itself.
func parseMetrics(txt []byte, faces map[string]face) {
	var (
		cur  *face
		name string
	)

	done := func() { // the face read so far, its forms without append's spare room
		if cur != nil {
			wholeRunes(cur.forms, cur.phases)
			cur.forms = slices.Clone(cur.forms)
			faces[name] = *cur
		}
	}
	defer done()

	kerns, upems := map[string]*fontKern{}, map[string]float64{}

	var (
		kern *fontKern
		cols [metricFields][]byte
	)

	for len(txt) > 0 {
		line := txt
		if i := bytes.IndexByte(txt, '\n'); i >= 0 {
			line, txt = txt[:i], txt[i+1:]
		} else {
			txt = nil
		}

		count := fields(line, &cols)
		switch {
		case count == 4 && cols[0][0] == 'w': // w <font file> <weight> <units per em>
			kern = &fontKern{}
			kerns[string(cols[1])+string(cols[2])] = kern
			upems[string(cols[1])+string(cols[2])] = number(cols[3])
		case count == 4 && cols[0][0] == 'k': // k <left> <right> <font units>
			kern.add(hex(cols[1]), hex(cols[2]), number(cols[3]))
		case count == 6 && cols[0][0] == 'f': // f <name> <phases> <font file> <weight> <pixel size>
			done()

			name, cur = string(cols[1]), newFace(&cols, kerns, upems)
		case count == 10 && cols[0][0] == 'g': // g <rune> <phase> <x> <y> <w> <h> <left> <top> <advance>
			addForm(cur, cur.glyphs, hex(cols[1]), int(number(cols[2])), atlasGlyph{
				coord(cols[3]), coord(cols[4]), coord(cols[5]), coord(cols[6]), coord(cols[7]), coord(cols[8]),
				number(cols[9]),
			})
		case count == 11 && cols[0][0] == 'v': // v <tall> <upper vowel> <mark> <phase> <x> <y> <w> <h> <left> <top>
			key := [3]rune{hex(cols[1]), hex(cols[2]), hex(cols[3])}
			addForm(cur, cur.thai, key, int(number(cols[4])), atlasGlyph{
				coord(cols[5]), coord(cols[6]), coord(cols[7]), coord(cols[8]), coord(cols[9]), coord(cols[10]), 0,
			})
		default: // a line of no kind above: nothing to read
		}
	}
}

// fields splits line at spaces into cols, returning how many it found (at most len(cols)).
func fields(line []byte, cols *[metricFields][]byte) int {
	count := 0
	for len(line) > 0 && count < len(cols) {
		end := bytes.IndexByte(line, ' ')
		if end < 0 {
			end = len(line)
		}

		if end > 0 {
			cols[count] = line[:end]
			count++
		}

		line = line[min(end+1, len(line)):]
	}

	return count
}

const (
	// decimalBase is the base of the metrics' decimal numbers.
	decimalBase = 10
	// hexDigitBits is how many bits one hexadecimal digit holds.
	hexDigitBits = 4
	// hexLetterBase is the value of the hexadecimal digit 'a'.
	hexLetterBase = 10
)

// number reads a decimal such as -12 or 4.5625. Dividing the digits by a power of ten
// rounds once, as strconv.ParseFloat does, so the result is the same.
func number(digits []byte) float64 {
	neg := len(digits) > 0 && digits[0] == '-'
	if neg {
		digits = digits[1:]
	}

	value, scale := 0.0, 1.0
	frac := false

	for _, c := range digits {
		switch {
		case c == '.':
			frac = true
		case c >= '0' && c <= '9':
			value = value*decimalBase + float64(c-'0')

			if frac {
				scale *= decimalBase
			}
		default: // no digit: skipped
		}
	}

	if neg {
		value = -value
	}

	return value / scale
}

// coord reads a glyph's place or size, a whole number of pixels that an int16 holds.
func coord(digits []byte) int16 {
	value := number(digits)
	if value != math.Trunc(value) || value < math.MinInt16 || value > math.MaxInt16 {
		panic("st20 atlas: glyph coordinate " + string(digits) + " is not an int16")
	}

	return int16(value)
}

func hex(digits []byte) rune {
	var value rune

	for _, c := range digits {
		switch {
		case c >= '0' && c <= '9':
			value = value<<hexDigitBits | rune(c-'0')
		case c >= 'a' && c <= 'f':
			value = value<<hexDigitBits | rune(c-'a'+hexLetterBase)
		default: // no hexadecimal digit: skipped
		}
	}

	return value
}

func faceOf(name string) face {
	fontAtlas.once.Do(loadAtlas)

	return fontAtlas.faces[name]
}

// LoadFonts reads the atlas's metrics now rather than at the first text drawn. Decoding the
// atlas took seconds on the ST20, and the first text of a power-on is the mark's "SoundTap":
// decoded there, it stalled the boot screen past the whole name (2026-11-28). The atlas is now
// read where it is embedded, but the metrics still take a moment, so the boot screen calls it
// in the background while the bar runs.
func LoadFonts() {
	fontAtlas.once.Do(loadAtlas)
}
