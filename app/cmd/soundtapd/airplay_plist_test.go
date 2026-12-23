// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package main

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"log/slog"
	"reflect"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/stein155/soundtap/app/internal/airplayart"
	"github.com/stein155/soundtap/app/internal/speakerstate"
)

// Binary property lists as an iPhone's /command body, made with Python's plistlib: the
// first replaces the track (title with accents, artist, album, duration, artwork bytes,
// track number), the second updates only the title, the third replaces it with a title alone.
const (
	copFull = "62706c6973743030d20102031456706172616d735474797065d30401020506135b6d65726765506f6c69637957" +
		"7265706c616365d60708090a0b0c0d0e0f1011125f10216b4d524d6564696152656d6f74654e6f77506c617969" +
		"6e67496e666f416c62756d5f10226b4d524d6564696152656d6f74654e6f77506c6179696e67496e666f417274" +
		"6973745f10276b4d524d6564696152656d6f74654e6f77506c6179696e67496e666f417274776f726b44617461" +
		"5f10246b4d524d6564696152656d6f74654e6f77506c6179696e67496e666f4475726174696f6e5f10216b4d52" +
		"4d6564696152656d6f74654e6f77506c6179696e67496e666f5469746c655f10276b4d524d6564696152656d6f" +
		"74654e6f77506c6179696e67496e666f547261636b4e756d6265725948657420416c62756d5a44652041727469" +
		"6573744f1078ffd8ffffd8ffffd8ffffd8ffffd8ffffd8ffffd8ffffd8ffffd8ffffd8ffffd8ffffd8ffffd8ff" +
		"ffd8ffffd8ffffd8ffffd8ffffd8ffffd8ffffd8ffffd8ffffd8ffffd8ffffd8ffffd8ffffd8ffffd8ffffd8ff" +
		"ffd8ffffd8ffffd8ffffd8ffffd8ffffd8ffffd8ffffd8ffffd8ffffd8ffffd8ffffd8ff234069300000000000" +
		"6e0053006a006f006e006e00690065002000e900200044007200f6006d1003586e70692d746578745f10167570" +
		"646174654d524e6f77506c6179696e67496e666f0008000d001400190020002c003400410065008a00b400db00" +
		"ff01290133013e01b901c201df01e101ea00000000000002010000000000000015000000000000000000000000" +
		"00000203"
	copUpdate = "62706c6973743030d20102030a56706172616d735474797065d30401020506095b6d65726765506f6c69637956" +
		"757064617465d107085f10216b4d524d6564696152656d6f74654e6f77506c6179696e67496e666f5469746c65" +
		"5e566f6c67656e64204e756d6d6572586e70692d746578745f10167570646174654d524e6f77506c6179696e67" +
		"496e666f080d1419202c33365a69720000000000000101000000000000000b0000000000000000000000000000" +
		"008b"
	copReplace = "62706c6973743030d20102030a56706172616d735474797065d30401020506095b6d65726765506f6c69637957" +
		"7265706c616365d107085f10216b4d524d6564696152656d6f74654e6f77506c6179696e67496e666f5469746c" +
		"655c416c6c65656e20546974656c586e70692d746578745f10167570646174654d524e6f77506c6179696e6749" +
		"6e666f080d1419202c34375b68710000000000000101000000000000000b000000000000000000000000000000" +
		"8a"
)

func coplItem(t *testing.T, plistHex string) string {
	t.Helper()

	raw, err := hex.DecodeString(plistHex)
	if err != nil {
		t.Fatal(err)
	}

	data := base64.StdEncoding.EncodeToString(raw)

	return fmt.Sprintf(`<item><type>%s</type><code>%s</code><length>%d</length>`+
		`<data encoding="base64">%s</data></item>`,
		tag("ssnc"), tag("copl"), len(raw), data)
}

