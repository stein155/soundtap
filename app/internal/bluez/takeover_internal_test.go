// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package bluez

import (
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/godbus/dbus/v5"
)

const (
	phoneA = adapterPath + "/dev_A"
	phoneB = adapterPath + "/dev_B"
	// untrusted is paired but not trusted: its trust write failed.
	untrusted = adapterPath + "/dev_D"
	// settle lets the agent handle one signal before the test sends the next.
	settle = 100 * time.Millisecond
)

func twoPhones(t *testing.T) *fakeBlueZ {
	t.Helper()

	return newFake(t,
		device{path: phoneA, paired: true, trusted: true},
		device{path: phoneB, paired: true, trusted: true},
		device{path: adapterPath + "/dev_C", paired: false, trusted: false},
		device{path: untrusted, paired: true, trusted: false})
}

// A second paired phone that connects takes over: the first is disconnected, the newcomer
// is not.
func TestTakeoverDisconnectsTheOldDevice(t *testing.T) {
	t.Parallel()

	fake := twoPhones(t)
	fake.addMarker()
	agent, _, _ := start(t, fake)

	fake.connect(phoneA)
	fake.handled(t, agent)

	if got := fake.takeDropped(); len(got) != 0 {
		t.Fatalf("the only phone connecting disconnected %v", got)
	}

	fake.connect(phoneB)
	fake.handled(t, agent)

	if got := fake.takeDropped(); !slices.Equal(got, []dbus.ObjectPath{phoneA}) {
		t.Fatalf("takeover disconnected %v, want only %s", got, phoneA)
	}

	// An unpaired device that connects (a stranger near the speaker) takes nothing over, nor
	// does a paired one that is not trusted.
	for _, dev := range []dbus.ObjectPath{adapterPath + "/dev_C", untrusted} {
		fake.connect(dev)
		fake.handled(t, agent)

		if got := fake.takeDropped(); len(got) != 0 {
			t.Fatalf("%s connecting disconnected %v", dev, got)
		}
	}
}

// A loop running late still keeps the phone that came last: BlueZ already lists both phones,
// with their transports, when the first one's signal is handled (bluez stress run under load,
// 2026-12-21: the later phone was disconnected and the earlier one kept).
func TestLateTakeoverKeepsTheLaterPhone(t *testing.T) {
	t.Parallel()

	fake := twoPhones(t)
	start(t, fake)

	release := fake.holdObjects()
	fake.connect(phoneA)
	fake.connect(phoneB)
	release()

	if got := fake.firstDrops(t); !slices.Equal(got, []dbus.ObjectPath{phoneA}) {
		t.Fatalf("a late takeover disconnected %v, want only %s", got, phoneA)
	}
}

// A bare link with a paired phone's address, without the audio link only its key opens (a
// device spoofing an absent phone), takes nothing over.
func TestSpoofedLinkTakesNothingOver(t *testing.T) {
	t.Parallel()

	fake := twoPhones(t)
	fake.addMarker()
	agent, _, _ := start(t, fake)

	fake.connect(phoneB)
	fake.handled(t, agent) // B's takeover is over before A's link comes
	fake.link(phoneA)
	fake.handled(t, agent)

	if got := fake.takeDropped(); len(got) != 0 {
		t.Fatalf("a link without an A2DP transport disconnected %v", got)
	}
}

// A bluetoothd that stops answering the device list holds a takeover for callTimeout at
// most: the signal loop goes on with the next signal.
func TestHungBlueZDoesNotBlockTheLoop(t *testing.T) {
	t.Parallel()

	fake := twoPhones(t)
	lost := make(chan struct{}, 1)
	hooks := noHooks()
	hooks.LinkLost = func() { lost <- struct{}{} }
	startWith(t, fake, hooks)

	hang := make(chan struct{})

	t.Cleanup(func() { close(hang) })
	fake.mu.Lock()
	fake.hang = hang
	fake.mu.Unlock()
	fake.connect(phoneA)
	time.Sleep(settle) // the takeover now waits on the device list
	fake.emit(phoneB, deviceIface+".Disconnected", reasonTimeout, "Connection timed out")

	select {
	case <-lost:
	case <-time.After(callTimeout + 3*time.Second):
		t.Fatal("a hung GetManagedObjects held the signal loop")
	}

	if got := fake.takeDropped(); len(got) != 0 {
		t.Fatalf("a takeover without a device list disconnected %v", got)
	}
}

