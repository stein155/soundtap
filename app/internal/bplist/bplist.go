// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

// Package bplist writes and reads binary property lists ("bplist00"), the bodies an AirPlay 2
// receiver takes and answers with (ADR 0159).
//
// Encode writes dicts with string keys, arrays, strings, integers, booleans and data. Decode
// reads those and reals, gives the other kinds as nil, and answers a list that is cut short,
// points outside itself or at itself, or would take far more memory than its size, with an
// error: what it reads comes from the network.
package bplist

import (
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"slices"
	"unicode/utf16"
)

// What Encode and Decode refuse.
var (
	// ErrFormat is a list Decode cannot read.
	ErrFormat = errors.New("not a binary property list")
	// ErrValue is a value Encode cannot write.
	ErrValue = errors.New("not a property list value")
)

const (
	header      = "bplist00"
	trailerSize = 32
	// The trailer's fields: the widths of an offset and of a reference, the number of
	// objects, the top object and where the offset table starts.
	offSizeAt   = 6
	refSizeAt   = 7
	countAt     = 8
	topAt       = 16
	tableAt     = 24
	maxInt      = 8
	maxDepth    = 16
	maxObjects  = 1 << 16
	kindShift   = 4
	sizeMask    = 0x0f
	sizeFollows = 0x0f
	byteBits    = 8
	// What Encode writes: two-byte references and four-byte offsets, enough for any list a
	// session sends.
	encRefSize = 2
	encOffSize = 4
)

// The kinds, a marker's high nibble; the singletons are whole markers.
const (
	markFalse  = 0x08
	markTrue   = 0x09
	kindSingle = 0x0
	kindInt    = 0x1
	kindReal   = 0x2
	kindDate   = 0x3
	kindUID    = 0x8
	kindSet    = 0xc
	kindData   = 0x4
	kindASCII  = 0x5
	kindUTF16  = 0x6
	kindArray  = 0xa
	kindDict   = 0xd
	// intWide is an integer of 16 bytes, which only holds an unsigned 64-bit value.
	intWide  = 16
	utf16Len = 2
	asciiTop = 0x80
	// An integer marker's nibble is log2 of its width in bytes.
	intWidth2   = 1
	intWidth4   = 2
	intWidth8   = 3
	float32Size = 4
)

// Encode writes v as a binary property list. v is a map[string]any, []any, string, int, int64,
// uint64 (up to the largest int64), bool or []byte, and so is every value inside it.
func Encode(v any) ([]byte, error) {
	enc := encoder{out: []byte(header)}

	_, err := enc.object(v)
	if err != nil {
		return nil, err
	}

	if len(enc.offsets) > math.MaxUint16 || int64(len(enc.out)) > math.MaxUint32 {
		return nil, fmt.Errorf("%w: %d objects", ErrValue, len(enc.offsets))
	}

	table := len(enc.out)
	for _, off := range enc.offsets {
		enc.out = binary.BigEndian.AppendUint32(enc.out, uint32(off)) //nolint:gosec // G115: checked above
	}

	trailer := make([]byte, trailerSize)
	trailer[offSizeAt], trailer[refSizeAt] = encOffSize, encRefSize
	binary.BigEndian.PutUint64(trailer[countAt:], uint64(len(enc.offsets)))
	binary.BigEndian.PutUint64(trailer[tableAt:], uint64(table))

	return append(enc.out, trailer...), nil
}

// encoder writes each object once, children after their parent, so the top object is 0.
type encoder struct {
	out     []byte
	offsets []int
}

// object writes v and returns its index.
func (e *encoder) object(value any) (int, error) {
	idx := len(e.offsets)
	e.offsets = append(e.offsets, len(e.out))

	switch typed := value.(type) {
	case map[string]any:
		return idx, e.dict(typed)
	case []any:
		return idx, e.array(typed)
	case string:
		e.text(typed)
	case int:
		e.integer(int64(typed))
	case int64:
		e.integer(typed)
	case uint64:
		if typed > math.MaxInt64 {
			return 0, fmt.Errorf("%w: %d does not fit", ErrValue, typed)
		}

		e.integer(int64(typed))
	case bool:
		e.out = append(e.out, map[bool]byte{false: markFalse, true: markTrue}[typed])
	case []byte:
		e.marker(kindData, len(typed))
		e.out = append(e.out, typed...)
	default:
		return 0, fmt.Errorf("%w: %T", ErrValue, typed)
	}

	return idx, nil
}

// dict writes a dict's marker and reserves its references, then writes its keys and values,
// in key order so a list is the same each time.
func (e *encoder) dict(dict map[string]any) error {
	keys := make([]string, 0, len(dict))
	for key := range dict {
		keys = append(keys, key)
	}

	slices.Sort(keys)

	values := make([]any, 0, len(keys)+len(keys))
	for _, key := range keys {
		values = append(values, key)
	}

	for _, key := range keys {
		values = append(values, dict[key])
	}

	e.marker(kindDict, len(keys))

	return e.children(values)
}

// array writes an array's marker and its elements.
func (e *encoder) array(items []any) error {
	e.marker(kindArray, len(items))

	return e.children(items)
}

