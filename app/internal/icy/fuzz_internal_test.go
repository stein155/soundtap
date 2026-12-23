// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package icy

import (
	"strings"
	"testing"
	"unicode/utf8"
)

// FuzzParseStreamTitle feeds it a radio station's metadata block: whatever the station
// sends, the title shown is valid UTF-8. `go test` runs the seeds;
// `go test -fuzz=FuzzParseStreamTitle ./internal/icy` searches further.
func FuzzParseStreamTitle(f *testing.F) {
	for _, seed := range []string{
		"StreamTitle='Artist - Title';StreamUrl='http://x';",
		"StreamTitle='Guns N\x92 Roses - Sweet Child O' Mine'\x00\x00",
		"StreamTitle='commercial-in';",
		"StreamTitle='",
		"StreamTitle=''';",
		"\xff\xfeStreamTitle='\xe9t\xe9';",
	} {
		f.Add(seed)
	}

	f.Fuzz(func(t *testing.T, meta string) {
		if title := parseStreamTitle(meta); !utf8.ValidString(title) {
			t.Fatalf("title %q from %q is not UTF-8", title, meta)
		}
	})
}

// FuzzSplitArtistTitle splits what a station names as playing: both halves come out of
// the title as it was, trimmed, and a title with no " - " has no artist.
func FuzzSplitArtistTitle(f *testing.F) {
	for _, seed := range []string{
		"Artist - Title", "Title - ARTIST", "Kendrick Lamar - HUMBLE.", " - ", "A - B - C", "NO SEPARATOR",
		"\xe9 - \xff", "ÉÉ - éé",
	} {
		f.Add(seed)
	}

	f.Fuzz(func(t *testing.T, streamTitle string) {
		artist, title := SplitArtistTitle(streamTitle)

		for _, half := range []string{artist, title} {
			if strings.TrimSpace(half) != half || !strings.Contains(streamTitle, half) {
				t.Fatalf("%q split into %q / %q", streamTitle, artist, title)
			}
		}

		if !strings.Contains(strings.TrimSpace(streamTitle), " - ") && artist != "" {
			t.Fatalf("%q has no separator but artist %q", streamTitle, artist)
		}
	})
}
