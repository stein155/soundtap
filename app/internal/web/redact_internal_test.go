// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package web

import (
	"encoding/json"
	"strconv"
	"strings"
	"testing"
)

// What the redactor must leave alone: addresses that say nothing about where the owner
// lives, and text that only looks like an address or a name.
func TestScrubKeepsWhatIsNotASecret(t *testing.T) {
	t.Parallel()

	red := newRedactorFrom([]secretLiteral{{value: "home", label: "<wifi-ssid-1>", word: true}})
	for _, line := range []string{
		"lease 192.168.1.42 gw 10.0.0.1 dns 172.16.0.1",
		"loopback 127.0.0.1 ::1 link fe80::1%wlan0 ula fd12:3456::1",
		"st20 tap 203.0.113.1 cgnat 100.64.0.1",
		"at 10:11:12 std::bad_alloc 2001:db8::aa:bb:cc",
		"hex dump 00:11:22:33:44:55:66:77 is not a MAC",
		"placeholder 02:00:00:00:00:07 stays",
		"not associated bssid=00:00:00:00:00:00",
		"homeDir /mnt/nv/soundtap homes",
	} {
		if got := red.scrub(line); got != line {
			t.Errorf("scrub(%q) = %q, want it unchanged", line, got)
		}
	}

	for line, want := range map[string]string{
		"joined home at 8.8.4.4":     "joined <wifi-ssid-1> at <public-ip>",
		"v6 2001:4860:4860::8888 up": "v6 <public-ip> up",
		// The speaker's own SLAAC address and prefix (ADR 0134), and a URL's bracketed host.
		"inet6 2A02:A46B:1:2:200:ff:fe00:1/64 scope global": "inet6 <public-ip>/64 scope global",
		"GET http://[2a02:a46b:1:2::5]:80/":                 "GET http://[<public-ip>]:80/",
		"doc 2001:db8:1::7":                                 "doc 2001:db8:1::7",
		"ssid       : Somebody's Network":                   "ssid       : <redacted>",
		`ssid="Somebody"`:                                   "ssid=<redacted>",
		"PSK_HEX=00ff00ff":                                  "PSK_HEX= <redacted>",
		"Associated with SSID 'Elsewhere'":                  "Associated with SSID '<redacted>'",
	} {
		if got := red.scrub(line); got != want {
			t.Errorf("scrub(%q) = %q, want %q", line, got, want)
		}
	}
}

// A secret with a quote, a backslash or an ampersand in it reaches the bundle escaped:
// health.json and version.json are JSON, and the daemon's log quotes its values. The
// escaped spelling goes as the plain one does.
func TestScrubCatchesEscapedSecrets(t *testing.T) {
	t.Parallel()

	const secret = `p&ss"w0rd\x<y>`

	red := newRedactorFrom([]secretLiteral{{value: secret, label: "<mqtt-password>", word: false}})

	asJSON, err := json.Marshal(map[string]string{"note": "broker refused " + secret})
	if err != nil {
		t.Fatal(err)
	}

	for _, text := range []string{
		string(asJSON),
		"level=WARN msg=mqtt err=" + strconv.Quote("auth "+secret),
		"plain " + secret,
	} {
		got := red.scrub(text)
		if strings.Contains(got, "w0rd") || !strings.Contains(got, "<mqtt-password>") {
			t.Errorf("scrub(%q) = %q", text, got)
		}
	}
}

// A MAC says where the owner lives: the router's BSSID is in public Wi-Fi location
// databases. Every MAC becomes a placeholder numbered within the bundle, in every spelling
// it takes, so the bundle still tells the router, the speaker and a phone apart.
func TestScrubNumbersMACAddresses(t *testing.T) {
	t.Parallel()

	red := newRedactorFrom(nil)
	red.learnDeviceID("A0F6FD112233")

	for _, testCase := range []struct{ in, want string }{
		{"device id  : A0F6FD112233", "device id  : 020000000001"},
		{
			"wlan0 link/ether a0:f6:fd:11:22:33 brd ff:ff:ff:ff:ff:ff",
			"wlan0 link/ether 02:00:00:00:00:01 brd ff:ff:ff:ff:ff:ff",
		},
		{"bssid=C8:0E:14:AA:BB:CC freq=2412", "bssid=02:00:00:00:00:02 freq=2412"},
		{"wlan0: authenticate with c8:0e:14:aa:bb:cc", "wlan0: authenticate with 02:00:00:00:00:02"},
		{"/org/bluez/hci0/dev_60_F4_45_11_22_33 connected", "/org/bluez/hci0/dev_02_00_00_00_00_03 connected"},
		{"windows 60-F4-45-11-22-33 and bare 60f445112233", "windows 02-00-00-00-00-03 and bare 020000000003"},
	} {
		if got := red.scrub(testCase.in); got != testCase.want {
			t.Errorf("scrub(%q) = %q, want %q", testCase.in, got, testCase.want)
		}
	}

	// Once scrubbed, scrubbed again: the placeholders keep their numbers.
	if got := red.scrub("02:00:00:00:00:02 020000000001"); got != "02:00:00:00:00:02 020000000001" {
		t.Errorf("a second scrub renumbered the placeholders: %q", got)
	}
}