// children reserves a reference for each of items, then writes them and fills the references in.
func (e *encoder) children(items []any) error {
	refs := len(e.out)
	e.out = append(e.out, make([]byte, len(items)*encRefSize)...)

	for pos, item := range items {
		idx, err := e.object(item)
		if err != nil {
			return err
		}

		if idx > math.MaxUint16 {
			return fmt.Errorf("%w: %d objects", ErrValue, idx)
		}

		binary.BigEndian.PutUint16(e.out[refs+pos*encRefSize:], uint16(idx)) //nolint:gosec // G115: checked above
	}

	return nil
}

// text writes s as ASCII when it is, else as UTF-16.
func (e *encoder) text(text string) {
	ascii := true

	for i := range len(text) {
		if text[i] >= asciiTop {
			ascii = false

			break
		}
	}

	if ascii {
		e.marker(kindASCII, len(text))
		e.out = append(e.out, text...)

		return
	}

	units := utf16.Encode([]rune(text))
	e.marker(kindUTF16, len(units))

	for _, unit := range units {
		e.out = binary.BigEndian.AppendUint16(e.out, unit)
	}
}

// integer writes n in the fewest bytes a reader takes it back from: 1, 2 and 4 bytes are
// unsigned, 8 bytes signed.
func (e *encoder) integer(num int64) {
	switch {
	case num >= 0 && num <= math.MaxUint8:
		e.out = append(e.out, kindInt<<kindShift, byte(num))
	case num >= 0 && num <= math.MaxUint16:
		e.out = append(e.out, kindInt<<kindShift|intWidth2)
		e.out = binary.BigEndian.AppendUint16(e.out, uint16(num))
	case num >= 0 && num <= math.MaxUint32:
		e.out = append(e.out, kindInt<<kindShift|intWidth4)
		e.out = binary.BigEndian.AppendUint32(e.out, uint32(num))
	default:
		e.out = append(e.out, kindInt<<kindShift|intWidth8)
		e.out = binary.BigEndian.AppendUint64(e.out, uint64(num)) //nolint:gosec // G115: the bit pattern
	}
}

// marker writes a marker of kind for a size, with the size as an integer behind it when it
// does not fit the nibble.
func (e *encoder) marker(kind byte, size int) {
	if size < sizeFollows {
		e.out = append(e.out, kind<<kindShift|byte(size)) //nolint:gosec // G115: below 15

		return
	}

	e.out = append(e.out, kind<<kindShift|sizeFollows)
	e.integer(int64(size))
}

// Decode reads a binary property list: a map[string]any, []any, string, int64, float64, bool,
// []byte or nil, and the same inside dicts and arrays. A dict key that is not a string is an error.
func Decode(data []byte) (any, error) {
	if len(data) < len(header)+trailerSize || string(data[:len(header)]) != header {
		return nil, fmt.Errorf("%w: no header", ErrFormat)
	}

	trailer := data[len(data)-trailerSize:]
	dec := decoder{
		data:    data[:len(data)-trailerSize],
		offSize: int(trailer[offSizeAt]),
		refSize: int(trailer[refSizeAt]),
	}

	count := binary.BigEndian.Uint64(trailer[countAt:])
	top := binary.BigEndian.Uint64(trailer[topAt:])
	table := binary.BigEndian.Uint64(trailer[tableAt:])

	if dec.offSize < 1 || dec.offSize > maxInt || dec.refSize < 1 || dec.refSize > maxInt ||
		count == 0 || count > maxObjects || top >= count ||
		table > uint64(len(dec.data)) || count*uint64(dec.offSize) > uint64(len(dec.data))-table {
		return nil, fmt.Errorf("%w: trailer", ErrFormat)
	}

	dec.table, dec.count = int(table), int(count) //nolint:gosec // G115: both checked above
	dec.budget = dec.count * 4                    //nolint:mnd // a few reads an object, shared ones too
	dec.room = len(data) * 4                      //nolint:mnd // the same for the bytes

	return dec.object(int(top), 0) //nolint:gosec // G115: below count
}

type decoder struct {
	data    []byte
	offSize int
	refSize int
	table   int
	count   int
	// budget is how many objects may still be read, and room how many bytes of data,
	// strings and references: a list whose objects share children would otherwise read far
	// more than its size.
	budget int
	room   int
}

// object reads object idx, nested depth deep.
func (d *decoder) object(idx, depth int) (any, error) {
	d.budget--
	if idx < 0 || idx >= d.count || depth > maxDepth || d.budget < 0 {
		return nil, fmt.Errorf("%w: object %d", ErrFormat, idx)
	}

	wide := d.uint(d.table+idx*d.offSize, d.offSize)
	if wide < uint64(len(header)) || wide >= uint64(len(d.data)) {
		return nil, fmt.Errorf("%w: offset of object %d", ErrFormat, idx)
	}

	off := int(wide) //nolint:gosec // G115: below the length

	marker := d.data[off]
	kind, size := marker>>kindShift, int(marker&sizeMask)
	body := off + 1

	switch kind {
	case kindSingle:
		return single(marker)
	case kindInt:
		return d.integer(body, 1<<size)
	case kindReal:
		return d.real(body, 1<<size)
	case kindDate, kindUID, kindSet:
		// Kinds no answer the sender reads holds: read as nothing, not as a broken list.
		return nil, nil //nolint:nilnil // nil is the value read
	}

	if size == sizeFollows {
		var err error

		size, body, err = d.size(body)
		if err != nil {
			return nil, err
		}
	}

	return d.sized(kind, body, size, depth)
}

