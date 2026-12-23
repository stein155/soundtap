// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package main

import (
	"encoding/binary"
	"unicode/utf16"

	"github.com/stein155/soundtap/app/internal/airplayart"
)

// An AirPlay 2 sender names the track in a binary property list it POSTs to /command
// (updateMRNowPlayingInfo). shairport-sync 5.6 writes that body to the metadata pipe as an
// ssnc "copl" item and only hands the fields to its hub (D-Bus, MPRIS, MQTT), which this
// image builds without. This reads just what the speaker shows: dicts, strings and the artwork bytes.

const (
	bplistHeader     = "bplist00"
	bplistTrailer    = 32
	bplistMaxDepth   = 8
	bplistLenNibble  = 0x0F
	bplistKindASCII  = 0x5
	bplistKindData   = 0x4
	bplistKindUTF16  = 0x6
	bplistKindDict   = 0xD
	bplistKindInt    = 0x1
	bplistOffSizeAt  = 6
	bplistRefSizeAt  = 7
	bplistCountAt    = 8
	bplistOffTableAt = 24
	bplistTopAt      = 16
	// A plain list reads each object once and a repeated string a few times; a body made
	// of objects that all point at one another would read them without end. The budget
	// counts object reads and dict entries together: a real list has fewer of both together
	// than four per object.
	bplistMaxInput        = 8 << 20 // bytes: a now-playing list holds the artwork too
	bplistMaxObjects      = 4096    // a now-playing list has a few dozen
	bplistMaxString       = 4096    // a title is a few dozen characters; a longer string is dropped
	bplistBudgetPerObject = 4
	bplistBudgetBase      = 64
	bplistKindShift       = 4 // a marker's kind is its high nibble
	bplistByteBits        = 8 // bits in a byte, for big-endian reads
	bplistMaxInt          = 8 // widest integer a property list holds, in bytes
	bplistIntLenBits      = 1 // an integer object's low nibble is log2 of its size in bytes
	bplistDoubleRefs      = 2 // a dict lists its keys, then its values
	bplistUTF16Bytes      = 2 // bytes in a UTF-16 unit
)

type bplist struct {
	data     []byte
	offSize  int
	refSize  int
	offsets  int // where the offset table starts
	count    int
	budget   int    // object reads left: shared references make a list far bigger than its bytes
	textLeft int    // string bytes left to decode: objects that share one string body copy it each
	cache    []any  // each object decoded once: a repeated reference costs nothing and copies nothing
	done     []bool // which objects are in cache
}

// parseBplist returns the property list's top object: a string, a map of them, data, or nil for
// any other kind. ok is false when data is not a well-formed binary property list.
func parseBplist(data []byte) (any, bool) {
	if len(data) < len(bplistHeader)+bplistTrailer || len(data) > bplistMaxInput ||
		string(data[:len(bplistHeader)]) != bplistHeader {
		return nil, false
	}

	trailer := data[len(data)-bplistTrailer:]
	count, countOK := trailerInt(trailer[bplistCountAt:], len(data))
	offsets, offsetsOK := trailerInt(trailer[bplistOffTableAt:], len(data))
	top, topOK := trailerInt(trailer[bplistTopAt:], len(data))

	if !countOK || !offsetsOK || !topOK || count > bplistMaxObjects {
		return nil, false
	}

	plist := bplist{
		data:     data,
		offSize:  int(trailer[bplistOffSizeAt]),
		refSize:  int(trailer[bplistRefSizeAt]),
		count:    count,
		offsets:  offsets,
		budget:   count*bplistBudgetPerObject + bplistBudgetBase,
		textLeft: len(data),
		cache:    make([]any, count),
		done:     make([]bool, count),
	}

	if plist.offSize < 1 || plist.offSize > bplistMaxInt || plist.refSize < 1 || plist.refSize > bplistMaxInt {
		return nil, false
	}

	return plist.object(top, 0)
}

// trailerInt reads an 8-byte trailer field, which must not exceed limit.
func trailerInt(field []byte, limit int) (int, bool) {
	num := binary.BigEndian.Uint64(field)
	if num > uint64(limit) { //nolint:gosec // limit is a length, never negative
		return 0, false
	}

	return int(num), true //nolint:gosec // at most limit
}

// uint reads a big-endian n-byte number at off.
func (p *bplist) uint(off, width int) (int, bool) {
	if off < 0 || off+width > len(p.data) {
		return 0, false
	}

	var num uint64
	for _, b := range p.data[off : off+width] {
		num = num<<bplistByteBits | uint64(b)
	}

	if num > uint64(len(p.data)) {
		return 0, false
	}

	return int(num), true
}