// The phone the agent disconnected for a takeover neither recalls phones nor puts the
// speaker in standby, whatever reason BlueZ gives; a later loss of the same phone does.
func TestNoStandbyDuringTakeover(t *testing.T) {
	t.Parallel()

	fake := twoPhones(t)
	fake.addMarker()
	fake.dropReason = reasonRemote // the worst case: what PhoneLeft answers with standby
	left, lost := make(chan struct{}, 4), make(chan struct{}, 4)
	hooks := noHooks()
	// The loop calls PhoneLeft itself; LinkLost could only come with a timeout reason.
	hooks.PhoneLeft = func(<-chan struct{}) func() {
		left <- struct{}{}

		return nil
	}
	hooks.LinkLost = func() { lost <- struct{}{} }
	agent, _, _ := startWith(t, fake, hooks)

	fake.connect(phoneA)
	fake.handled(t, agent) // A is the phone that plays when B comes
	fake.connect(phoneB)
	fake.handled(t, agent) // B's takeover, A's Disconnected signals sent
	fake.handled(t, agent) // and handled

	select {
	case <-left:
		t.Fatal("the phone disconnected for a takeover reached Hooks.PhoneLeft")
	case <-lost:
		t.Fatal("the phone disconnected for a takeover reached Hooks.LinkLost")
	default:
	}

	if got := fake.takeDropped(); !slices.Equal(got, []dbus.ObjectPath{phoneA}) {
		t.Fatalf("takeover disconnected %v, want %s", got, phoneA)
	}

	// The newcomer, now the only phone, leaving is handled as before.
	fake.emit(phoneB, propsIface+".PropertiesChanged", deviceIface,
		map[string]dbus.Variant{"Connected": dbus.MakeVariant(false)}, []string{})

	select {
	case <-left:
	case <-time.After(5 * time.Second):
		t.Fatal("the only phone leaving did not reach Hooks.PhoneLeft")
	}
}

// A takeover's mark on a phone runs out, so a real loss much later is one again.
func TestTakeoverMarkExpires(t *testing.T) {
	t.Parallel()

	agent, clk, _ := start(t, newFake(t))
	agent.expectGone(phoneA)
	clk.add(takeoverForget + time.Second)

	if agent.wasTakenOver(phoneA) {
		t.Fatal("a takeover's mark held past takeoverForget")
	}

	agent.expectGone(phoneA)

	first := agent.wasTakenOver(phoneA)
	second := agent.wasTakenOver(phoneA)

	if !first || !second {
		t.Fatal("a takeover's mark did not cover both disconnect signals")
	}
}

// Takeovers do not feed each other: each Connected decides once, the disconnected phone's
// own signals decide nothing, and a phone that connects again (a reconnect that raced)
// wins once more and then all is quiet.
func TestNoReconnectLoop(t *testing.T) {
	t.Parallel()

	fake := twoPhones(t)
	fake.addMarker()
	agent, _, _ := start(t, fake)

	fake.connect(phoneA)
	fake.handled(t, agent) // A is the phone that plays when B comes
	fake.connect(phoneB)
	fake.connect(phoneB) // a repeated signal with A already gone
	fake.handled(t, agent)

	if got := fake.takeDropped(); !slices.Equal(got, []dbus.ObjectPath{phoneA}) {
		t.Fatalf("after B connected: disconnected %v, want %s once", got, phoneA)
	}

	fake.connect(phoneA)
	fake.handled(t, agent)

	if got := fake.takeDropped(); !slices.Equal(got, []dbus.ObjectPath{phoneB}) {
		t.Fatalf("after A came back: disconnected %v, want %s once", got, phoneB)
	}

	fake.handled(t, agent) // B's own signals after its disconnect

	if got := fake.takeDropped(); len(got) != 0 {
		t.Fatalf("nothing connected, yet the agent disconnected %v", got)
	}

	fake.mu.Lock()
	defer fake.mu.Unlock()

	if !fake.connected[phoneA] || fake.connected[phoneB] {
		t.Fatalf("connected %v, want only %s", fake.connected, phoneA)
	}
}