// AirPlay 2 names the track in a /command property list, not in DMAP items: the speaker
// must show it, an update must keep what it does not mention, a replace must not.
func TestParseAirplayMetaFromCommandPlist(t *testing.T) {
	t.Parallel()

	sinks, _ := testSinks(t)

	ctx := context.Background()
	speaker := speakerstate.New()

	err := speaker.SetSource(ctx, "AIRPLAY")
	if err != nil {
		t.Fatal(err)
	}

	// Through the pipe's XML, as shairport writes it.
	parseAirplayMeta(ctx, strings.NewReader(coplItem(t, copFull)), speaker, sinks, slog.New(slog.DiscardHandler))

	if np, _ := speaker.NowPlaying(ctx); np.Track != "Sjonnie é Dröm" {
		t.Fatalf("track from the pipe item = %q", np.Track)
	}

	bundle := testBundle(sinks) // one stream: an update builds on the track before it

	for _, step := range []struct{ plist, track, artist, album string }{
		{copFull, "Sjonnie é Dröm", "De Artiest", "Het Album"},
		{copUpdate, "Volgend Nummer", "De Artiest", "Het Album"},
		{copReplace, "Alleen Titel", "", ""},
	} {
		raw, _ := hex.DecodeString(step.plist)
		airplayNowPlaying(ctx, speaker, string(raw), &bundle, slog.New(slog.DiscardHandler))

		np, _ := speaker.NowPlaying(ctx)
		if np.Track != step.track || np.Artist != step.artist || np.Album != step.album {
			t.Fatalf("now playing = %q / %q / %q, want %q / %q / %q",
				np.Track, np.Artist, np.Album, step.track, step.artist, step.album)
		}
	}
}

// Anything that is not a well-formed now-playing list leaves the track alone, and none of it
// may panic.
func TestAirplayNowPlayingIgnoresOtherBodies(t *testing.T) {
	t.Parallel()

	sinks, _ := testSinks(t)
	ctx := context.Background()
	speaker := speakerstate.New()

	err := speaker.SetSource(ctx, "AIRPLAY")
	if err != nil {
		t.Fatal(err)
	}

	good, _ := hex.DecodeString(copFull)

	bodies := []string{
		"", "bplist00", "<?xml?>", string(good[:len(good)/2]), string(good[:len(good)-1]), strings.Repeat("\x00", 64),
	}
	for _, body := range bodies {
		bundle := testBundle(sinks)
		airplayNowPlaying(ctx, speaker, body, &bundle, slog.New(slog.DiscardHandler))
	}

	np, _ := speaker.NowPlaying(ctx)
	if np.Track != "" || np.Artist != "" {
		t.Fatalf("a bad body set the track: %q / %q", np.Track, np.Artist)
	}
}

