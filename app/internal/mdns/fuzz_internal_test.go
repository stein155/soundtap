// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package mdns

import (
	"regexp"
	"testing"
	"unicode/utf8"
)

// dnsLabel is what avahi takes for a host name: one label of lowercase letters, digits and
// inner dashes.
var dnsLabel = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$`)

// FuzzNames feeds the speaker's name, as anyone on the LAN may set it, and a device id to
// the names this speaker publishes: the host label is always one valid DNS label, and the
// DNS-SD instance one label of at most 63 bytes that is still UTF-8 when the name was.
// `go test` runs the seeds; `go test -fuzz=FuzzNames ./internal/mdns` searches further.
func FuzzNames(f *testing.F) {
	for _, seed := range [][2]string{
		{"Keuken", ""},
		{"Woonkamer boven", "A0B1C2"},
		{" -_- ", ""},
		{"Zolder.", "x.y"},
		{"😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀", ""},
		{"a\u202eb", "../../etc"},
		{"ééééééééééééééééééééééééééééééééééé", "ID with spaces"},
	} {
		f.Add(seed[0], seed[1])
	}

	f.Fuzz(func(t *testing.T, name, id string) {
		for _, label := range []string{slug(name), hostLabel(name, &Service{ID: id}), hostLabel(name, nil)} {
			if !dnsLabel.MatchString(label) {
				t.Fatalf("host label %q from %q / %q is not a DNS label", label, name, id)
			}
		}

		inst := instance(name)
		if inst == "" || len(inst) > maxLabel {
			t.Fatalf("instance %q from %q", inst, name)
		}

		if utf8.ValidString(name) && !utf8.ValidString(inst) {
			t.Fatalf("instance %q from %q cut a character", inst, name)
		}
	})
}

// FuzzParseTXT reads TXT strings as another speaker on the LAN publishes them: every key
// it keeps came from a string that held it before an "=".
func FuzzParseTXT(f *testing.F) {
	f.Add([]byte("id=A0B1"), []byte("name=Keuken=2"))
	f.Add([]byte("noequals"), []byte("=empty key"))
	f.Add([]byte{}, []byte{0xff, '=', 0xfe})

	f.Fuzz(func(t *testing.T, first, second []byte) {
		for key := range parseTXT([][]byte{first, second}) {
			if !hasKey(first, key) && !hasKey(second, key) {
				t.Fatalf("key %q from %q and %q", key, first, second)
			}
		}
	})
}

// hasKey reports whether the TXT item is key=value.
func hasKey(item []byte, key string) bool {
	return len(item) > len(key) && string(item[:len(key)]) == key && item[len(key)] == '='
}