// The phone that came last also wins when both open their audio links while the agent sets
// up: both are in the setup's device list, and both signals still wait in the queue.
func TestTakeoverAtSetupKeepsTheLaterPhone(t *testing.T) {
	t.Parallel()

	fake := twoPhones(t)
	release := fake.holdObjects()
	agent, _, _ := launch(t, fake, noHooks()) // subscribed; setup waits for the device list

	fake.connect(phoneA)
	fake.connect(phoneB)
	release()
	waitFor(t, agent.registered)

	if got := fake.firstDrops(t); !slices.Equal(got, []dbus.ObjectPath{phoneA}) {
		t.Fatalf("a takeover at setup disconnected %v, want only %s", got, phoneA)
	}

	time.Sleep(settle)

	if got := fake.takeDropped(); len(got) != 0 {
		t.Fatalf("the later phone was disconnected too: %v", got)
	}
}

// A phone that leaves and comes back while an earlier takeover waits for the device list is
// the newest: its fresh link wins, though the agent has not yet seen its old one go.
func TestTakeoverKeepsAPhoneThatCameBack(t *testing.T) {
	t.Parallel()

	fake := twoPhones(t)
	agent, _, _ := start(t, fake)

	fake.connect(phoneB)
	waitFor(t, func() bool {
		agent.mu.Lock()
		defer agent.mu.Unlock()

		return agent.audioDevices[phoneB]
	})

	release := fake.holdObjects()
	fake.connect(phoneA) // its takeover waits for the device list
	fake.leave(phoneB)
	fake.connect(phoneB) // a fresh transport
	release()

	if got := fake.firstDrops(t); !slices.Equal(got, []dbus.ObjectPath{phoneA}) {
		t.Fatalf("after a reconnection the takeover disconnected %v, want only %s", got, phoneA)
	}

	time.Sleep(settle)

	fake.mu.Lock()
	connected := fake.connected[phoneB]
	fake.mu.Unlock()

	if got := fake.takeDropped(); len(got) != 0 || !connected {
		t.Fatalf("the phone that came back was disconnected: %v, connected %v", got, connected)
	}
}

// A newer phone whose transport signal the full queue dropped still wins: the takeover
// waiting on the device list leaves it alone, and once the queue is empty the resync lets
// it take over (re-review of 41dced1b, 2026-12-22: the older phone kept playing).
func TestTakeoverAfterDroppedSignalsKeepsTheLaterPhone(t *testing.T) {
	t.Parallel()

	fake := twoPhones(t)
	start(t, fake)

	release := fake.holdObjects()
	fake.connect(phoneA)
	fake.waitHeld(t) // A's takeover waits on the device list

	for range 64 { // twice the queue: the rest are dropped
		fake.emit(phoneA+"/player0", propsIface+".PropertiesChanged", playerIface,
			map[string]dbus.Variant{"Status": dbus.MakeVariant("playing")}, []string{})
	}

	fake.connect(phoneB) // its signals are dropped
	release()

	if got := fake.firstDrops(t); !slices.Equal(got, []dbus.ObjectPath{phoneA}) {
		t.Fatalf("after dropped signals the takeover disconnected %v, want only %s", got, phoneA)
	}

	time.Sleep(settle)

	fake.mu.Lock()
	connected := fake.connected[phoneB]
	fake.mu.Unlock()

	if got := fake.takeDropped(); len(got) != 0 || !connected {
		t.Fatalf("the later phone was disconnected: %v, connected %v", got, connected)
	}
}

