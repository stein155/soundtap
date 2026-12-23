// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package spotify

import "testing"

// FuzzReadHits feeds the reader of Spotify's search answers anything at all.
func FuzzReadHits(f *testing.F) {
	f.Add([]byte(entity(daftPunk, "Daft Punk")))
	f.Add([]byte(entity(discovery, "Discovery", str(6, num(3, 2001)))))
	f.Fuzz(func(t *testing.T, body []byte) {
		hits, err := readHits(body, kindArtist)
		if err == nil && len(hits) > searchLimit {
			t.Fatalf("%d hits", len(hits))
		}
	})
}
