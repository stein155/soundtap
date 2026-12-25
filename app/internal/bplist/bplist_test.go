// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package bplist_test

import (
	"bytes"
	"encoding/binary"
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/stein155/soundtap/app/internal/bplist"
)

// TestRoundTrip encodes every kind the sender writes and reads it back as Decode returns it.
func TestRoundTrip(t *testing.T) {
	t.Parallel()

	sent := map[string]any{
		"name":      "Zolder",
		"unicode":   "Kéuken ♪",
		"port":      7000,
		"big":       int64(1) << 40,
		"negative":  -5,
		"features":  uint64(0x1c340405c4a00),
		"isMedia":   true,
		"leader":    false,
		"shk":       bytes.Repeat([]byte{0xab}, 32),
		"streams":   []any{map[string]any{"type": 96, "spf": 352}},
		"addresses": []any{"192.0.2.1"},
	}

	data, err := bplist.Encode(sent)
	if err != nil {
		t.Fatal(err)
	}

	got, err := bplist.Decode(data)
	if err != nil {
		t.Fatal(err)
	}

	want := map[string]any{
		"name":      "Zolder",
		"unicode":   "Kéuken ♪",
		"port":      int64(7000),
		"big":       int64(1) << 40,
		"negative":  int64(-5),
		"features":  int64(0x1c340405c4a00),
		"isMedia":   true,
		"leader":    false,
		"shk":       bytes.Repeat([]byte{0xab}, 32),
		"streams":   []any{map[string]any{"type": int64(96), "spf": int64(352)}},
		"addresses": []any{"192.0.2.1"},
	}

	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %#v\nwant %#v", got, want)
	}
}

// TestDecodeForeign reads a list written by another encoder: one-byte references, a shared
// string, a real and a 16-byte integer, as a receiver's SETUP answer may hold.
func TestDecodeForeign(t *testing.T) {
	t.Parallel()

	// {"eventPort": 50000, "rate": 44100.0, "wide": 7, "again": "eventPort"}
	objects := []byte("bplist00" +
		"\xd4\x01\x02\x03\x04\x05\x06\x07\x01" + // dict: keys 1-4, values 5, 6, 7, 1
		"\x59eventPort\x54rate\x54wide\x55again" +
		"\x11\xc3\x50" + // 50000
		"\x23\x40\xe5\x88\x80\x00\x00\x00\x00" + // 44100.0
		"\x14" + strings.Repeat("\x00", 15) + "\x07") // 7 in 16 bytes

	offsets := []byte{8, 17, 27, 32, 37, 43, 46, 55}
	trailer := make([]byte, 32)
	trailer[6], trailer[7], trailer[15] = 1, 1, byte(len(offsets))
	trailer[31] = byte(len(objects))
	list := slices.Concat(objects, offsets, trailer)

	got, err := bplist.Decode(list)
	if err != nil {
		t.Fatal(err)
	}

	want := map[string]any{"eventPort": int64(50000), "rate": 44100.0, "wide": int64(7), "again": "eventPort"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %#v, want %#v", got, want)
	}
}

// TestDecodeOtherKinds reads a date and a null, which no SETUP answer needs, as nil rather
// than failing the whole list.
func TestDecodeOtherKinds(t *testing.T) {
	t.Parallel()

	// {"d": <a date>, "n": <null>}
	objects := []byte("bplist00" + "\xd2\x01\x02\x03\x04" + "\x51d\x51n" + "\x33" + strings.Repeat("\x00", 8) + "\x00")
	offsets := []byte{8, 13, 15, 17, 26}
	trailer := make([]byte, 32)
	trailer[6], trailer[7], trailer[15] = 1, 1, byte(len(offsets))
	trailer[31] = byte(len(objects))

	got, err := bplist.Decode(slices.Concat(objects, offsets, trailer))
	if err != nil {
		t.Fatal(err)
	}

	if want := map[string]any{"d": nil, "n": nil}; !reflect.DeepEqual(got, want) {
		t.Fatalf("got %#v, want %#v", got, want)
	}
}

// TestDecodeShared refuses a small list whose array refers to one large data object over and
// over: read as it says, it would take memory hundreds of times its own size.
func TestDecodeShared(t *testing.T) {
	t.Parallel()

	const (
		dataSize = 4096
		refs     = 40000
		count    = 12000
	)

	// Object 0: data of 4096 bytes at 8; object 1: an array of 40000 references to it; the
	// other objects of the table are object 0 again, so that the count allows the reads.
	list := []byte("bplist00\x4f\x11\x10\x00")
	list = append(list, make([]byte, dataSize)...)
	array := len(list)
	list = append(list, 0xaf, 0x12)
	list = binary.BigEndian.AppendUint32(list, refs)
	list = append(list, make([]byte, 2*refs)...)

	table := len(list)
	for i := range count {
		list = binary.BigEndian.AppendUint16(list, uint16(map[bool]int{true: array, false: 8}[i == 1]))
	}

	trailer := make([]byte, 32)
	trailer[6], trailer[7] = 2, 2
	binary.BigEndian.PutUint64(trailer[8:], count)
	binary.BigEndian.PutUint64(trailer[16:], 1)
	binary.BigEndian.PutUint64(trailer[24:], uint64(table))

	_, err := bplist.Decode(append(list, trailer...))
	if !errors.Is(err, bplist.ErrFormat) {
		t.Fatalf("got %v, want %v", err, bplist.ErrFormat)
	}
}

// TestDecodeRefuses holds Decode to an error, not a panic or a hang, on broken lists.
func TestDecodeRefuses(t *testing.T) {
	t.Parallel()

	good, err := bplist.Encode(map[string]any{"a": []any{"b", 1}})
	if err != nil {
		t.Fatal(err)
	}

	// A list that refers to itself: the array's one element is the array.
	loop := []byte("bplist00\xa1\x00\x08")
	trailer := make([]byte, 32)
	trailer[6], trailer[7], trailer[15], trailer[31] = 1, 1, 1, 10
	loop = append(loop, trailer...)

	for name, data := range map[string][]byte{
		"empty":     nil,
		"header":    append([]byte("bplist01"), good[8:]...),
		"truncated": good[:len(good)-1],
		"loop":      loop,
	} {
		_, err := bplist.Decode(data)
		if err == nil {
			t.Errorf("%s: decoded", name)
		}
	}

	// Every byte flipped in turn: an error or a value, but neither a panic nor a hang.
	for i := range good {
		broken := bytes.Clone(good)
		broken[i] ^= 0xff
		_, _ = bplist.Decode(broken)
	}
}

// TestEncodeRefuses names a kind the encoder does not write.
func TestEncodeRefuses(t *testing.T) {
	t.Parallel()

	_, err := bplist.Encode(map[string]any{"f": 1.5})
	if err == nil {
		t.Fatal("encoded a float")
	}
}