// A phone that pairs in the window while a takeover waits on the device list is listed
// paired but not yet trusted: its Paired signal is still queued. It is left alone, is
// trusted, and its own transport takes over.
func TestTakeoverKeepsAPhoneThatIsPairing(t *testing.T) {
	t.Parallel()

	const newPhone = adapterPath + "/dev_N"

	fake := newFake(t,
		device{path: phoneA, paired: true, trusted: true},
		device{path: newPhone, paired: false, trusted: false})
	agent, _, ctx := start(t, fake)

	err := agent.Pair(ctx)
	if err != nil {
		t.Fatal(err)
	}

	release := fake.holdObjects()
	fake.connect(phoneA) // its takeover waits on the device list
	fake.link(newPhone)
	fake.pair(newPhone)
	fake.connect(newPhone)
	release()

	if got := fake.firstDrops(t); !slices.Equal(got, []dbus.ObjectPath{phoneA}) {
		t.Fatalf("with a phone pairing the takeover disconnected %v, want only %s", got, phoneA)
	}

	time.Sleep(settle)

	if got := fake.takeDropped(); len(got) != 0 {
		t.Fatalf("the phone that paired was disconnected: %v", got)
	}
}

// Phones connecting without pause, on a slow bluetoothd, do not hold off the tick: the
// window still closes (re-review of 41dced1b: the takeover's backlog grew without end).
func TestTakeoverChurnStillClosesTheWindow(t *testing.T) {
	t.Parallel()

	fake := twoPhones(t)
	fake.mu.Lock()
	fake.slow = 20 * time.Millisecond
	fake.mu.Unlock()
	agent, clk, ctx := start(t, fake)

	err := agent.Pair(ctx)
	if err != nil {
		t.Fatal(err)
	}

	clk.add(PairWindow + time.Second)
	fake.takeSets()

	stop, done := make(chan struct{}), make(chan struct{})

	go func() {
		defer close(done)

		for turn := 0; ; turn++ {
			select {
			case <-stop:
				return
			default:
			}

			fake.connect([]dbus.ObjectPath{phoneA, phoneB}[turn%2])
			time.Sleep(time.Millisecond)
		}
	}()

	defer func() { close(stop); <-done }()

	deadline := time.Now().Add(3 * tickEvery)
	for !slices.Contains(fake.takeSets(), "/org/bluez/hci0 Adapter1.Discoverable=false") {
		if time.Now().After(deadline) {
			t.Fatal("under churn the window never closed")
		}

		time.Sleep(10 * time.Millisecond)
	}
}

// Signals dropped while the agent sets up leave the order of the listed transports unknown:
// the phone whose signal was lost may be newer than the one whose signal was queued, so the
// queued one disconnects nobody it cannot place (re-review 2 of b6d5f899, 2026-12-22).
func TestTakeoverAtSetupWithDroppedSignalsKeepsBothPhones(t *testing.T) {
	t.Parallel()

	fake := twoPhones(t)
	release := fake.holdObjects()
	agent, _, _ := launch(t, fake, noHooks()) // subscribed; setup waits for the device list

	fake.connect(phoneA)

	for range 64 { // twice the queue: the rest are dropped
		fake.emit(phoneA+"/player0", propsIface+".PropertiesChanged", playerIface,
			map[string]dbus.Variant{"Status": dbus.MakeVariant("playing")}, []string{})
	}

	fake.connect(phoneB) // its signals are dropped
	release()
	waitFor(t, agent.registered)
	// Setup's two lookups, A's takeover, then the resync and its turn for B's transport.
	waitFor(t, func() bool {
		fake.mu.Lock()
		defer fake.mu.Unlock()

		return fake.lookups >= 5
	})
	time.Sleep(settle)

	fake.mu.Lock()
	connected := fake.connected[phoneA] && fake.connected[phoneB]
	fake.mu.Unlock()

	if got := fake.takeDropped(); len(got) != 0 || !connected {
		t.Fatalf("unordered phones: disconnected %v, both connected %v", got, connected)
	}
}

