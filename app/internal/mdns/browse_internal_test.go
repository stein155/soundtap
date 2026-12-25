// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package mdns

import (
	"net"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/godbus/dbus/v5"

	"github.com/stein155/soundtap/app/internal/dbustest"
)

// A host that announces and withdraws names over and over cannot pile up resolvers: each
// withdrawn name frees its own, and names that stay stop at maxPeers.
func TestFlappingNamesCannotPileUpResolvers(t *testing.T) {
	t.Parallel()

	bus := dbustest.New(t)
	fake := newAvahi(t, bus)
	speaker, _ := responder(t, bus, 0)
	browserPath := fake.firstBrowser()

	report := func(what, name string) {
		fake.emit(browserPath, avahiBrowser+"."+what, int32(2), protoIPv4, name, serviceType, "local", uint32(0))
	}
	noted := func(line string) func() bool {
		return func() bool { return strings.Contains(strings.Join(speaker.Recent(), "\n"), line) }
	}

	for count := range 3 * maxPeers {
		name := "flap-" + strconv.Itoa(count)
		report("ItemNew", name)
		report("ItemRemove", name)
		waitFor(t, name+" withdrawn", noted("gone, was not known: "+name+" on "))
	}

	waitFor(t, "every resolver of a withdrawn name freed", func() bool { return fake.liveResolvers() == 0 })

	// Names that stay, each a speaker with its records: no more than maxPeers get a resolver.
	peerIP := onLinkPeer(t)

	for count := range maxPeers {
		name := "stay-" + strconv.Itoa(count)
		fake.setService(name+"."+serviceType, res("soundtap-x.local", peerIP, "id=PEER"+strconv.Itoa(count)))
		report("ItemNew", name)
		waitFor(t, name+" listed", noted("peer: "+name+" on "))
	}

	report("ItemNew", "one-more")

	waitFor(t, "the flood held back", noted("too many instances resolving: one-more"))

	if live := fake.liveResolvers(); live != maxPeers {
		t.Fatalf("%d resolvers live, want no more than %d", live, maxPeers)
	}
}

