// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package mdns

import (
	"net"
	"strings"
	"testing"
	"unicode/utf8"
)

func lan(addr net.IP) bool {
	return addr.Equal(net.IPv4(192, 168, 2, 27)) || addr.Equal(net.IPv4(192, 168, 2, 7))
}

func res(host, addr string, txt ...string) resolved {
	items := make([][]byte, len(txt))
	for i, s := range txt {
		items[i] = []byte(s)
	}

	return resolved{host: host, ip: net.ParseIP(addr).To4(), port: 80, txt: parseTXT(items)}
}

// Two instances with one id are one speaker: the one whose record came last. The periodic
// report must not name the other, or the list alternates between the two names.
func TestTableListsASpeakerOncePerID(t *testing.T) {
	t.Parallel()

	tab := newTable("me")
	tab.resolved("wlan0", "Keuken", res("k.local", "192.168.2.27", "id=abc", "name=Keuken"), lan)
	tab.resolved("wlan0", "Bar", res("k.local", "192.168.2.27", "id=abc", "name=Bar"), lan)

	for range 50 { // the table is a map: its order differs from one walk to the next
		if all := tab.all(); len(all) != 1 || all[0].Name != "Bar" {
			t.Fatalf("all = %+v, want only Bar", all)
		}
	}

	if gone := tab.removed("wlan0", "Keuken"); gone != nil {
		t.Fatalf("the old instance's end reported %+v", gone)
	}

	if all := tab.all(); len(all) != 1 || all[0].Name != "Bar" {
		t.Fatalf("all = %+v, want only Bar", all)
	}

	// The other way round: the newest instance ends while an older one is still announced.
	// The speaker is still there, under the name that is left.
	tab = newTable("me")
	tab.resolved("wlan0", "Keuken", res("k.local", "192.168.2.27", "id=abc", "name=Keuken"), lan)
	tab.resolved("wlan0", "Bar", res("k.local", "192.168.2.27", "id=abc", "name=Bar"), lan)

	got := tab.removed("wlan0", "Bar")
	if len(got) != 1 || got[0].Departure || got[0].Name != "Keuken" {
		t.Fatalf("the newest instance's end reported %+v, want Keuken, not departed", got)
	}

	got = tab.removed("wlan0", "Keuken")
	if len(got) != 1 || !got[0].Departure || got[0].ID != "abc" || len(tab.all()) != 0 {
		t.Fatalf("the last instance's end reported %+v, table %+v", got, tab.all())
	}
}

// A new browser is told what avahi has in no order. The instance that appeared last under
// the browser before it is still the speaker's, whichever comes first now, and a name that
// was never seen is newer than both.
func TestTableKeepsTheNewestInstanceOverANewBrowser(t *testing.T) {
	t.Parallel()

	keuken := res("k.local", "192.168.2.27", "id=abc", "name=Keuken")
	bar := res("k.local", "192.168.2.27", "id=abc", "name=Bar")

	tab := newTable("me")
	tab.resolved("wlan0", "Keuken", keuken, lan)
	tab.resolved("wlan0", "Bar", bar, lan)

	for _, order := range [][]string{{"Bar", "Keuken"}, {"Keuken", "Bar"}} {
		tab.reset()

		for _, inst := range order {
			if inst == "Bar" {
				tab.resolved("wlan0", inst, bar, lan)
			} else if got := tab.resolved("wlan0", inst, keuken, lan); got != nil && len(tab.known) == 2 {
				t.Fatalf("%v: the old instance, coming last, was reported: %+v", order, got)
			}
		}

		if all := tab.all(); len(all) != 1 || all[0].Name != "Bar" {
			t.Fatalf("%v: all = %+v, want only Bar", order, all)
		}
	}

	got := tab.resolved("wlan0", "Tuin", res("k.local", "192.168.2.27", "id=abc", "name=Tuin"), lan)
	if all := tab.all(); len(got) != 1 || len(all) != 1 || all[0].Name != "Tuin" {
		t.Fatalf("a third name: reported %+v, all = %+v, want only Tuin", got, all)
	}
}

// One id at two addresses is not one speaker to the table: both are listed, so that the
// device list goes on hearing of the address that holds the id and can refuse the other.
func TestTableListsAnIDAtTwoAddressesTwice(t *testing.T) {
	t.Parallel()

	tab := newTable("me")
	tab.resolved("wlan0", "Keuken", res("k.local", "192.168.2.27", "id=abc"), lan)

	if got := tab.resolved("wlan0", "Other", res("o.local", "192.168.2.7", "id=abc"), lan); len(got) != 1 {
		t.Fatalf("the second address reported %+v", got)
	}

	if all := tab.all(); len(all) != 2 {
		t.Fatalf("all = %+v, want both addresses", all)
	}

	got := tab.removed("wlan0", "Other")
	if len(got) != 1 || !got[0].Departure || got[0].IP.String() != "192.168.2.7" {
		t.Fatalf("the second address's end reported %+v", got)
	}

	if all := tab.all(); len(all) != 1 || all[0].IP.String() != "192.168.2.27" {
		t.Fatalf("all = %+v, want the first address", all)
	}
}

