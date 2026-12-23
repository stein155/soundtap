// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package tunein

import (
	"strings"
	"testing"
	"unicode"
)

// FuzzPlaylistEntries feeds playlistEntries a .pls or .m3u from any web server a station
// URL names: it must never panic, and every entry it gives back is one absolute http(s)
// URL on its own line, with no space around it. A lone CR is not a line break to the
// scanner, so it may stay inside an entry. `go test` runs the seeds;
// `go test -fuzz=FuzzPlaylistEntries ./internal/tunein` searches further.
func FuzzPlaylistEntries(f *testing.F) {
	for _, seed := range []string{
		"[playlist]\nNumberOfEntries=2\nFile1=http://a.example/live\nTitle1=A\nFile2=https://b.example/x\n",
		"#EXTM3U\n#EXTINF:-1,Station\nhttp://a.example/stream.mp3\r\n",
		"file1 = HTTP://upper.example\n FILE2=https://b.example/\x00\n",
		"#EXTM3U\n#EXT-X-STREAM-INF:BANDWIDTH=1\nchunk.m3u8\n",
		"File1=\nFile2=ftp://x\n=http://y\nhttp://\n",
		strings.Repeat("x", maxPlaylist) + "\nhttp://after.example\n",
	} {
		f.Add(seed)
	}

	f.Fuzz(func(t *testing.T, list string) {
		urls, _ := playlistEntries(strings.NewReader(list))
		for _, entry := range urls {
			if !strings.HasPrefix(entry, "http://") && !strings.HasPrefix(entry, "https://") {
				t.Fatalf("entry %q of %q is not http(s)", entry, list)
			}

			if strings.Contains(entry, "\n") || strings.TrimFunc(entry, unicode.IsSpace) != entry {
				t.Fatalf("entry %q of %q carries a line break or spaces around it", entry, list)
			}
		}
	})
}