// Phones that connect while a resync waits on the device list are newer than it: their own
// signals decide, so the later one stays (re-review 2 of b6d5f899).
func TestResyncLeavesPhonesThatConnectDuringIt(t *testing.T) {
	t.Parallel()

	fake := twoPhones(t)
	start(t, fake)

	first := fake.holdObjects()
	fake.connect(untrusted) // its takeover waits on the device list
	fake.waitHeld(t)

	for range 64 { // twice the queue: the rest are dropped
		fake.emit(untrusted+"/player0", propsIface+".PropertiesChanged", playerIface,
			map[string]dbus.Variant{"Status": dbus.MakeVariant("playing")}, []string{})
	}

	second := fake.holdObjects()

	first()
	fake.waitHeld(t) // the resync, once the queue is empty, waits on the device list
	fake.connect(phoneA)
	fake.connect(phoneB)
	second()

	waitFor(t, func() bool {
		fake.mu.Lock()
		defer fake.mu.Unlock()

		return len(fake.dropped) >= 2
	})
	time.Sleep(settle)

	fake.mu.Lock()
	connected := fake.connected[phoneB]
	fake.mu.Unlock()

	if got := fake.takeDropped(); !slices.Equal(got, []dbus.ObjectPath{untrusted, phoneA}) || !connected {
		t.Fatalf("phones connecting during the resync: disconnected %v, want %s then %s; %s connected %v",
			got, untrusted, phoneA, phoneB, connected)
	}
}

// A resync never grants trust: a phone that pairs in the window while the queue drops its
// Paired and transport signals stays untrusted, takes nothing over, and is paired again in a
// window (owner decision, 2026-12-22, after re-review 4 of 3ef3a3fa).
func TestResyncGrantsNoTrust(t *testing.T) {
	t.Parallel()

	const newPhone = adapterPath + "/dev_N"

	fake := newFake(t,
		device{path: phoneA, paired: true, trusted: true},
		device{path: newPhone, paired: false, trusted: false},
		device{path: untrusted, paired: true, trusted: false})
	fake.addMarker()
	agent, _, ctx := start(t, fake)

	err := agent.Pair(ctx)
	if err != nil {
		t.Fatal(err)
	}

	fake.takeSets()

	release := fake.holdObjects()
	fake.connect(phoneA)
	fake.waitHeld(t) // A's takeover waits on the device list
	flood(fake)
	fake.link(newPhone) // these signals are dropped
	fake.pair(newPhone)
	fake.connect(newPhone)
	fake.connect(untrusted)
	release()
	// Setup's two lookups, A's takeover, the resync and its turns for the two lost transports.
	waitFor(t, func() bool {
		fake.mu.Lock()
		defer fake.mu.Unlock()

		return fake.lookups >= 6
	})
	fake.handled(t, agent)

	fake.mu.Lock()
	connected := fake.connected[phoneA] && fake.connected[newPhone] && fake.connected[untrusted]
	fake.mu.Unlock()

	if got := fake.takeDropped(); len(got) != 0 || !connected {
		t.Fatalf("after a dropped pairing: disconnected %v, all connected %v", got, connected)
	}

	for _, set := range fake.takeSets() {
		if strings.HasSuffix(set, "Device1.Trusted=true") {
			t.Fatalf("a resync granted trust: %s", set)
		}
	}
}