// An instance on two interfaces that turns into another speaker leaves the one it was on
// both, and the speaker it was is listed again under the instance that still carries it.
func TestTableFollowsAnInstanceThatChangesItsID(t *testing.T) {
	t.Parallel()

	tab := newTable("me")
	tab.resolved("wlan0", "Keuken", res("k.local", "192.168.2.27", "id=abc", "name=Keuken"), lan)
	tab.resolved("wlan0", "Bar", res("k.local", "192.168.2.27", "id=abc", "name=Bar"), lan)
	tab.resolved("usb0", "Bar", res("k.local", "192.168.2.27", "id=abc", "name=Bar"), lan)

	other := res("k.local", "192.168.2.27", "id=xyz", "name=Bar")

	if got := tab.resolved("wlan0", "Bar", other, lan); len(got) != 1 || got[0].ID != "xyz" {
		t.Fatalf("the first interface's change reported %+v", got)
	}

	got := tab.resolved("usb0", "Bar", other, lan)
	if len(got) != 2 || got[0].ID != "abc" || got[0].Name != "Keuken" || got[0].Departure || got[1].ID != "xyz" {
		t.Fatalf("the second interface's change reported %+v, want Keuken for abc, then xyz", got)
	}

	if all := tab.all(); len(all) != 2 {
		t.Fatalf("all = %+v, want abc as Keuken and xyz as Bar", all)
	}

	got = tab.removed("wlan0", "Keuken")
	if len(got) != 1 || !got[0].Departure || got[0].ID != "abc" {
		t.Fatalf("the end of abc's last instance reported %+v", got)
	}
}

// An instance whose address changes is not said to have departed from the old one: any host
// can answer for an instance's records, and the departure would free the id it holds in the
// device list for that host to take.
func TestTableSaysNoDepartureForAChangedAddress(t *testing.T) {
	t.Parallel()

	tab := newTable("me")
	tab.resolved("wlan0", "Keuken", res("k.local", "192.168.2.27", "id=abc"), lan)

	got := tab.resolved("wlan0", "Keuken", res("k.local", "192.168.2.7", "id=abc"), lan)
	if len(got) != 1 || got[0].Departure || got[0].IP.String() != "192.168.2.7" {
		t.Fatalf("the changed address reported %+v, want only the new address", got)
	}

	if got = tab.resolved("wlan0", "Keuken", res("k.local", "192.168.2.7", "id=xyz"), lan); len(got) != 1 ||
		got[0].Departure || got[0].ID != "xyz" {
		t.Fatalf("the changed id reported %+v, want only the new id", got)
	}
}

// A speaker renamed back to a name it had is newest under that name: the name's place in
// the order went with the instance when it ended.
func TestTableTakesANameThatComesBackAsNew(t *testing.T) {
	t.Parallel()

	keuken := res("k.local", "192.168.2.27", "id=abc", "name=Keuken")
	bar := res("k.local", "192.168.2.27", "id=abc", "name=Bar")

	tab := newTable("me")
	tab.resolved("wlan0", "Bar", bar, lan)
	tab.resolved("wlan0", "Keuken", keuken, lan)
	tab.reset()
	tab.resolved("wlan0", "Bar", bar, lan)
	tab.resolved("wlan0", "Keuken", keuken, lan)
	tab.removed("wlan0", "Bar")

	got := tab.resolved("wlan0", "Bar", bar, lan)
	if all := tab.all(); len(got) != 1 || len(all) != 1 || all[0].Name != "Bar" {
		t.Fatalf("the name that came back: reported %+v, all = %+v, want only Bar", got, all)
	}
}

// A speaker on two interfaces, then its departure.
func TestTableFollowsAvahi(t *testing.T) {
	t.Parallel()

	tab := newTable("me")

	got := tab.resolved("wlan0", "Keuken #2", res("keuken-2.local", "192.168.2.27",
		"id=abc", "name=Keuken", "model=ST20", "fw=0.1.0", "api=1"), lan)
	if len(got) != 1 {
		t.Fatalf("resolved instance gave %v", got)
	}

	p := got[0]
	if p.Instance != "Keuken #2" || p.Host != "keuken-2.local" || p.IP.String() != "192.168.2.27" ||
		p.Port != 80 || p.ID != "abc" || p.Name != "Keuken" || p.Model != "ST20" || p.Firmware != "0.1.0" ||
		p.API != 1 {
		t.Fatalf("peer = %+v", p)
	}

	tab.resolved("usb0", "Keuken #2", res("keuken-2.local", "192.168.2.27", "id=abc"), lan)

	if gone := tab.removed("usb0", "Keuken #2"); gone != nil {
		t.Fatalf("gone from one of two interfaces reported %v", gone)
	}

	if all := tab.all(); len(all) != 1 {
		t.Fatalf("all = %v", all)
	}

	got = tab.removed("wlan0", "Keuken #2")
	if len(got) != 1 || !got[0].Departure || got[0].ID != "abc" {
		t.Fatalf("departure = %v", got)
	}

	if len(tab.all()) != 0 {
		t.Fatal("departed peer still known")
	}
}

