// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package wifi

import (
	"slices"
	"strings"
	"testing"
)

// FuzzRecord is a network as the setup page or POST /api/wifi hands it over, after the checks
// it passes there. What wifi.conf and the known list keep reads back the same, and joins the
// network by the name it was given.
func FuzzRecord(f *testing.F) {
	f.Add("Thuis", "", "geheim123")
	f.Add("Thuis = gast", "wep", "0123456789")
	f.Add("café ☕", "", strings.Repeat("ab", 32))
	f.Add("open", "none", "")
	f.Add("- -", "wep", "abcde")

	f.Fuzz(func(t *testing.T, ssid, security, psk string) {
		control := func(r rune) bool { return r < ' ' }
		if ssid == "" || len(ssid) > 32 || strings.IndexFunc(ssid, control) >= 0 {
			return
		}

		switch security {
		case "none":
			if psk != "" {
				return
			}
		case "":
			passphrase := len(psk) >= minPassphrase && len(psk) <= maxPassphrase && strings.IndexFunc(psk, control) < 0
			if !IsHexPSK(psk) && !passphrase {
				return
			}
		case SecurityWEP:
			if !IsWEPKey(psk) {
				return
			}
		default:
			return
		}

		rec := NewRecord(ssid, security, psk)

		if got := ParseConf(ConfBytes(rec)); got != rec {
			t.Fatalf("wifi.conf gave back %+v, not %+v", got, rec)
		}

		if got := ParseKnown([]byte(rec.Line() + "\n")); !slices.Equal(got, []Record{rec}) {
			t.Fatalf("known list gave back %+v, not %+v", got, rec)
		}

		joined, err := decode(rec)
		if err != nil || joined.ssid != ssid {
			t.Fatalf("decode(%+v) = %q, %v", rec, joined.ssid, err)
		}
	})
}
