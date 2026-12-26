// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package bplist_test

import (
	"errors"
	"reflect"
	"testing"
	"unicode/utf8"

	"github.com/stein155/soundtap/app/internal/bplist"
)

// FuzzDecode is an AirPlay 2 receiver's SETUP answer, which any device on the network that
// announces itself as one can send. Decode reads it or says ErrFormat, within a few times the
// list's own size, and what it reads and Encode can write comes back the same.
// `go test` runs the seeds; `go test -fuzz=FuzzDecode ./internal/bplist` searches further.
func FuzzDecode(f *testing.F) {
	for _, seed := range []any{
		map[string]any{"eventPort": int64(7001), "timingPort": int64(0)},
		map[string]any{"streams": []any{map[string]any{
			"dataPort": int64(6001), "controlPort": int64(6002), "type": int64(96), "streamID": int64(-1),
		}}},
		map[string]any{"name": "Kéuken ♪", "data": []byte{0, 1, 2}, "on": true, "off": false, "big": int64(1) << 40},
		[]any{[]any{[]any{"deep"}}},
	} {
		data, err := bplist.Encode(seed)
		if err != nil {
			f.Fatal(err)
		}

		f.Add(data)
	}

	f.Add([]byte("bplist00"))
	f.Add([]byte("bplist00\xd0\x08\x00\x00\x00\x00\x00\x01\x01\x00\x00\x00\x00\x00\x00\x00\x01" +
		"\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00\x09"))

	f.Fuzz(func(t *testing.T, data []byte) {
		got, err := bplist.Decode(data)
		if err != nil {
			if !errors.Is(err, bplist.ErrFormat) {
				t.Fatalf("Decode error not ErrFormat: %v", err)
			}

			return
		}

		again, err := bplist.Encode(got)
		if err != nil || !validText(got) {
			// A real or a null, which Decode reads and Encode has no need to write, or an
			// ASCII string with bytes past ASCII, which Encode writes as UTF-16.
			return
		}

		back, err := bplist.Decode(again)
		if err != nil {
			t.Fatalf("Decode of Encode's own list: %v", err)
		}

		if !reflect.DeepEqual(got, back) {
			t.Fatalf("round trip changed the value:\n%#v\n%#v", got, back)
		}
	})
}

// validText reports whether every string in value, dict keys too, is valid UTF-8.
func validText(value any) bool {
	switch value := value.(type) {
	case string:
		return utf8.ValidString(value)
	case []any:
		for _, item := range value {
			if !validText(item) {
				return false
			}
		}
	case map[string]any:
		for key, item := range value {
			if !utf8.ValidString(key) || !validText(item) {
				return false
			}
		}
	default:
	}

	return true
}
