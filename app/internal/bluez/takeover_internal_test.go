// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package bluez

import (
	"slices"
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
	start(t, fake)

	fake.connect(phoneA)
	time.Sleep(settle)

	if got := fake.takeDropped(); len(got) != 0 {
		t.Fatalf("the only phone connecting disconnected %v", got)
	}

	fake.connect(phoneB)
	waitFor(t, func() bool {
		fake.mu.Lock()
		defer fake.mu.Unlock()

		return len(fake.dropped) > 0
	})

	if got := fake.takeDropped(); !slices.Equal(got, []dbus.ObjectPath{phoneA}) {
		t.Fatalf("takeover disconnected %v, want only %s", got, phoneA)
	}

	// An unpaired device that connects (a stranger near the speaker) takes nothing over, nor
	// does a paired one that is not trusted.
	for _, dev := range []dbus.ObjectPath{adapterPath + "/dev_C", untrusted} {
		fake.connect(dev)
		time.Sleep(200 * time.Millisecond)

		if got := fake.takeDropped(); len(got) != 0 {
			t.Fatalf("%s connecting disconnected %v", dev, got)
		}
	}
}

// A bare link with a paired phone's address, without the audio link only its key opens (a
// device spoofing an absent phone), takes nothing over.
func TestSpoofedLinkTakesNothingOver(t *testing.T) {
	t.Parallel()

	fake := twoPhones(t)
	start(t, fake)

	fake.connect(phoneB)
	time.Sleep(settle)
	fake.link(phoneA)
	time.Sleep(300 * time.Millisecond)

	if got := fake.takeDropped(); len(got) != 0 {
		t.Fatalf("a link without an A2DP transport disconnected %v", got)
	}
}

// A bluetoothd that stops answering the device list holds a takeover for callTimeout at
// most: the signal loop goes on with the next signal.
func TestHungBlueZDoesNotBlockTheLoop(t *testing.T) {
	t.Parallel()

	fake := twoPhones(t)
	agent, _, _ := start(t, fake)
	lost := make(chan struct{}, 1)

	agent.OnLinkLost(func() { lost <- struct{}{} })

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
	fake.dropReason = reasonRemote // the worst case: what OnPhoneLeft answers with standby
	agent, _, _ := start(t, fake)
	left, lost := make(chan struct{}, 4), make(chan struct{}, 4)

	agent.OnPhoneLeft(func(<-chan struct{}) func() { return func() { left <- struct{}{} } })
	agent.OnLinkLost(func() { lost <- struct{}{} })

	fake.connect(phoneA)
	time.Sleep(settle) // A is the phone that plays when B comes
	fake.connect(phoneB)

	select {
	case <-left:
		t.Fatal("the phone disconnected for a takeover reached OnPhoneLeft")
	case <-lost:
		t.Fatal("the phone disconnected for a takeover reached OnLinkLost")
	case <-time.After(500 * time.Millisecond):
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
		t.Fatal("the only phone leaving did not reach OnPhoneLeft")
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
	start(t, fake)

	fake.connect(phoneA)
	time.Sleep(settle) // A is the phone that plays when B comes
	fake.connect(phoneB)
	fake.connect(phoneB) // a repeated signal with A already gone
	time.Sleep(300 * time.Millisecond)

	if got := fake.takeDropped(); !slices.Equal(got, []dbus.ObjectPath{phoneA}) {
		t.Fatalf("after B connected: disconnected %v, want %s once", got, phoneA)
	}

	fake.connect(phoneA)
	time.Sleep(300 * time.Millisecond)

	if got := fake.takeDropped(); !slices.Equal(got, []dbus.ObjectPath{phoneB}) {
		t.Fatalf("after A came back: disconnected %v, want %s once", got, phoneB)
	}

	time.Sleep(500 * time.Millisecond)

	if got := fake.takeDropped(); len(got) != 0 {
		t.Fatalf("nothing connected, yet the agent disconnected %v", got)
	}

	fake.mu.Lock()
	defer fake.mu.Unlock()

	if !fake.connected[phoneA] || fake.connected[phoneB] {
		t.Fatalf("connected %v, want only %s", fake.connected, phoneA)
	}
}