func TestTableRefusesWhatItMustNotProxyTo(t *testing.T) {
	t.Parallel()

	tab := newTable("me")
	for _, entry := range []struct {
		inst string
		r    resolved
	}{
		{"Self", res("self.local", "192.168.2.27", "id=me")},       // this speaker
		{"Router", res("r.local", "192.168.2.1", "id=x")},          // not on-link per lan()
		{"Loop", res("l.local", "127.0.0.1", "id=y")},              // loopback
		{"NoID", res("n.local", "192.168.2.7", "model=ST10")},      // no id
		{"NoAddress", res("s.local", "fe80::1", "id=z")},           // no IPv4 address
		{"Garbage", res("g.local", "192.168.2.7", "id", "=x", "")}, // no id=… among the strings
	} {
		if got := tab.resolved("wlan0", entry.inst, entry.r, lan); got != nil {
			t.Errorf("%s gave %v", entry.inst, got)
		}
	}

	for i := range maxPeers + 5 {
		inst := "Flood" + string(rune('A'+i%26)) + string(rune('a'+i/26))
		tab.resolved("wlan0", inst, res("f.local", "192.168.2.7", "id=f"), lan)
	}

	if len(tab.known) != maxPeers {
		t.Fatalf("table grew to %d, cap %d", len(tab.known), maxPeers)
	}
}

// Recent says why a peer is or is not listed, for a speaker with no shell.
func TestTableSaysWhatEachEventDid(t *testing.T) {
	t.Parallel()

	tab := newTable("me")
	yes := func(net.IP) bool { return true }

	off := func(net.IP) bool { return false }
	for _, entry := range []struct {
		inst   string
		r      resolved
		usable func(net.IP) bool
		want   string
	}{
		{"Keuken", res("keuken.local", "192.168.2.27", "id=abc"), yes, "peer"},
		{"Zolder", res("zolder.local", "192.168.7.2", "id=def"), off, "ignored: address not on a local network"},
		{"Self", res("self.local", "192.168.2.9", "id=me"), yes, "ignored: this speaker"},
		{"Anon", res("anon.local", "192.168.2.8", "name=x"), yes, "ignored: no id in TXT"},
	} {
		tab.resolved("wlan0", entry.inst, entry.r, entry.usable)

		if tab.why != entry.want {
			t.Errorf("%s: why = %q, want %q", entry.inst, tab.why, entry.want)
		}
	}

	for _, entry := range []struct{ iface, inst, want string }{
		{"wlan0", "Keuken", "departed"},
		{"wlan0", "Keuken", "gone, was not known"},
	} {
		tab.removed(entry.iface, entry.inst)

		if tab.why != entry.want {
			t.Errorf("remove %s: why = %q, want %q", entry.inst, tab.why, entry.want)
		}
	}
}

func TestTXTRecordAndParse(t *testing.T) {
	t.Parallel()

	txt := txtRecord("Keuken", Service{ID: "abc", Model: "ST10", Firmware: "0.1.0", API: 1, Port: 80})

	got := make([]string, 0, len(txt))
	for _, item := range txt {
		got = append(got, string(item))
	}
	// The order avahi-publish -s passes its arguments in, so the record on the wire is the same.
	if want := "id=abc name=Keuken model=ST10 fw=0.1.0 api=1"; strings.Join(got, " ") != want {
		t.Fatalf("TXT = %q, want %q", got, want)
	}

	parsed := parseTXT(append(txt, []byte("noequals"), []byte("k=v=w")))
	if parsed["id"] != "abc" || parsed["api"] != "1" || parsed["k"] != "v=w" || len(parsed) != 6 {
		t.Fatalf("parsed = %v", parsed)
	}
}

func TestSlug(t *testing.T) {
	t.Parallel()

	for _, entry := range []struct{ in, want string }{
		{"Keuken", "keuken"}, {"  Living Room_2 ", "living-room-2"}, {"Zölder!", "zlder"}, {"", "soundtap"},
	} {
		if got := slug(entry.in); got != entry.want {
			t.Errorf("slug(%q) = %q, want %q", entry.in, got, entry.want)
		}
	}
}

// Only soundtap.local is for people: the own host name comes from the device id (ADR 0043).
func TestHostLabelComesFromTheDeviceID(t *testing.T) {
	t.Parallel()

	svc := &Service{ID: "SERIAL0000000020A", Model: "", Firmware: "", API: 0, Port: 0}
	if got := hostLabel("Keuken", svc); got != "soundtap-serial0000000020a" {
		t.Fatalf("hostLabel = %q", got)
	}

	if got := hostLabel("Keuken", nil); got != "keuken" {
		t.Fatalf("hostLabel without a service = %q", got)
	}
}

func TestInstanceCutsWholeRunes(t *testing.T) {
	t.Parallel()

	got := instance("Zolder " + strings.Repeat("\U0001F50A", 20)) // 87 bytes
	if len(got) > 63 || !utf8.ValidString(got) {
		t.Fatalf("instance = %q (%d bytes), want valid UTF-8 within one 63-byte label", got, len(got))
	}
}
