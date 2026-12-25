// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package bluez

import (
	"slices"
	"testing"

	"github.com/godbus/dbus/v5"
)

// outputHooks has the device at output be a Bluetooth output (ADR 0153).
func outputHooks(output dbus.ObjectPath) Hooks {
	hooks := noHooks()
	hooks.Output = func(device dbus.ObjectPath) bool { return device == output }

	return hooks
}

// While soundtapd pairs an output, the agent answers that one device, PIN included, without
// a pairing window; any other device is still refused, and so is that one afterwards.
func TestExpectAnswersOnlyTheOutputBeingPaired(t *testing.T) {
	t.Parallel()

	fake := newFake(t)
	agent, clk, _ := start(t, fake)

	output, other := adapterPath+"/dev_X", adapterPath+"/dev_Y"
	asks := func(dev dbus.ObjectPath) map[string]string {
		return map[string]string{
			"RequestPinCode":       fake.ask("RequestPinCode", dev),
			"RequestPasskey":       fake.ask("RequestPasskey", dev),
			"RequestConfirmation":  fake.ask("RequestConfirmation", dev, uint32(123456)),
			"RequestAuthorization": fake.ask("RequestAuthorization", dev),
			"AuthorizeService":     fake.ask("AuthorizeService", dev, a2dpSink),
		}
	}

	done := agent.Expect(output)

	for member, got := range asks(output) {
		if got != "" {
			t.Errorf("%s for the output being paired: %q", member, got)
		}
	}

	for member, got := range asks(other) {
		if got != "org.bluez.Error.Rejected" {
			t.Errorf("%s for another device: %q", member, got)
		}
	}
	// Not a profile a speaker offers: refused even for the output.
	if got := fake.ask("AuthorizeService", output, "00001124-0000-1000-8000-00805f9b34fb"); got == "" {
		t.Error("a keyboard profile was authorized")
	}

	done()

	if got := fake.ask("RequestConfirmation", output, uint32(1)); got != "org.bluez.Error.Rejected" {
		t.Errorf("after the pairing: %q", got)
	}
	// A pairing that never ended stops being answered after a minute.
	agent.Expect(output)
	clk.add(expectFor)

	if got := fake.ask("RequestConfirmation", output, uint32(1)); got != "org.bluez.Error.Rejected" {
		t.Errorf("a minute later: %q", got)
	}
}

// An output that connects takes no phone's place, and a phone that connects does not drop
// the output: one plays to the speaker, the speaker plays to the other.
func TestOutputsAndTakeover(t *testing.T) {
	t.Parallel()

	for _, order := range [][]dbus.ObjectPath{{phoneA, phoneB}, {phoneB, phoneA}} {
		fake := twoPhones(t)
		fake.addMarker()
		agent, _, _ := startWith(t, fake, outputHooks(phoneB))

		for _, dev := range order {
			fake.connect(dev)
			fake.handled(t, agent)
		}

		if got := fake.takeDropped(); len(got) != 0 {
			t.Errorf("connecting %v disconnected %v", order, got)
		}
	}
}

// Clearing the pairings is for phones: the outputs stay paired.
func TestClearLeavesOutputs(t *testing.T) {
	t.Parallel()

	output := adapterPath + "/dev_B"
	fake := newFake(t,
		device{path: adapterPath + "/dev_A", paired: true, trusted: true},
		device{path: output, paired: true, trusted: true})
	agent, _, ctx := startWith(t, fake, outputHooks(output))

	n, err := agent.Clear(ctx)
	if err != nil || n != 1 {
		t.Fatalf("Clear = %d, %v", n, err)
	}

	fake.mu.Lock()
	defer fake.mu.Unlock()

	if !slices.Equal(fake.removed, []dbus.ObjectPath{adapterPath + "/dev_A"}) {
		t.Errorf("removed %v", fake.removed)
	}
}