// A body whose dicts all point at one inner dict, level after level, is a few hundred bytes
// but reads as N^8 objects when every reference is followed: the parse must give up fast.
func TestParseBplistSharedReferencesStayBounded(t *testing.T) {
	t.Parallel()

	const (
		entries = 10 // dict entries per level
		levels  = 7  // nested levels, one short of the parser's depth limit
	)

	// Object 0 is the string "k"; object i is a dict of entries pairs, key 0, value i-1.
	body := []byte("bplist00")
	offsets := []byte{}

	offsets = append(offsets, byte(len(body)))
	body = append(body, 0x51, 'k')

	for level := 1; level <= levels+1; level++ {
		offsets = append(offsets, byte(len(body)))
		body = append(body, 0xD0|entries)

		for range entries {
			body = append(body, 0)
		}

		for range entries {
			body = append(body, byte(level-1))
		}
	}

	count := levels + 2
	table := len(body)
	body = append(body, offsets...)
	// The trailer: 6 unused bytes, offset size, reference size, then count, top and table offset.
	body = append(body, 0, 0, 0, 0, 0, 0, 1, 1)
	body = binary.BigEndian.AppendUint64(body, uint64(count))
	body = binary.BigEndian.AppendUint64(body, uint64(count-1))
	body = binary.BigEndian.AppendUint64(body, uint64(table))

	done := make(chan bool, 1)

	go func() {
		_, ok := parseBplist(body)
		done <- ok
	}()

	select {
	case ok := <-done:
		if !ok {
			t.Fatal("shared references are decoded once and must parse")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("parse of shared references did not stop")
	}
}

// bplistOf wraps encoded objects (the last is the top) in a header, offset table and trailer.
func bplistOf(objects ...[]byte) []byte {
	body := []byte("bplist00")
	offsets := make([]byte, 0, len(objects))

	for _, obj := range objects {
		offsets = append(offsets, byte(len(body)))
		body = append(body, obj...)
	}

	table := len(body)
	body = append(body, offsets...)
	body = append(body, 0, 0, 0, 0, 0, 0, 1, 1)
	body = binary.BigEndian.AppendUint64(body, uint64(len(objects)))
	body = binary.BigEndian.AppendUint64(body, uint64(len(objects)-1))

	return binary.BigEndian.AppendUint64(body, uint64(table))
}

// A dict that holds itself, and two dicts that hold each other, are cycles: the parse must
// fail, not run until the stack or the clock gives out.
func TestParseBplistCyclesFail(t *testing.T) {
	t.Parallel()

	selfDict := bplistOf([]byte{0x51, 'k'}, []byte{0xD1, 0, 1}) // object 1: {"k": itself}
	pair := bplistOf([]byte{0x51, 'k'}, []byte{0xD1, 0, 2}, []byte{0xD1, 0, 1})

	for name, body := range map[string][]byte{"self": selfDict, "pair": pair} {
		if _, ok := parseBplist(body); ok {
			t.Errorf("%s: a cyclic list parsed", name)
		}
	}
}

// The hard limits: more input, or more objects, than a now-playing list can have is refused
// before any object is read.
func TestParseBplistRefusesOversizeBodies(t *testing.T) {
	t.Parallel()

	good := bplistOf([]byte{0x51, 'k'})
	if _, ok := parseBplist(good); !ok {
		t.Fatal("the small list did not parse")
	}

	big := append([]byte(nil), good[:len(good)-bplistTrailer]...)
	big = append(big, make([]byte, bplistMaxInput)...)
	big = append(big, good[len(good)-bplistTrailer:]...)

	if _, ok := parseBplist(big); ok {
		t.Error("an input over the size limit parsed")
	}

	many := append([]byte(nil), good...)
	binary.BigEndian.PutUint64(many[len(many)-bplistTrailer+bplistCountAt:], bplistMaxObjects+1)

	if _, ok := parseBplist(many); ok {
		t.Error("an object count over the limit parsed")
	}
}

// bplistWideOf is bplistOf with two-byte offsets and references, for lists of thousands of objects.
func bplistWideOf(objects ...[]byte) []byte {
	body := []byte("bplist00")
	offsets := make([]byte, 0, 2*len(objects))

	for _, obj := range objects {
		offsets = binary.BigEndian.AppendUint16(offsets, uint16(len(body)))
		body = append(body, obj...)
	}

	table := len(body)
	body = append(body, offsets...)
	body = append(body, 0, 0, 0, 0, 0, 0, 2, 2)
	body = binary.BigEndian.AppendUint64(body, uint64(len(objects)))
	body = binary.BigEndian.AppendUint64(body, uint64(len(objects)-1))

	return binary.BigEndian.AppendUint64(body, uint64(table))
}

// A dict of thousands of keys whose values all point at one long string must not copy it once
// per reference, and a string over the limit is dropped, not kept.
//
//nolint:paralleltest // reads the process-wide allocation counter
func TestParseBplistRepeatedStringIsCopiedOnce(t *testing.T) {
	const keys = 4000

	long := func(size int) []byte { // an ASCII string whose length is a two-byte integer object
		return append([]byte{0x5F, 0x11, byte(size >> 8), byte(size)}, make([]byte, size)...)
	}

	build := func(size int) []byte {
		objects := [][]byte{long(size)}
		for range keys {
			objects = append(objects, []byte{0x51, 'k'})
		}

		dict := []byte{0xDF, 0x11, byte(keys >> 8), byte(keys & 0xFF)}
		for key := 1; key <= keys; key++ {
			dict = binary.BigEndian.AppendUint16(dict, uint16(key))
		}

		for range keys {
			dict = binary.BigEndian.AppendUint16(dict, 0)
		}

		return bplistWideOf(append(objects, dict)...)
	}

	var before, after runtime.MemStats

	runtime.ReadMemStats(&before)

	top, parsed := parseBplist(build(bplistMaxString))

	runtime.ReadMemStats(&after)

	if !parsed || top == nil {
		t.Fatal("the list with a repeated string did not parse")
	}

	// 4000 copies of a 4 KiB string are 16 MB; one is 4 KiB.
	if grown := after.TotalAlloc - before.TotalAlloc; grown > 4<<20 {
		t.Errorf("parsing allocated %d bytes: the repeated string was copied per reference", grown)
	}

	dropped, ok := parseBplist(build(bplistMaxString + 1))
	if !ok {
		t.Fatal("the list with an over-long string did not parse")
	}

	dict, _ := dropped.(map[string]any)
	if len(dict) == 0 {
		t.Fatal("the top object is not the dict")
	}

	for key, val := range dict {
		if val != nil {
			t.Fatalf("an over-long string was kept under %q", key)
		}
	}
}

// bplistSharedDicts is a list of dicts that all point at one body of size cached entries
// (key and value both the string object 0), under a top dict that holds them all. Each
// dict is read once, but every one lists the same entries again.
func bplistSharedDicts(dicts, size int) []byte {
	shared := binary.BigEndian.AppendUint32([]byte{0xDF, 0x12}, uint32(size))
	shared = append(shared, make([]byte, 2*2*size)...) // size key refs, size value refs: all object 0

	return bplistSharing(dicts, shared)
}

// bplistSharing is a list of objects 1..n that all point at the one object body shared, under
// a top dict that holds them all under the key object 0, the string "k".
func bplistSharing(objects int, shared []byte) []byte {
	body := []byte("bplist00")
	offsets := make([]uint32, 0, 1+objects+1)
	offsets = append(offsets, uint32(len(body))) // object 0: the string "k"
	body = append(body, 0x51, 'k')

	at := uint32(len(body)) // the body every object 1..n points at
	body = append(body, shared...)

	for range objects {
		offsets = append(offsets, at)
	}

	offsets = append(offsets, uint32(len(body))) // the top dict: key 0, values 1..n
	body = append(body, 0xDF, 0x11)
	body = binary.BigEndian.AppendUint16(body, uint16(objects))
	body = append(body, make([]byte, 2*objects)...)

	for ref := 1; ref <= objects; ref++ {
		body = binary.BigEndian.AppendUint16(body, uint16(ref))
	}

	table := len(body)
	for _, off := range offsets {
		body = binary.BigEndian.AppendUint32(body, off)
	}

	body = append(body, 0, 0, 0, 0, 0, 0, 4, 2)
	body = binary.BigEndian.AppendUint64(body, uint64(len(offsets)))
	body = binary.BigEndian.AppendUint64(body, uint64(len(offsets)-1))

	return binary.BigEndian.AppendUint64(body, uint64(table))
}

// Dicts that list entries read before cost no object reads, so without a cost per entry a
// 2 MB body of 4000 dicts sharing half a million entries ran for minutes, each dict's map
// sized for all of them: an AirPlay sender could take soundtapd's memory. Such a list must
// be refused with next to nothing allocated, and a real one still parse.
//
//nolint:paralleltest // reads the process-wide allocation counter
func TestParseBplistSharedDictEntriesStayBounded(t *testing.T) {
	body := bplistSharedDicts(64, 50000)

	var before, after runtime.MemStats

	runtime.ReadMemStats(&before)

	start := time.Now()
	_, parsed := parseBplist(body)
	took := time.Since(start)

	runtime.ReadMemStats(&after)

	if parsed {
		t.Error("64 dicts of 50000 shared entries parsed: far more entries than objects")
	}

	if grown := after.TotalAlloc - before.TotalAlloc; grown > 4<<20 {
		t.Errorf("parsing allocated %d bytes for a %d byte body", grown, len(body))
	}

	if took > time.Second {
		t.Errorf("parsing took %v", took)
	}

	// The same shape at the size of a real list: a few dicts of a few entries each.
	if _, small := parseBplist(bplistSharedDicts(3, 6)); !small {
		t.Error("three dicts of six shared entries did not parse")
	}
}

// Strings are decoded once per object, so without a cost per byte 4000 objects that all point at
// one string body of 4096 UTF-16 units each decoded their own copy: close to 50 MB from a body
// of 24 KB. Such a list must be refused with next to nothing allocated, and a real one still parse.
//
//nolint:paralleltest // reads the process-wide allocation counter
func TestParseBplistSharedStringsStayBounded(t *testing.T) {
	// A UTF-16 string of 4096 units of 一, three bytes each in UTF-8.
	text := append([]byte{0x6F, 0x11, 0x10, 0x00}, bytes.Repeat([]byte{0x4E, 0x00}, 4096)...)

	body := bplistSharing(4000, text)

	var before, after runtime.MemStats

	runtime.ReadMemStats(&before)

	_, parsed := parseBplist(body)

	runtime.ReadMemStats(&after)

	if parsed {
		t.Error("4000 copies of one 4096-unit string parsed: far more text than the body holds")
	}

	if grown := after.TotalAlloc - before.TotalAlloc; grown > 4<<20 {
		t.Errorf("parsing allocated %d bytes for a %d byte body", grown, len(body))
	}

	if _, small := parseBplist(bplistSharing(3, []byte{0x55, 'T', 'i', 't', 'l', 'e'})); !small {
		t.Error("three objects sharing one short string did not parse")
	}
}

// FuzzParseBplist feeds parseBplist what an AirPlay sender may POST to /command: it must
// never panic, and a list it accepts must give back only the kinds it documents.
func FuzzParseBplist(f *testing.F) {
	for _, plistHex := range []string{copFull, copUpdate, copReplace} {
		raw, err := hex.DecodeString(plistHex)
		if err != nil {
			f.Fatal(err)
		}

		f.Add(raw)
	}

	f.Add(bplistOf([]byte{0x51, 'k'}, []byte{0xD1, 0, 1}))
	f.Add(bplistOf([]byte{0x51, 'k'}, []byte{0x41, 0xFF}, []byte{0x61, 0, 'x'}, []byte{0xD2, 0, 2, 1, 2}))
	f.Add(bplistSharedDicts(3, 6))
	f.Add(bplistSharing(3, []byte{0x55, 'T', 'i', 't', 'l', 'e'}))

	f.Fuzz(func(t *testing.T, data []byte) {
		top, parsed := parseBplist(data)
		if !parsed {
			return
		}

		// Dicts may share a dict read before, so each is checked once, not once per path.
		seen := map[uintptr]bool{}

		var check func(obj any)

		check = func(obj any) {
			switch val := obj.(type) {
			case nil:
			case string:
				if len(val) > 3*bplistMaxString { // UTF-16 to UTF-8 grows a unit to at most 3 bytes
					t.Fatalf("a string of %d bytes was kept", len(val))
				}
			case []byte:
				if len(val) > airplayart.MaxBytes {
					t.Fatalf("data of %d bytes was kept", len(val))
				}
			case map[string]any:
				ptr := reflect.ValueOf(val).Pointer()
				if seen[ptr] {
					return
				}

				seen[ptr] = true

				for _, inner := range val {
					check(inner)
				}
			default:
				t.Fatalf("parseBplist returned a %T", obj)
			}
		}

		check(top)
	})
}
