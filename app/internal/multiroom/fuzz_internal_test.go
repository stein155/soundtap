// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package multiroom

import (
	"testing"
	"unicode"
	"unicode/utf8"

	"github.com/stein155/soundtap/app/internal/settings"
)

// FuzzCleanName is a name a device on the network gives itself: a Snapcast client, an
// AirPlay or Cast device, a Bluetooth speaker. What a row shows is valid text of at most
// NameMax characters, without control or directional characters or space at either end, and
// cleaning it again changes nothing.
func FuzzCleanName(f *testing.F) {
	for _, seed := range []string{
		"Woonkamer", " \u202eredloZ\u202c ", "a\x00b\nc", "\xff\xfe", "ë" + string(make([]byte, 80)),
	} {
		f.Add(seed)
	}

	f.Fuzz(func(t *testing.T, name string) {
		got := CleanName(name)

		if !utf8.ValidString(got) || utf8.RuneCountInString(got) > NameMax {
			t.Fatalf("CleanName(%q) = %q", name, got)
		}

		for _, r := range got {
			if unicode.IsControl(r) || settings.IsBidiControl(r) {
				t.Fatalf("CleanName(%q) = %q keeps %U", name, got, r)
			}
		}

		if again := CleanName(got); again != got {
			t.Fatalf("CleanName(%q) = %q, again %q", name, got, again)
		}
	})
}
