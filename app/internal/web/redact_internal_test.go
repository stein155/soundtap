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
		"placeholder <mac-7> stays",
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
		{"device id  : A0F6FD112233", "device id  : <mac-1>"},
		{"wlan0 link/ether a0:f6:fd:11:22:33 brd ff:ff:ff:ff:ff:ff", "wlan0 link/ether <mac-1> brd <mac-2>"},
		{"bssid=C8:0E:14:AA:BB:CC freq=2412", "bssid=<mac-3> freq=2412"},
		{"wlan0: authenticate with c8:0e:14:aa:bb:cc", "wlan0: authenticate with <mac-3>"},
		{"router MAC:C8:0E:14:AA:BB:CC", "router MAC:<mac-3>"},
		{"/org/bluez/hci0/dev_02_00_00_AB_12_34 connected", "/org/bluez/hci0/dev_<mac-4> connected"},
		{"windows 02-00-00-ab-12-34 and bare 020000ab1234", "windows <mac-4> and bare <mac-4>"},
		{"bssid=00:00:00:00:00:00", "bssid=<mac-5>"},
	} {
		if got := red.scrub(testCase.in); got != testCase.want {
			t.Errorf("scrub(%q) = %q, want %q", testCase.in, got, testCase.want)
		}
	}

	// Once scrubbed, scrubbed again: the placeholders keep their numbers.
	if got := red.scrub("<mac-3> <mac-1>"); got != "<mac-3> <mac-1>" {
		t.Errorf("a second scrub renumbered the placeholders: %q", got)
	}
}

// An EUI-64 interface identifier is the MAC spelled inside an IPv6 address: avahi logs
// the link-local one at every start. It gets that MAC's placeholder.
func TestScrubNumbersMACInIPv6InterfaceID(t *testing.T) {
	t.Parallel()

	red := newRedactorFrom(nil)
	red.learnDeviceID("A0F6FD112233")

	for _, testCase := range []struct{ in, want string }{
		{
			"avahi-daemon[612]: Registering new address record for fe80::a2f6:fdff:fe11:2233 on wlan0.*.",
			"avahi-daemon[612]: Registering new address record for fe80::<mac-1> on wlan0.*.",
		},
		{
			"Joining mDNS multicast group on interface wlan0.IPv6 with address FE80::A2F6:FDFF:FE11:2233.",
			"Joining mDNS multicast group on interface wlan0.IPv6 with address FE80::<mac-1>.",
		},
		{"inet6 fe80::ca0e:14ff:feaa:bbcc%wlan0/64", "inet6 fe80::<mac-2>%wlan0/64"},
		{"router c8:0e:14:aa:bb:cc", "router <mac-2>"},
		{"ula fd12:3456:0:1:ca0e:14ff:feaa:bbcc up", "ula fd12:3456:0:1:<mac-2> up"},
		{"neighbour fe80::ff:fe00:1 lladdr", "neighbour fe80::<mac-3> lladdr"},
		{"slaac 2a02:a46b:1:2:a2f6:fdff:fe11:2233 up", "slaac <public-ip> up"},
		{"not eui-64: fe80::1 fe80::a2f6:fdff:1122:3344", "not eui-64: fe80::1 fe80::a2f6:fdff:1122:3344"},
	} {
		if got := red.scrub(testCase.in); got != testCase.want {
			t.Errorf("scrub(%q) = %q, want %q", testCase.in, got, testCase.want)
		}
	}
}