// sized reads an object whose marker gives a length: data, strings, arrays and dicts.
func (d *decoder) sized(kind byte, body, size, depth int) (any, error) {
	width := map[byte]int{
		kindData: 1, kindASCII: 1, kindUTF16: utf16Len, kindArray: d.refSize, kindDict: d.refSize + d.refSize,
	}[kind]
	if width == 0 {
		return nil, fmt.Errorf("%w: kind %#x", ErrFormat, kind)
	}

	if size > (len(d.data)-body)/width {
		return nil, fmt.Errorf("%w: object past the end", ErrFormat)
	}

	d.room -= size * width
	if d.room < 0 {
		return nil, fmt.Errorf("%w: shares one object too often", ErrFormat)
	}

	switch kind {
	case kindData:
		return slices.Clone(d.data[body : body+size]), nil
	case kindASCII:
		return string(d.data[body : body+size]), nil
	case kindUTF16:
		units := make([]uint16, size)
		for i := range units {
			units[i] = binary.BigEndian.Uint16(d.data[body+i*utf16Len:])
		}

		return string(utf16.Decode(units)), nil
	case kindArray:
		return d.array(body, size, depth)
	default:
		return d.dict(body, size, depth)
	}
}

func (d *decoder) array(body, size, depth int) (any, error) {
	items := make([]any, size)

	for pos := range items {
		item, err := d.object(d.ref(body, pos), depth+1)
		if err != nil {
			return nil, err
		}

		items[pos] = item
	}

	return items, nil
}

func (d *decoder) dict(body, size, depth int) (any, error) {
	dict := make(map[string]any, size)

	for pos := range size {
		key, err := d.object(d.ref(body, pos), depth+1)
		if err != nil {
			return nil, err
		}

		name, ok := key.(string)
		if !ok {
			return nil, fmt.Errorf("%w: a key of type %T", ErrFormat, key)
		}

		value, err := d.object(d.ref(body, size+pos), depth+1)
		if err != nil {
			return nil, err
		}

		dict[name] = value
	}

	return dict, nil
}

// ref is reference i of the list at body, -1 when it names no object.
func (d *decoder) ref(body, i int) int {
	idx := d.uint(body+i*d.refSize, d.refSize)
	if idx >= uint64(d.count) { //nolint:gosec // G115: count is positive
		return -1
	}

	return int(idx) //nolint:gosec // G115: below count
}

func single(marker byte) (any, error) {
	switch marker {
	case markFalse:
		return false, nil
	case markTrue:
		return true, nil
	default:
		// null, fill and the rest: nothing the sender reads.
		return nil, nil //nolint:nilnil // nil is the value read
	}
}

// integer reads an integer of width bytes: 1, 2 and 4 unsigned, 8 signed, and 16 the low 8.
func (d *decoder) integer(body, width int) (any, error) {
	if width > intWide || body+width > len(d.data) {
		return nil, fmt.Errorf("%w: integer", ErrFormat)
	}

	if width == intWide {
		body, width = body+maxInt, maxInt
	}

	return int64(d.uint(body, width)), nil //nolint:gosec // G115: the bit pattern of an 8-byte integer
}

// real reads a float of 4 or 8 bytes.
func (d *decoder) real(body, width int) (any, error) {
	if (width != float32Size && width != maxInt) || body+width > len(d.data) {
		return nil, fmt.Errorf("%w: real", ErrFormat)
	}

	if width == maxInt {
		return math.Float64frombits(binary.BigEndian.Uint64(d.data[body:])), nil
	}

	return float64(math.Float32frombits(binary.BigEndian.Uint32(d.data[body:]))), nil
}

// size reads the integer behind a marker whose nibble says the size follows, and where the
// object's body starts after it.
func (d *decoder) size(marker int) (int, int, error) {
	if marker >= len(d.data) || d.data[marker]>>kindShift != kindInt {
		return 0, 0, fmt.Errorf("%w: size", ErrFormat)
	}

	width := 1 << (d.data[marker] & sizeMask)
	if width > maxInt || marker+1+width > len(d.data) {
		return 0, 0, fmt.Errorf("%w: size", ErrFormat)
	}

	size := d.uint(marker+1, width)
	if size > uint64(len(d.data)) {
		return 0, 0, fmt.Errorf("%w: size", ErrFormat)
	}

	return int(size), marker + 1 + width, nil //nolint:gosec // G115: below the length
}

// uint reads width bytes at off as a big-endian number, 0 past the end.
func (d *decoder) uint(off, width int) uint64 {
	if off < 0 || off+width > len(d.data) {
		return 0
	}

	var n uint64
	for _, b := range d.data[off : off+width] {
		n = n<<byteBits | uint64(b)
	}

	return n
}
