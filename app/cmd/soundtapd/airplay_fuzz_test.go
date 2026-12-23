// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package main

import (
	"bufio"
	"strings"
	"testing"
)

// What an AirPlay sender's session puts in shairport-sync's metadata pipe: items around
// base64 data, the sender's volume and the track's progress. `go test` runs the seeds;
// `go test -fuzz=FuzzX ./cmd/soundtapd` searches further.

// FuzzReadAirplayItem reads the pipe item by item: whatever is in it, the reader moves on,
// never keeps more than airplayItemMax of an item, and ends at the end of the pipe.
func FuzzReadAirplayItem(f *testing.F) {
	f.Add(coreItem("minm", "Title") + coreItem("asar", "Artist"))
	f.Add(`<item><type>73736e63</type><code>70766f6c</code><length>5</length>` +
		`<data encoding="base64">LTMwLjA=</data></item>`)
	f.Add(`junk</item><item><type>x</type><code>y</code><length>99999999999</length>` +
		`<data encoding="base64">!!</data></item>`)
	f.Add(`<item><item><data>raw</data></item>` + strings.Repeat(">", 5000))
	f.Add(`<item><length>2000000</length></length><data encoding="base64">` + strings.Repeat("QUFB", 3000) +
		`</data></item>`)

	f.Fuzz(func(t *testing.T, pipe string) {
		reader := bufio.NewReader(strings.NewReader(pipe))

		for range len(pipe) + 1 {
			item, err := readAirplayItem(reader)
			if err != nil {
				return
			}

			if len(item.data) > airplayItemMax {
				t.Fatalf("an item kept %d bytes of data", len(item.data))
			}

			if item.over && len(item.data) > 0 {
				t.Fatal("an item over the limit kept its data")
			}
		}

		t.Fatalf("more items than bytes in %d bytes of pipe", len(pipe))
	})
}

// FuzzAirplayVolumePercent maps the sender's pvol payload: a level it takes is 0..100.
func FuzzAirplayVolumePercent(f *testing.F) {
	for _, seed := range []string{
		"-15.00,-25.00,-96.30,0.00", "0.00,0.00,-96.30,0.00", "-144.00,-96.30,-96.30,0.00",
		"nan,0,0,0", "+Inf", "-1e400", "0x1p-2", " -7.5 ", "",
	} {
		f.Add(seed)
	}

	f.Fuzz(func(t *testing.T, payload string) {
		if pct, ok := airplayVolumePercent(payload); ok && (pct < 0 || pct > airplayVolumeTop) {
			t.Fatalf("pvol %q gave volume %d", payload, pct)
		}
	})
}

// FuzzAirplayProgress reads a prgr payload: position and duration are never negative, and
// never more than the 32-bit RTP clock can count.
func FuzzAirplayProgress(f *testing.F) {
	for _, seed := range []string{
		"1000/45100/2646000", "4294967295/0/44100", "0/0/0", "1/2", "1/2/3/4", "-1/0/0", "1/+2/3",
	} {
		f.Add(seed)
	}

	const most = (1<<32 - 1) * 1000 / airplayRate

	f.Fuzz(func(t *testing.T, payload string) {
		pos, dur, ok := airplayProgress(payload)
		if ok && (pos < 0 || dur < 0 || pos > most || dur > most) {
			t.Fatalf("prgr %q gave %d ms of %d ms", payload, pos, dur)
		}
	})
}
