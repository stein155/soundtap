// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package web

import (
	"encoding/json"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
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
		// A custom station's listen key as its whole query.
		`play station="http://p.ex/hi?f00dcafe1234beef5678"`: `play station="http://p.ex/hi?<redacted>"`,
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

// A peer's id and serial are redacted without the redactor having learned them: bare,
// in either case, in host names, in avahi lines, with and without separators, EUI-64.
func TestScrubCatchesUnlearnedIDs(t *testing.T) {
	t.Parallel()

	red := newRedactorFrom(nil)

	text := strings.Join([]string{
		`peer       : 020000000A01 "Woonkamer" 192.0.2.125:80`,
		`peer       : 020000000a01 again`,
		`local id   : soundtap-SERIAL0000000000A`,
		`browse     : peer: Keuken on wlan0 (soundtap-SERIAL0000000000a.local 192.0.2.108:80)`,
		`avahi-daemon[411]: Changing host name to 'soundtap-SERIAL0000000000B'.`,
		`avahi-daemon[411]: Host name is SoundTouch-SERIAL0000000000B.local.`,
		`peer       : 02:00:00:00:0A:01 and 02-00-00-00-0a-01`,
		`inet6 fe80::ff:fe00:a01/64`,
		`soundtap-netfail.log soundtap-root 20261204123456 capeff 00000000000034e0`,
	}, "\n")

	got := red.scrub(text)

	for _, leak := range []string{"020000000A01", "SERIAL0000000000A", "SERIAL0000000000B", "0a01"} {
		if strings.Contains(strings.ToLower(got), strings.ToLower(leak)) {
			t.Errorf("scrub left %q in:\n%s", leak, got)
		}
	}

	for _, keep := range []string{"soundtap-netfail.log", "soundtap-root", "20261204123456", "00000000000034e0"} {
		if !strings.Contains(got, keep) {
			t.Errorf("scrub mangled %q in:\n%s", keep, got)
		}
	}

	// One id, one placeholder, in whatever spelling.
	for label, want := range map[string]int{"<mac-1>": 5, "<serial-1>": 2, "<serial-2>": 2} {
		if n := strings.Count(got, label); n != want {
			t.Errorf("%s %d times, want %d:\n%s", label, n, want, got)
		}
	}
}

// An ST10's serial has a letter that is not hex (P), bare, in a peer line and learned as
// the speaker's own id; a UUID keeps its last group; a JWT and TuneIn's query go.
func TestScrubSerialLettersUUIDsAndTokens(t *testing.T) {
	t.Parallel()

	red := newRedactorFrom(nil)
	red.learnDeviceID("SERIAL000000P000C")

	const uuid = "3f2b8c1e-91a4-4d3b-8e57-0a1b2c3d4e5f"

	got := red.scrub(strings.Join([]string{
		`peer       : SERIAL000000P000C "Werkkamer" 192.0.2.135:80`,
		`peer       : SERIAL000000p000c again`,
		`boot id    : ` + uuid,
		`udn uuid:` + uuid,
		`GET /x?dist=tunein&partnerId=ZqL8MhPA&partnertok=eyJhbGciOiJIUzI1NiJ9.eyJ0cnVzdGVkIjp0cnVlfQ.c2ln` +
			`&serial=SERIAL000000P000C&TGT=TuneIn`,
		`jwt eyJhbGciOiJIUzI1NiJ9.eyJzdWIiOiJ4In0.abc_-123 end`,
		`jwt2 eyJhbGciOiJIUzI1NiJ9.eyJzdWIiOiJ4In0.abcdef-a1b2c3d4e5f6-TAIL end`,
	}, "\n"))

	leaks := []string{"SERIAL000000P000C", "000000P000", "partnerId=Zq", "eyJ", "ZqL8MhPA", "abcdef", "TAIL"}
	for _, leak := range leaks {
		if strings.Contains(got, leak) {
			t.Errorf("scrub left %q in:\n%s", leak, got)
		}
	}

	if n := strings.Count(got, uuid); n != 2 {
		t.Errorf("uuid kept %d times, want 2:\n%s", n, got)
	}

	if n := strings.Count(got, "<serial-1>"); n != 2 {
		t.Errorf("<serial-1> %d times, want 2:\n%s", n, got)
	}

	if !strings.Contains(got, "dist=tunein") || !strings.Contains(got, "TGT=TuneIn") {
		t.Errorf("scrub mangled the plain parameters:\n%s", got)
	}
}

func TestScrubNumericSerial(t *testing.T) {
	t.Parallel()

	red := newRedactorFrom(nil)

	const ordinary = "counter: 123456789 seconds: 1700000000 millis: 1700000000000 " +
		"version: 1.2.3 ip: 127.0.0.1 port: 8080 volume: 3"

	got := red.scrub("serial: 12345678901234567 " + ordinary)

	if strings.Contains(got, "12345678901234567") || !strings.Contains(got, ordinary) {
		t.Fatalf("unexpected redaction: %s", got)
	}
}

// The device id is a hardware MAC. Under an all-digit OUI it is twelve digits, which the
// bare-id scan keeps as a counter; the speaker's own id goes anyway.
func TestScrubNumericDeviceID(t *testing.T) {
	t.Parallel()

	red := newRedactorFrom(nil)
	red.learnDeviceID("001830123456")

	got := red.scrub("device id: 001830123456 uptime: 123456789012")
	if got != "device id: <mac-1> uptime: 123456789012" {
		t.Fatalf("unexpected redaction: %s", got)
	}
}

// A default speaker name ends in the last six hex digits of the speaker's MAC, in every
// spelling it takes: init.d's, soundtapd's fallback and the app's, the host name, mDNS and
// a URL. The tail goes; a name somebody chose stays.
func TestScrubDefaultNameMACTail(t *testing.T) {
	t.Parallel()

	red := newRedactorFrom(nil)

	text := strings.Join([]string{
		`level=WARN msg="serial unavailable; using default speaker name" name=SoundTap-ST300-a1b2c3`,
		`"name":"SoundTap ST10 C3D411"`,
		`dhcp hostname soundtap-st300-A1B2C3`,
		`avahi: SoundTap\032WLA\032D4E5F6._soundtouch._tcp.local`,
		`GET /setup?name=SoundTap%20ST20%20abcdef`,
		`name=SoundTap-PORTABLE-0a0b0c host soundtap-st30-0A0B0C`,
		`"name":"SoundTap SA-5 112233"`,
	}, "\n")

	got := red.scrub(text)

	for _, leak := range []string{"a1b2c3", "c3d411", "d4e5f6", "abcdef", "0a0b0c", "112233"} {
		if strings.Contains(strings.ToLower(got), leak) {
			t.Errorf("scrub left %q in:\n%s", leak, got)
		}
	}

	tails := map[string]int{
		"<mac-tail-1>": 2, "<mac-tail-2>": 1, "<mac-tail-3>": 1, "<mac-tail-4>": 1,
		"<mac-tail-5>": 2, "<mac-tail-6>": 1,
	}
	for label, want := range tails {
		if n := strings.Count(got, label); n != want {
			t.Errorf("%s %d times, want %d:\n%s", label, n, want, got)
		}
	}

	for _, line := range []string{
		"name=SoundTap Kitchen", "name=SoundTap ST10 Keuken", "name=SoundTap Living Room 2",
		"SoundTap-0.1.0-alpha.36.stu", "SoundTap-Core-0.1.0-alpha.22.stu",
	} {
		if got := red.scrub(line); got != line {
			t.Errorf("scrub(%q) = %q, want it unchanged", line, got)
		}
	}
}

// A phone's or a computer's mDNS host name is its owner's: Apple names it after them
// ("iPhone-van-Jan", "Jans-MacBook-Pro"). Wherever a line names one, it gets a numbered
// placeholder; a speaker's host stays.
func TestScrubNumbersPersonalDeviceHosts(t *testing.T) {
	t.Parallel()

	red := newRedactorFrom(nil)

	got := red.scrub(strings.Join([]string{
		"browse     : 12:57:52 ignored: no id in TXT: rnzeroconf-4A6A8551 on wlan0 " +
			"(iPhone-van-Jan.local 192.168.1.5:63430)",
		"browse     : 12:58:06 ignored: no id in TXT: rnzeroconf-F1EB4732 on wlan0 " +
			"(iphone-van-jan.local 192.168.1.5:63432)",
		"resolved Jans-MacBook-Pro.local, Annes-iPad.local and iPhone-de-Marie.local",
		"also Pieters-Mac.local, host_Kees-iPhone.local and Jürgens-iPhone.local",
		"speaker werkkamer.local 192.168.1.7 and soundtap.local",
	}, "\n"))

	for _, leak := range []string{"Jan", "jan", "Anne", "Marie", "Pieter", "Kees", "Jürgen"} {
		if strings.Contains(got, leak) {
			t.Errorf("scrub left %q in:\n%s", leak, got)
		}
	}

	for label, want := range map[string]int{
		"<device-1>.local": 2, "<device-2>.local": 1, "<device-3>.local": 1, "<device-4>.local": 1,
		"<device-5>.local": 1, "<device-6>.local": 1, "<device-7>.local": 1,
		"werkkamer.local": 1, "soundtap.local": 1,
	} {
		if n := strings.Count(got, label); n != want {
			t.Errorf("%s %d times, want %d:\n%s", label, n, want, got)
		}
	}
}

// bluetoothctl names a device after its owner in its prompt and in its [NEW] and [DEL] lines.
// Older firmware wrote those into the log, and init keeps the logs of the last three boots.
func TestScrubBluetoothctlDeviceNames(t *testing.T) {
	t.Parallel()

	red := newRedactorFrom(nil)

	got := red.scrub(strings.Join([]string{
		"[bt] pairing list full: forgetting AA:BB:CC:DD:EE:01",
		"[DEL] Device AA:BB:CC:DD:EE:01 iPhone van Jan",
		"\x1b[0;94m[bluetoothctl]> \x1b[0m        [Annes Galaxy]> menu player",
		"[Pieters JBL]# pause",
		"[NEW] Device AA:BB:CC:DD:EE:02 Telefoon van Kees",
		"[CHG] Device AA:BB:CC:DD:EE:02 Alias: Marie",
		"[CHG] Device AA:BB:CC:DD:EE:02 Connected: yes",
		"[bluetooth]# quit",
		// On a speaker the tags are coloured; syslogd writes the escape as ^[.
		"[\x1b[0;91mDEL\x1b[0m] Device AA:BB:CC:DD:EE:03 Galaxy van Ruud",
		"[^[[0;93mCHG^[[0m] Device AA:BB:CC:DD:EE:04 Name: Pixel van Sanne",
	}, "\n"))

	for _, leak := range []string{"Jan", "Anne", "Pieter", "Kees", "Marie", "Ruud", "Sanne"} {
		if strings.Contains(got, leak) {
			t.Errorf("scrub left %q in:\n%s", leak, got)
		}
	}

	for _, kept := range []string{
		"forgetting <mac-1>", "[DEL] Device <mac-1> <bt-name>", "[bluetoothctl]> ", "[<bt-name>]> menu player",
		"[<bt-name>]# pause", "Device <mac-2> Connected: yes", "[bluetooth]# quit",
		"Device <mac-3> <bt-name>", "Device <mac-4> Name: <bt-name>",
	} {
		if !strings.Contains(got, kept) {
			t.Errorf("scrub lost %q:\n%s", kept, got)
		}
	}
}

// A Cast device's id is its own for good, as a serial is: an output's log lines name it.
func TestScrubNumbersCastDeviceIDs(t *testing.T) {
	t.Parallel()

	red := newRedactorFrom(nil)

	got := red.scrub(strings.Join([]string{
		`msg="output plays along" comp=outputs id=cast-0f66a93428255ab5b94b19ef157648b5`,
		`msg="output does not answer" comp=outputs id=cast-0F66A93428255AB5B94B19EF157648B5 err="connect: refused"`,
		`msg="sleep timer: device volume not given back" device=cast-5b76230d4f8546c1ba93fb470055978b`,
		`msg="cast-receiver ready"`,
	}, "\n"))

	for _, leak := range []string{"0f66a934", "0F66A934", "5b76230d"} {
		if strings.Contains(got, leak) {
			t.Errorf("scrub left %q in:\n%s", leak, got)
		}
	}

	for label, want := range map[string]int{"cast-<serial-1>": 2, "cast-<serial-2>": 1, "cast-receiver": 1} {
		if n := strings.Count(got, label); n != want {
			t.Errorf("%s %d times, want %d:\n%s", label, n, want, got)
		}
	}
}

// Older firmware logged a private feed's address and its episodes' as they were, with the
// subscriber's token in the query; the logs of the last three boots stay on the speaker.
func TestScrubPodcastQueries(t *testing.T) {
	t.Parallel()

	got := newRedactorFrom(nil).scrub(strings.Join([]string{
		`msg="podcast feed not read" feed="https://f.example/a.xml?private=s3cr3t1" err="feed: request: ` +
			`Get \"https://f.example/a.xml?private=s3cr3t1\": dial tcp: lookup f.example: no such host"`,
		`msg="podcast did not start" feed=https://f.example/b.xml?s=s3cr3t2 pick=new err="unread"`,
		`msg=play src=UPNP decoder=ffmpeg url=https://cdn.example/e.mp3?subscriber=s3cr3t3 vol=10`,
		`msg="no stream url" src=UPNP loc=https://f.example/e.mp3?u=s3cr3t4 err="episode: status 404"`,
		`msg=play src=TUNEIN decoder=ffmpeg url=https://radio.example/live?type=aac vol=10`,
	}, "\n"))

	if strings.Contains(got, "s3cr3t") {
		t.Errorf("scrub left a token in:\n%s", got)
	}

	for _, kept := range []string{
		"https://f.example/a.xml?<redacted>", "https://cdn.example/e.mp3?<redacted>",
		"https://radio.example/live?type=aac",
	} {
		if !strings.Contains(got, kept) {
			t.Errorf("scrub lost %q:\n%s", kept, got)
		}
	}
}

// A learned id is replaced wherever it stands alone, also after an underscore and also
// when the factory serial has punctuation in it; a longer run that holds it stays.
func TestScrubLearnedIDBoundaries(t *testing.T) {
	t.Parallel()

	red := newRedactorFrom(nil)
	red.learnID("077932-Z7340.18")
	red.learnID("001830445566")

	got := red.scrub("serial 077932-Z7340.18 speaker_001830445566 run x001830445566 9001830445566")
	want := "serial <serial-1> speaker_<mac-1> run x001830445566 9001830445566"

	if got != want {
		t.Errorf("scrub = %q, want %q", got, want)
	}
}

// A paired client is named by whoever paired it, often after its owner ("Anna's laptop"):
// the support bundle says which client did what without the name, here and in a log line.
func TestSupportBundleMasksAPairedClientsName(t *testing.T) {
	t.Parallel()

	srv, _ := outputsServer(&fakeMultiroom{})
	srv.pairs = openPairedClients(filepath.Join(t.TempDir(), pairedClientsFile))

	for _, name := range []string{"Anna's laptop", "Huiskamer hub"} {
		_, _, err := srv.pairs.add(name, time.Now())
		if err != nil {
			t.Fatal(err)
		}
	}

	var bundle strings.Builder

	srv.writeDebugPairedClients(&bundle)
	bundle.WriteString("[api] paired client Huiskamer hub\n")

	text := srv.newRedactor(t.Context()).scrub(bundle.String())
	if strings.Contains(text, "Anna") || strings.Contains(text, "Huiskamer") ||
		!strings.Contains(text, "<client-name-1>") || !strings.Contains(text, "<client-name-2>") {
		t.Fatalf("support bundle paired clients:\n%s", text)
	}
}

// TestSupportBundleKeepsWordsThatAShortClientNameMatches pairs clients named like
// words the logs use: the list still hides them, and the logs keep those words.
func TestSupportBundleKeepsWordsThatAShortClientNameMatches(t *testing.T) {
	t.Parallel()

	srv, _ := outputsServer(&fakeMultiroom{})
	srv.pairs = openPairedClients(filepath.Join(t.TempDir(), pairedClientsFile))

	for _, name := range []string{"api", "Bob"} {
		_, _, err := srv.pairs.add(name, time.Now())
		if err != nil {
			t.Fatal(err)
		}
	}

	var bundle strings.Builder

	srv.writeDebugPairedClients(&bundle)
	bundle.WriteString("[api] GET /api/settings 200\n")

	text := srv.newRedactor(t.Context()).scrub(bundle.String())
	if strings.Contains(text, `api paired`) || strings.Contains(text, "Bob") ||
		!strings.Contains(text, "[api] GET /api/settings 200") ||
		!strings.Contains(text, "<client-name-1>") || !strings.Contains(text, "<client-name-2>") {
		t.Fatalf("support bundle with short client names:\n%s", text)
	}
}
