// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package bluez

import (
	"log/slog"
	"testing"
	"time"

	"github.com/godbus/dbus/v5"
)

func TestLinkLostOnlyOnTimeout(t *testing.T) {
	t.Parallel()

	agent := New(slog.New(slog.DiscardHandler), func() string { return "x" })
	hit := make(chan struct{}, 4)

	agent.OnLinkLost(func() { hit <- struct{}{} })

	sig := func(reason string) {
		agent.deviceDisconnected(&dbus.Signal{
			Sender: "", Path: adapterPath + "/dev_X", Name: deviceIface + ".Disconnected",
			Body: []any{reason, ""}, Sequence: 0,
		})
	}
	sig("org.bluez.Reason.Remote")
	sig("org.bluez.Reason.Local")
	agent.deviceDisconnected(&dbus.Signal{
		Sender: "", Path: "", Name: deviceIface + ".Disconnected", Body: nil, Sequence: 0,
	})
	sig(reasonTimeout)

	select {
	case <-hit:
	case <-time.After(time.Second):
		t.Fatal("timeout did not call OnLinkLost")
	}

	select {
	case <-hit:
		t.Fatal("a non-timeout disconnect called OnLinkLost")
	case <-time.After(50 * time.Millisecond):
	}
}

// The signal reaches the agent over the bus, from BlueZ.
func TestLinkLostOverTheBus(t *testing.T) {
	t.Parallel()

	fake := newFake(t)
	agent, _, _ := start(t, fake)
	hit := make(chan struct{}, 1)

	agent.OnLinkLost(func() { hit <- struct{}{} })
	fake.emit(adapterPath+"/dev_X", deviceIface+".Disconnected", reasonTimeout, "Connection timed out")

	select {
	case <-hit:
	case <-time.After(5 * time.Second):
		t.Fatal("a Disconnected signal from BlueZ did not call OnLinkLost")
	}
}

// A phone leaving can be reported only as a property change, without a reason signal.
func TestConnectedFalseCallsPhoneLeft(t *testing.T) {
	t.Parallel()

	fake := twoPhones(t)
	agent, _, _ := start(t, fake)
	left := make(chan struct{}, 2)

	agent.OnPhoneLeft(func(<-chan struct{}) func() { return func() { left <- struct{}{} } })
	fake.connect(phoneA)

	waitFor(t, func() bool {
		agent.mu.Lock()
		defer agent.mu.Unlock()

		return agent.audioDevices[phoneA]
	})
	fake.emit(phoneA, propsIface+".PropertiesChanged", deviceIface,
		map[string]dbus.Variant{"Connected": dbus.MakeVariant(false)}, []string{})

	select {
	case <-left:
	case <-time.After(5 * time.Second):
		t.Fatal("Connected=false did not call OnPhoneLeft")
	}
}

// A timeout both starts recall and starts the same standby grace as a phone disconnect.
func TestLinkLossAlsoCallsPhoneLeft(t *testing.T) {
	t.Parallel()

	fake := twoPhones(t)
	agent, _, _ := start(t, fake)
	left, lost := make(chan struct{}, 1), make(chan struct{}, 1)

	agent.OnPhoneLeft(func(<-chan struct{}) func() { return func() { left <- struct{}{} } })
	agent.OnLinkLost(func() { lost <- struct{}{} })

	fake.mu.Lock()
	fake.dropReason = reasonTimeout
	fake.mu.Unlock()
	fake.connect(phoneA)

	waitFor(t, func() bool {
		agent.mu.Lock()
		defer agent.mu.Unlock()

		return agent.audioDevices[phoneA]
	})
	fake.drop(phoneA)

	for _, hit := range []<-chan struct{}{left, lost} {
		select {
		case <-hit:
		case <-time.After(5 * time.Second):
			t.Fatal("link loss did not call both hooks")
		}
	}
}

// A reconnect closes the channel given to an earlier disconnect's standby hook.
func TestReconnectCancelsPhoneLeft(t *testing.T) {
	t.Parallel()

	fake := twoPhones(t)
	agent, _, ctx := start(t, fake)
	left := make(chan (<-chan struct{}), 1)

	agent.OnPhoneLeft(func(back <-chan struct{}) func() {
		return func() {
			left <- back

			select {
			case <-back:
			case <-ctx.Done():
			}
		}
	})
	fake.connect(phoneA)

	waitFor(t, func() bool {
		agent.mu.Lock()
		defer agent.mu.Unlock()

		return agent.audioDevices[phoneA]
	})
	fake.emit(phoneA, propsIface+".PropertiesChanged", deviceIface,
		map[string]dbus.Variant{"Connected": dbus.MakeVariant(false)}, []string{})

	var back <-chan struct{}

	select {
	case back = <-left:
	case <-time.After(5 * time.Second):
		t.Fatal("disconnect did not start the hook")
	}

	fake.link(phoneA)

	select {
	case <-back:
	case <-time.After(5 * time.Second):
		t.Fatal("reconnect did not cancel the hook")
	}
}
