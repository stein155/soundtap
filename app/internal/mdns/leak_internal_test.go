// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package mdns

import (
	"runtime"
	"strconv"
	"testing"
	"time"

	"github.com/stein155/soundtap/app/internal/dbustest"
)

// load is what a browser that leaks would leave more of with every cycle.
type load struct {
	heap               uint64
	goroutines         int
	connections, rules int
	resolvers          int
}

func measure(bus *dbustest.Bus, fake *fakeAvahi) load {
	// Twice: the first run's finalizers free what the second collects.
	runtime.GC() //nolint:revive // the test measures what a collection leaves
	runtime.GC() //nolint:revive // as above

	var mem runtime.MemStats

	runtime.ReadMemStats(&mem)

	connections, rules := bus.Load()

	return load{
		heap: mem.HeapAlloc, goroutines: runtime.NumGoroutine(), connections: connections, rules: rules,
		resolvers: fake.liveResolvers(),
	}
}

// sameButHeap fails the test when anything countable grew, or the heap by more than perCycle
// bytes a cycle: a browser runs for months, so whatever a cycle leaves behind adds up.
func sameButHeap(t *testing.T, before, after load, cycles int, perCycle uint64) {
	t.Helper()
	t.Logf("before %+v, after %d cycles %+v", before, cycles, after)

	if after.goroutines > before.goroutines || after.connections > before.connections ||
		after.rules > before.rules || after.resolvers > before.resolvers {
		t.Fatalf("grew over %d cycles: before %+v, after %+v", cycles, before, after)
	}

	if after.heap > before.heap+uint64(cycles)*perCycle {
		t.Fatalf("heap grew %d bytes over %d cycles", after.heap-before.heap, cycles)
	}
}

// A speaker comes, changes its record and goes, and next to it an instance without an id (a
// phone with the app) comes and goes, thousands of times on one browser. Nothing may be left
// behind per cycle: no heap, goroutine, match rule or resolver.
//
//nolint:paralleltest // the heap and the goroutines are the whole process's
func TestChurnLeavesNothingBehind(t *testing.T) {
	peerIP := onLinkPeer(t)
	bus := dbustest.New(t)
	fake := newAvahi(t, bus)
	key := "Woonkamer." + serviceType
	fake.setService("phone."+serviceType, res("phone.local", peerIP, "note=churn"))

	_, peers := responder(t, bus, 0)
	browserPath := fake.firstBrowser()

	report := func(what, name string) {
		fake.emit(browserPath, avahiBrowser+"."+what, int32(2), protoIPv4, name, serviceType, "local", uint32(0))
	}
	expect := func(firmware string, departure bool) {
		t.Helper()

		select {
		case p := <-peers:
			if p.ID != "PEER" || p.Departure != departure || (!departure && p.Firmware != firmware) {
				t.Fatalf("peer %+v, want firmware %s departure %v", p, firmware, departure)
			}
		case <-time.After(5 * time.Second):
			t.Fatalf("no report: firmware %s departure %v", firmware, departure)
		}
	}
	cycle := func(count int) {
		old, renewed := "0.1."+strconv.Itoa(count), "0.2."+strconv.Itoa(count)

		fake.setService(key, res("soundtap-x.local", peerIP, "id=PEER", "name=Woonkamer", "fw="+old))
		report("ItemNew", "phone")
		report("ItemNew", "Woonkamer")
		expect(old, false)
		fake.changeService(key, res("soundtap-x.local", peerIP, "id=PEER", "name=Woonkamer", "fw="+renewed))
		expect(renewed, false)
		report("ItemRemove", "phone")
		report("ItemRemove", "Woonkamer")
		expect("", true)
	}

	const warmUp, cycles = 500, 5000

	for count := range warmUp {
		cycle(count)
	}

	waitFor(t, "the resolvers freed", func() bool { return fake.liveResolvers() == 0 })

	before := measure(bus, fake)

	for count := range cycles {
		cycle(warmUp + count)
	}

	waitFor(t, "the resolvers freed", func() bool { return fake.liveResolvers() == 0 })
	// What the rest of the process holds moves by tens of kilobytes between two measurements
	// (93 kB was seen on a runner). One resolver kept per cycle would be several times this.
	sameButHeap(t, before, measure(bus, fake), cycles, 64)
}

// The browser is replaced every browseRefresh for as long as the speaker runs. Each one
// takes its connection, match rules, resolvers and goroutines along when it goes.
//
//nolint:paralleltest // the heap and the goroutines are the whole process's
func TestBrowserRefreshLeavesNothingBehind(t *testing.T) {
	peerIP := onLinkPeer(t)
	bus := dbustest.New(t)
	fake := newAvahi(t, bus)
	fake.setService("Woonkamer."+serviceType, res("soundtap-x.local", peerIP, "id=PEER", "name=Woonkamer"))

	_, peers := responder(t, bus, 20*time.Millisecond)

	go func() {
		for peer := range peers {
			_ = peer // only drained: a full channel would hold the browser up
		}
	}()

	// Each browser gets its speaker, so each has a resolver to take along.
	upTo := func(first, last int) {
		for nth := first; nth <= last; nth++ {
			fake.emit(fake.browser(nth), avahiBrowser+".ItemNew", int32(2), protoIPv4, "Woonkamer",
				serviceType, "local", uint32(0))
		}
	}

	const warmUp, cycles = 20, 300

	upTo(1, warmUp)

	// avahi frees a client's objects when its connection closes; the fake keeps them, so
	// the test drops them in its place and leaves the resolvers out of the comparison.
	settled := func() load {
		fake.mu.Lock()
		clear(fake.resolvers)
		fake.mu.Unlock()

		now := measure(bus, fake)
		now.resolvers = 0

		return now
	}
	before := settled()

	upTo(warmUp+1, warmUp+cycles)

	after := settled()
	// A browser on its way out may still be there at either moment: one connection's worth.
	after.goroutines -= 4
	after.connections--
	after.rules -= 4
	// The heap's allowance is for the fake, which keeps a line for every browser it made, and
	// more of it under the race detector; a heap profile at this point shows the growth there
	// and none in the browser's own code.
	sameButHeap(t, before, after, cycles, 2048)
}