// Names whose records never come, which any host can announce, do not keep a speaker out:
// when every place is taken, one of them gives its place up.
func TestNamesWithoutRecordsDoNotKeepASpeakerOut(t *testing.T) {
	t.Parallel()

	peerIP := onLinkPeer(t)
	bus := dbustest.New(t)
	fake := newAvahi(t, bus)
	fake.setService("Woonkamer."+serviceType, res("soundtap-x.local", peerIP, "id=PEER", "name=Woonkamer"))

	speaker, peers := responder(t, bus, 0)
	browserPath := fake.firstBrowser()

	report := func(name string) {
		fake.emit(browserPath, avahiBrowser+".ItemNew", int32(2), protoIPv4, name, serviceType, "local", uint32(0))
	}

	for count := range maxPeers {
		name := "ghost-" + strconv.Itoa(count)
		report(name)
		waitFor(t, name+" unresolved", func() bool {
			return strings.Contains(strings.Join(speaker.Recent(), "\n"), "not resolved: "+name+":")
		})
	}

	report("Woonkamer")

	select {
	case p := <-peers:
		if p.ID != "PEER" {
			t.Fatalf("peer %+v", p)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the speaker was kept out")
	}

	waitFor(t, "the ghost's resolver freed", func() bool { return fake.liveResolvers() == maxPeers })
}

// An instance that goes and is reported again while the browser waits for avahi gets a new
// resolver, and so is listed again: the one it had says nothing while no record changes.
func TestAnInstanceGoneAndBackIsListedAgain(t *testing.T) {
	t.Parallel()

	peerIP := onLinkPeer(t)
	bus := dbustest.New(t)
	fake := newAvahi(t, bus)
	fake.setService("Woonkamer."+serviceType, res("soundtap-x.local", peerIP, "id=PEER", "name=Woonkamer"))

	_, peers := responder(t, bus, 0)
	browserPath := fake.firstBrowser()

	report := func(what, name string) {
		fake.emit(browserPath, avahiBrowser+"."+what, int32(2), protoIPv4, name, serviceType, "local", uint32(0))
	}
	next := func(what string) Peer {
		t.Helper()

		select {
		case p := <-peers:
			return p
		case <-time.After(5 * time.Second):
			t.Fatalf("%s never reported", what)

			return Peer{}
		}
	}

	report("ItemNew", "Woonkamer")

	if p := next("the peer"); p.Departure {
		t.Fatalf("peer %+v", p)
	}

	hold := make(chan struct{})

	fake.mu.Lock()
	fake.hold = hold
	fake.mu.Unlock()

	report("ItemNew", "other") // the browser now waits for avahi to make this one's resolver

	waitFor(t, "the other resolver asked for", func() bool { return fake.liveResolvers() == 2 })
	report("ItemRemove", "Woonkamer")
	report("ItemNew", "Woonkamer")

	fake.mu.Lock()
	fake.hold = nil
	fake.mu.Unlock()

	close(hold)

	if p := next("the departure"); !p.Departure {
		t.Fatalf("want the departure first, got %+v", p)
	}

	if p := next("the peer again"); p.Departure || p.ID != "PEER" {
		t.Fatalf("peer %+v", p)
	}
}

// A browser that starts in a house full of speakers gets all of them reported at once, more
// than an ordinary connection holds waiting. None may be lost: every one is listed, by the
// one browser.
func TestABurstOfInstancesIsAllListed(t *testing.T) {
	t.Parallel()

	peerIP := onLinkPeer(t)
	bus := dbustest.New(t)
	fake := newAvahi(t, bus)

	const burst = maxPeers - 4

	for count := range burst {
		name := "Kamer " + strconv.Itoa(count)
		fake.setService(name+"."+serviceType, res("soundtap-x.local", peerIP, "id=PEER"+strconv.Itoa(count)))
	}

	_, peers := responder(t, bus, 0)
	browserPath := fake.firstBrowser()

	for count := range burst {
		// IPv6 too, as avahi reports each instance: those only take a place in the queue.
		fake.emit(browserPath, avahiBrowser+".ItemNew", int32(2), int32(1), "Kamer "+strconv.Itoa(count),
			serviceType, "local", uint32(0))
		fake.emit(browserPath, avahiBrowser+".ItemNew", int32(2), protoIPv4, "Kamer "+strconv.Itoa(count),
			serviceType, "local", uint32(0))
	}

	listed := map[string]bool{}
	deadline := time.After(10 * time.Second)

	for len(listed) < burst {
		select {
		case p := <-peers:
			listed[p.ID] = true
		case <-deadline:
			t.Fatalf("%d of %d peers listed", len(listed), burst)
		}
	}

	fake.mu.Lock()
	defer fake.mu.Unlock()

	if len(fake.browsers) != 1 {
		t.Fatalf("%d browsers made for one burst", len(fake.browsers))
	}
}

// Signals that come faster than the browser reads them are dropped, and avahi says nothing
// twice: a peer's records or its departure may be among them. The next browser lists what
// there is, and the trace says why it was needed.
func TestLostSignalsStartANewBrowser(t *testing.T) {
	t.Parallel()

	peerIP := onLinkPeer(t)
	bus := dbustest.New(t)
	fake := newAvahi(t, bus)
	fake.setService("Woonkamer."+serviceType, res("soundtap-x.local", peerIP, "id=PEER", "name=Woonkamer"))

	hold := make(chan struct{})

	fake.mu.Lock()
	fake.hold = hold
	fake.mu.Unlock()

	speaker, peers := responder(t, bus, 0)
	browserPath := fake.firstBrowser()

	report := func(path dbus.ObjectPath, name string) {
		fake.emit(path, avahiBrowser+".ItemNew", int32(2), protoIPv4, name, serviceType, "local", uint32(0))
	}

	// The first makes the browser wait for avahi; the rest then find the queue full.
	report(browserPath, "first")

	waitFor(t, "the resolver asked for", func() bool { return fake.liveResolvers() == 1 })

	for count := range 2 * browseQueue {
		report(browserPath, "burst-"+strconv.Itoa(count))
	}

	fake.mu.Lock()
	fake.hold = nil
	fake.mu.Unlock()

	close(hold)

	report(fake.browser(2), "Woonkamer")

	select {
	case p := <-peers:
		if p.ID != "PEER" {
			t.Fatalf("peer %+v", p)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("no peer listed by the browser after the loss")
	}

	if got := strings.Join(speaker.Recent(), "\n"); !strings.Contains(got, errSignalsLost.Error()) {
		t.Fatalf("the trace does not say why:\n%s", got)
	}
}

// A speaker whose records come late (an ST20 off-channel for a scan) is listed once they
// are there: the resolver that failed at first is the one that reports it.
func TestALateAnswerIsStillReported(t *testing.T) {
	t.Parallel()

	peerIP := onLinkPeer(t)
	bus := dbustest.New(t)
	fake := newAvahi(t, bus)
	speaker, peers := responder(t, bus, 0)

	fake.emit(fake.firstBrowser(), avahiBrowser+".ItemNew", int32(2), protoIPv4, "Keuken",
		serviceType, "local", uint32(0))
	waitFor(t, "the failure noted", func() bool {
		return strings.Contains(strings.Join(speaker.Recent(), "\n"), "not resolved: Keuken: Timeout reached")
	})

	fake.changeService("Keuken."+serviceType, res("soundtap-x.local", peerIP, "id=PEER", "name=Keuken"))

	select {
	case p := <-peers:
		if p.ID != "PEER" || p.Departure {
			t.Fatalf("peer %+v", p)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the late answer was never reported")
	}
}

// A phone with the app publishes the service without an id; its host name, which its owner
// chose, is not written to the trace a support bundle carries. A speaker's still is.
func TestTheTraceLeavesOutAPhonesHostName(t *testing.T) {
	t.Parallel()

	brw := &browser{
		r: new(Responder), c: nil, t: newTable(""),
		updates: make(chan Peer, 1), path: "/b", want: map[instanceKey]struct{}{},
		listed: map[instanceKey]struct{}{}, resolvers: map[instanceKey]dbus.ObjectPath{},
		keys: map[dbus.ObjectPath]instanceKey{}, free: nil,
	}
	phone := resolved{host: "Telefoon-van-Jan.local", ip: net.IPv4(192, 168, 1, 5), port: 63430, txt: nil}
	speaker := resolved{
		host: "keuken.local", ip: net.IPv4(192, 168, 1, 6), port: 80, txt: map[string]string{"id": "abc"},
	}

	for name, res := range map[string]resolved{"rnzeroconf-4A6A8551": phone, "Keuken": speaker} {
		brw.resolved(instanceKey{iface: 2, name: name}, &res)
	}

	got := strings.Join(brw.r.Recent(), "\n")
	if !strings.Contains(got, whyNoID+": rnzeroconf-4A6A8551 on ") || !strings.Contains(got, "(192.168.1.5:63430)") {
		t.Fatalf("the phone's line is missing:\n%s", got)
	}

	if strings.Contains(got, "Telefoon") || !strings.Contains(got, "(keuken.local 192.168.1.6:80)") {
		t.Fatalf("want the phone's host left out and the speaker's kept:\n%s", got)
	}
}

// A renamed speaker announces a new instance with the id it had. When the goodbye for its
// old name is lost, avahi keeps both until the old one expires. The speaker is then listed
// once, under its new name, and the old instance's end does not take it off the list.
func TestARenamedSpeakerIsOneSpeaker(t *testing.T) {
	t.Parallel()

	peerIP := onLinkPeer(t)
	bus := dbustest.New(t)
	fake := newAvahi(t, bus)
	fake.setService("Keuken."+serviceType, res("soundtap-x.local", peerIP, "id=PEER", "name=Keuken"))
	fake.setService("Bar."+serviceType, res("soundtap-x.local", peerIP, "id=PEER", "name=Bar"))
	fake.setService("Zolder."+serviceType, res("soundtap-y.local", peerIP, "id=OTHER", "name=Zolder"))

	_, peers := responder(t, bus, 0)
	browserPath := fake.firstBrowser()

	report := func(what, name string) {
		fake.emit(browserPath, avahiBrowser+"."+what, int32(2), protoIPv4, name, serviceType, "local", uint32(0))
	}
	expect := func(speakerID, name string, departure bool) {
		t.Helper()

		select {
		case p := <-peers:
			if p.ID != speakerID || p.Name != name || p.Departure != departure {
				t.Fatalf("peer %+v, want %s %q departure %v", p, speakerID, name, departure)
			}
		case <-time.After(5 * time.Second):
			t.Fatalf("no report: %s %q departure %v", speakerID, name, departure)
		}
	}

	report("ItemNew", "Keuken")
	expect("PEER", "Keuken", false)
	report("ItemNew", "Bar")
	expect("PEER", "Bar", false)

	// The old name expires. Nothing is said about the speaker: the next report is another's.
	report("ItemRemove", "Keuken")
	report("ItemNew", "Zolder")
	expect("OTHER", "Zolder", false)

	report("ItemRemove", "Bar")
	expect("PEER", "Bar", true)
}
