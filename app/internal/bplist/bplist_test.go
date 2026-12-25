// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package bplist_test

import (
	"bytes"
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