// Signals dropped during every resync lookup do not hold off the tick: the window closes
// between attempts, and once the bursts stop the resync lets the later phone take over
// (re-review 3 of e85bdcc5).
func TestRepeatedResyncOverflowStillClosesTheWindow(t *testing.T) {
	t.Parallel()

	fake := twoPhones(t)
	agent, clk, ctx := start(t, fake)

	err := agent.Pair(ctx)
	if err != nil {
		t.Fatal(err)
	}

	clk.add(PairWindow + time.Second)
	fake.takeSets()

	release := fake.holdObjects()
	fake.connect(phoneA)
	fake.waitHeld(t) // A's takeover waits on the device list
	flood(fake)
	fake.connect(phoneB) // its signals are dropped

	next := fake.holdObjects()

	release()
	release = next

	deadline := time.Now().Add(3 * tickEvery)

	for {
		select { // the resync's next attempt waits on the device list
		case <-fake.held:
		case <-time.After(2 * tickEvery):
			t.Fatal("no resync lookup started")
		}

		if slices.Contains(fake.takeSets(), "/org/bluez/hci0 Adapter1.Discoverable=false") {
			break
		}

		if time.Now().After(deadline) {
			t.Fatal("under repeated overflow the window never closed")
		}

		flood(fake)

		next := fake.holdObjects()

		release()
		release = next
	}

	release()

	if got := fake.firstDrops(t); !slices.Equal(got, []dbus.ObjectPath{phoneA}) {
		t.Fatalf("after the bursts the resync disconnected %v, want only %s", got, phoneA)
	}
}

// flood fills the agent's queue twice over: signals after these are dropped.
func flood(fake *fakeBlueZ) {
	for range 64 {
		fake.emit(phoneA+"/player0", propsIface+".PropertiesChanged", playerIface,
			map[string]dbus.Variant{"Status": dbus.MakeVariant("playing")}, []string{})
	}
}

// A test that ends with device list lookups held, as one that fails does, releases them,
// a hold replaced by a later one too (re-review 3 of e85bdcc5).
func TestHeldLookupsEndWithTheTest(t *testing.T) { //nolint:tparallel // its check needs the subtest's cleanups done
	t.Parallel()

	var fake *fakeBlueZ

	t.Run("held", func(t *testing.T) {
		fake = twoPhones(t)
		start(t, fake)
		fake.holdObjects()
		fake.connect(phoneA)
		fake.waitHeld(t)
		fake.holdObjects()
	})

	waitFor(t, func() bool {
		fake.mu.Lock()
		defer fake.mu.Unlock()

		return fake.waiting == 0
	})
}

// A phone that forgot the speaker pairs again in the window: BlueZ keeps Paired true and
// sends no signal, so its first transport counts as the pairing. A paired phone that only
// reconnects in the window, or whose pairing ended without a transport, leaves the window and
// the source alone.
func TestPairingAgainInTheWindowCountsAsPaired(t *testing.T) {
	t.Parallel()

	fake := twoPhones(t)
	fake.addMarker()

	var paired atomic.Int32

	hooks := noHooks()
	hooks.Paired = func() { paired.Add(1) }
	agent, clk, ctx := startWith(t, fake, hooks)

	err := agent.Pair(ctx)
	if err != nil {
		t.Fatal(err)
	}

	fake.connect(phoneB)
	fake.handled(t, agent)

	if paired.Load() != 0 {
		t.Fatal("a paired phone reconnecting in the window reached Hooks.Paired")
	}

	// A pairing whose link ends before any transport counts for nothing.
	fake.ask("RequestAuthorization", phoneA)
	fake.emit(phoneA, propsIface+".PropertiesChanged", deviceIface,
		map[string]dbus.Variant{"Connected": dbus.MakeVariant(false)}, []string{})
	fake.connect(phoneA)
	fake.handled(t, agent)

	if paired.Load() != 0 {
		t.Fatal("a pairing that ended without a transport reached Hooks.Paired")
	}

	fake.leave(phoneA)
	fake.handled(t, agent)
	fake.takeSets()

	if got := fake.ask("RequestAuthorization", phoneA); got != "" {
		t.Fatalf("pairing again in the window: %q", got)
	}

	fake.connect(phoneA)
	fake.handled(t, agent)

	if n := paired.Load(); n != 1 {
		t.Fatalf("pairing again reached Hooks.Paired %d times, want once", n)
	}

	if !slices.Contains(fake.takeSets(), string(phoneA)+" Device1.Trusted=true") {
		t.Error("a phone that paired again was not trusted")
	}

	agent.mu.Lock()
	until := agent.until
	agent.mu.Unlock()

	if want := clk.now().Add(afterPair); !until.Equal(want) {
		t.Errorf("window ends %v, want %v", until, want)
	}
}