// objHead is an object's marker: its kind, its length and where its body starts.
type objHead struct{ kind, size, body int }

// head reads the marker at off.
func (p *bplist) head(off int) (objHead, bool) {
	var marker objHead

	if off < 0 || off >= len(p.data) {
		return marker, false
	}

	marker.kind = int(p.data[off] >> bplistKindShift)
	marker.size = int(p.data[off] & bplistLenNibble)
	marker.body = off + 1

	if marker.size != bplistLenNibble {
		return marker, true
	}

	// A length too big for the nibble follows as an integer object.
	if marker.body >= len(p.data) || p.data[marker.body]>>bplistKindShift != bplistKindInt {
		return objHead{}, false
	}

	width := bplistIntLenBits << (p.data[marker.body] & bplistLenNibble)

	var found bool

	marker.size, found = p.uint(marker.body+1, width)
	marker.body += 1 + width

	return marker, found
}

// object returns object idx, decoding it the first time it is asked for.
func (p *bplist) object(idx, depth int) (any, bool) {
	if idx >= 0 && idx < p.count && p.done[idx] {
		return p.cache[idx], true
	}

	val, ok := p.decode(idx, depth)
	if ok {
		p.cache[idx], p.done[idx] = val, true
	}

	return val, ok
}

func (p *bplist) decode(idx, depth int) (any, bool) {
	p.budget--

	if p.budget < 0 || depth > bplistMaxDepth || idx < 0 || idx >= p.count {
		return nil, false
	}

	off, found := p.uint(p.offsets+idx*p.offSize, p.offSize)
	if !found {
		return nil, false
	}

	marker, found := p.head(off)
	if !found {
		return nil, false
	}

	switch marker.kind {
	case bplistKindASCII, bplistKindUTF16:
		return p.text(marker)
	case bplistKindData:
		return p.bytes(marker)
	case bplistKindDict:
		return p.dict(marker.body, marker.size, depth)
	default: // numbers, dates and the rest carry nothing the speaker shows
		return nil, true
	}
}

// dict reads size key refs, then size value refs; only string keys are kept. Each entry
// costs one read of the budget: an entry whose key and value were read before costs nothing
// else, so a 2 MB body of 4000 dicts that all list the same half a million cached entries
// ran for minutes, and each dict's map was sized for all of them.
func (p *bplist) dict(body, size, depth int) (any, bool) {
	if body+bplistDoubleRefs*size*p.refSize > len(p.data) {
		return nil, false
	}

	p.budget -= size
	if p.budget < 0 {
		return nil, false
	}

	out := make(map[string]any, size)

	for i := range size {
		kref, _ := p.uint(body+i*p.refSize, p.refSize)
		vref, _ := p.uint(body+(size+i)*p.refSize, p.refSize)

		key, keyOK := p.object(kref, depth+1)
		val, valOK := p.object(vref, depth+1)

		if !keyOK || !valOK {
			return nil, false
		}

		if name, isStr := key.(string); isStr {
			out[name] = val
		}
	}

	return out, true
}

// bytes reads a data object, the artwork. It points into the body rather than copying it,
// and one bigger than a cover may be is dropped.
func (p *bplist) bytes(marker objHead) (any, bool) {
	if marker.body+marker.size > len(p.data) {
		return nil, false
	}

	if marker.size > airplayart.MaxBytes {
		return nil, true
	}

	return p.data[marker.body : marker.body+marker.size : marker.body+marker.size], true
}

// text reads an ASCII or UTF-16 string; one longer than bplistMaxString is dropped, not copied.
func (p *bplist) text(marker objHead) (any, bool) {
	body, size := marker.body, marker.size

	width := 1
	if marker.kind == bplistKindUTF16 {
		width = bplistUTF16Bytes
	}

	if body+width*size > len(p.data) {
		return nil, false
	}

	if size > bplistMaxString {
		return nil, true
	}

	// A real list holds each string once, so it decodes no more text than its body holds.
	p.textLeft -= width * size
	if p.textLeft < 0 {
		return nil, false
	}

	if width == 1 {
		return string(p.data[body : body+size]), true
	}

	units := make([]uint16, size)
	for i := range units {
		units[i] = binary.BigEndian.Uint16(p.data[body+width*i:])
	}

	return string(utf16.Decode(units)), true
}
