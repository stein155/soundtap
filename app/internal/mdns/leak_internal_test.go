// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package mdns

import (
	"runtime"
	"slices"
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

// measure takes each count as the middle one of 41 looks 5 ms apart. Between two browsers
// there is for a moment one connection fewer, and one on its way out or another test's
// goroutine that is ending is there in some looks: the middle look is the state that lasts.
func measure(bus *dbustest.Bus, fake *fakeAvahi) load {
	// Twice: the first run's finalizers free what the second collects.
	runtime.GC() //nolint:revive // the test measures what a collection leaves
	runtime.GC() //nolint:revive // as above

	var mem runtime.MemStats

	runtime.ReadMemStats(&mem)

	const looks = 41

	goroutines, connections := make([]int, 0, looks), make([]int, 0, looks)
	rules, resolvers := make([]int, 0, looks), make([]int, 0, looks)

	for range looks {
		open, matched := bus.Load()

		goroutines = append(goroutines, runtime.NumGoroutine())
		connections = append(connections, open)
		rules = append(rules, matched)
		resolvers = append(resolvers, fake.liveResolvers())

		time.Sleep(5 * time.Millisecond)
	}

	middle := func(of []int) int {
		slices.Sort(of)

		return of[looks/2]
	}

	return load{
		heap: mem.HeapAlloc, goroutines: middle(goroutines), connections: middle(connections),
		rules: middle(rules), resolvers: middle(resolvers),
	}
}

// nothingLeft fails the test when anything countable is more at a later point than at the
// first, or when the heap grew by more than perCycle bytes a cycle between every two points.
// A browser runs for months, so whatever a cycle leaves behind adds up; a leak grows in
// every stretch and in step with its length. What the rest of the process holds moves the
// heap by tens of kilobytes from one look to the next, more under the race detector, but
// not the same way in two stretches of different length, so one stretch within the bound
// clears it. cycles[i] is how many cycles lie between points[i] and points[i+1].
func nothingLeft(t *testing.T, points []load, cycles []int, perCycle uint64) {
	t.Helper()

	steady := false

	for i, count := range cycles {
		before, after := points[i], points[i+1]
		t.Logf("%d cycles: before %+v, after %+v", count, before, after)

		if after.goroutines > points[0].goroutines || after.connections > points[0].connections ||
			after.rules > points[0].rules || after.resolvers > points[0].resolvers {
			t.Fatalf("grew: at first %+v, after %d more cycles %+v", points[0], count, after)
		}

		if after.heap <= before.heap+uint64(count)*perCycle {
			steady = true
		}
	}

	if !steady {
		t.Fatalf("heap grew more than %d bytes a cycle in every stretch: %+v", perCycle, points)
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

	const warmUp, short, long = 500, 1500, 3500

	done := 0
	run := func(cycles int) load {
		for range cycles {
			cycle(done)
			done++
		}

		waitFor(t, "the resolvers freed", func() bool { return fake.liveResolvers() == 0 })

		return measure(bus, fake)
	}

	// One resolver kept per cycle would be several times the 64 bytes.
	nothingLeft(t, []load{run(warmUp), run(short), run(long)}, []int{short, long}, 64)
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

	// avahi frees a client's objects when its connection closes; the fake keeps them, so
	// the test drops them in its place and leaves the resolvers out of the comparison.
	done := 0
	run := func(refreshes int) load {
		upTo(done+1, done+refreshes)
		done += refreshes

		fake.mu.Lock()
		clear(fake.resolvers)
		fake.mu.Unlock()

		now := measure(bus, fake)
		now.resolvers = 0

		return now
	}

	const warmUp, short, long = 20, 100, 200

	// The heap's allowance is for the fake, which keeps a line for every browser it made, and
	// more of it under the race detector; a heap profile shows the growth there and none in
	// the browser's own code.
	nothingLeft(t, []load{run(warmUp), run(short), run(long)}, []int{short, long}, 2048)
}
