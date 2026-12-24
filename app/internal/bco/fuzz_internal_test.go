// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package bco

import (
	"strings"
	"testing"
)

// FuzzStockLog is the settings sector of Bose's BCO app as read from the bar's flash: the
// walk ends inside what was read, and a profile it takes names a network.
// `go test` runs the seeds; `go test -fuzz=FuzzStockLog ./internal/bco` searches further.
func FuzzStockLog(f *testing.F) {
	f.Add(settingsLog(0x08, kDeviceName, "Keuken", kCountry, "EU", kSSID1, "Home net", kSec1, "WPA2PSK",
		kPass1, "correct horse"))
	f.Add(settingsLog(0x08, kSSID1, "old", superseded(kSSID1), "older", kSSID1, "Home net"))
	f.Add(settingsLog(0x08)[:3])
	f.Add([]byte{0x08, 0x00, 0x0c, 0x00, 'a'})
	f.Add([]byte{})

	f.Fuzz(func(t *testing.T, sector []byte) {
		settings, done, err := walkStockLog(sector)
		if err != nil || !done {
			if settings != nil {
				t.Fatalf("settings came with done %v, err %v", done, err)
			}

			return
		}

		for leaf, value := range settings {
			if len(value) > len(sector) || strings.ContainsRune(value, 0) {
				t.Fatalf("setting %#x is %q from a sector of %d bytes", leaf, value, len(sector))
			}
		}

		profile, err := stockProfileFrom(settings)
		if err == nil && profile.SSID == "" {
			t.Fatalf("took a profile without a network: %+v", profile)
		}
	})
}

// FuzzParseMemoryDump is what the bar's shell prints for `rd`, with whatever else its
// console says in between: the bytes are whole words, and no more than the reply spells out.
func FuzzParseMemoryDump(f *testing.F) {
	data := settingsLog(0x08, kSSID1, "Home net")[:64]
	f.Add(rdOutput("rd 0x40030000 16", 0x40030000, data, -1), uint32(0x40030000))
	f.Add(rdOutput("rd 0x40030000 16", 0x40030000, data, 1), uint32(0x40030000))
	f.Add("0x40030000: 0x00000008 0x0000", uint32(0x40030000))
	f.Add("0xffffffff: 0x00000008\n0x00000003: 0x00000001", uint32(0xffffffff))
	f.Add("", uint32(0))

	f.Fuzz(func(t *testing.T, reply string, base uint32) {
		out, err := parseMemoryDump(reply, base)
		if err != nil {
			return
		}

		// A word is ten characters for four bytes.
		if len(out) == 0 || len(out)%rdWordBytes != 0 || len(out) > len(reply) {
			t.Fatalf("%d bytes from a reply of %d", len(out), len(reply))
		}
	})
}

// FuzzShellReplies is what the bar's shell and its supplicant answer over the serial line:
// a scan, a status, a network id and a network list, with echoes and redraws in between.
func FuzzShellReplies(f *testing.F) {
	for _, seed := range []string{
		"sds://>Scan Result:\r\nSSID: Home net\r\nRSSIPercent: 70\r\nEncryption: None\r\n",
		"SSID    = Home\nRSSIPercent    = 101\nWPAIE\nSSID = Home\nRSSIPercent = -5\nEncryption: WEP\n",
		"wpa_state=COMPLETED\nid=0\nssid=Home net\nbssid=00:11:22:33:44:55\nfreq=2412\nip_address=192.168.1.9\n",
		"wpa_cli ADD_NETWORK\b\b\n3\nsds://>",
		"network id / ssid / bssid / flags\n0\tHome net\tany\t[CURRENT]\n1\tHome net\tany\t\n-1\tHome net\n",
		"FAIL\n",
		"",
	} {
		f.Add(seed, "Home net")
	}

	f.Fuzz(func(t *testing.T, reply, ssid string) {
		for _, network := range parseScanResults(reply) {
			trimmed := network.SSID != "" && network.SSID == strings.TrimSpace(network.SSID)
			if !trimmed || !strings.Contains(reply, network.SSID) {
				t.Fatalf("network %+v from %q", network, reply)
			}
		}

		status := parseStatus(reply)
		if status.Linked != strings.EqualFold(status.State, "COMPLETED") {
			t.Fatalf("status %+v", status)
		}

		block, err := networkID(reply)
		if err == nil && block < 0 {
			t.Fatalf("network id %d", block)
		}

		for _, stale := range staleNetworkIDs(reply, ssid, block) {
			if stale == block {
				t.Fatalf("the network to keep, %d, is among the stale ones", block)
			}
		}

		if clean := cleanShellOutput(reply, ssid); strings.ContainsAny(clean, "\b\r") || len(clean) > len(reply) {
			t.Fatalf("cleaned %q to %q", reply, clean)
		}
	})
}
