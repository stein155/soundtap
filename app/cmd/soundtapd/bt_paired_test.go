// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package main

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	"github.com/godbus/dbus/v5"

	"github.com/stein155/soundtap/app/internal/btctl"
	"github.com/stein155/soundtap/app/internal/dbustest"
	"github.com/stein155/soundtap/app/internal/speakerstate"
	"github.com/stein155/soundtap/app/internal/sysbus"
)

// fakeBlueZ serves BlueZ's object list with one device on a test bus, paired as paired says.
func fakeBlueZ(t *testing.T, paired *atomic.Bool) btctl.Bus {
	t.Helper()

	bus := dbustest.New(t)
	conn := bus.Connect(t)

	err := conn.ExportMethodTable(map[string]any{
		"GetManagedObjects": func() (map[dbus.ObjectPath]map[string]map[string]dbus.Variant, *dbus.Error) {
			return map[dbus.ObjectPath]map[string]map[string]dbus.Variant{
				"/org/bluez/hci0": {"org.bluez.Adapter1": {"Powered": dbus.MakeVariant(true)}},
				"/org/bluez/hci0/dev_02_00_00_00_00_01": {"org.bluez.Device1": {
					"Address": dbus.MakeVariant("02:00:00:00:00:01"),
					"Alias":   dbus.MakeVariant("Test phone"),
					"Paired":  dbus.MakeVariant(paired.Load()),
				}},
			}, nil
		},
	}, "/", "org.freedesktop.DBus.ObjectManager")
	if err != nil {
		t.Fatal(err)
	}

	_, err = conn.RequestName("org.bluez", 0)
	if err != nil {
		t.Fatal(err)
	}

	return func(ctx context.Context) (*sysbus.Conn, error) {
		return sysbus.Dial(ctx, bus.Addr, 5*time.Second)
	}
}

// waitPaired waits until BlueZ's answer, as the wake reads it, is want.
func waitPaired(t *testing.T, phone *pairedPhone, want bool) {
	t.Helper()

	for deadline := time.Now().Add(5 * time.Second); phone.paired.Load() != want; {
		if time.Now().After(deadline) {
			t.Fatalf("BlueZ's answer never reached the wake (paired %v)", want)
		}

		time.Sleep(10 * time.Millisecond)
	}
}

// standbyFromBluetoothThenWake wires the paired check to BlueZ as soundtapd does, with a phone
// paired at the start, plays Bluetooth, goes to standby with the phone paired as pairedAtStandby
// says, and wakes with the power key once BlueZ's answer on the way into standby is in.
func standbyFromBluetoothThenWake(t *testing.T, pairedAtStandby bool) speakerstate.StatusSnapshot {
	t.Helper()

	var paired atomic.Bool

	paired.Store(true)

	ctx := t.Context()
	spk := speakerstate.New()
	spk.OnBluetoothSelect(func() {})

	phone := wirePairedPhone(ctx, spk, fakeBlueZ(t, &paired))
	waitPaired(t, phone, true) // asked at the wiring, off the speaker's lock

	_ = spk.SetSource(ctx, sourceBluetooth)

	paired.Store(pairedAtStandby)

	_ = spk.EnterStandby(ctx)

	waitPaired(t, phone, pairedAtStandby) // asked again on the way into standby

	_ = spk.Key(ctx, "POWER")

	return spk.StatusSnapshot()
}

// Power on after standby from Bluetooth wakes on Bluetooth, paused, when BlueZ lists a paired
// phone. The check read BlueZ's tree on disk, which only root may read: as soundtapd's own
// user it found no phone and the wake went to the radio.
func TestStandbyFromBluetoothWakesOnBluetoothWhenBlueZListsAPairedPhone(t *testing.T) {
	t.Parallel()

	st := standbyFromBluetoothThenWake(t, true)
	if st.Source != sourceBluetooth {
		t.Fatalf("woke into %q, want Bluetooth", st.Source)
	}
}

// A phone forgotten before standby leaves no phone to call back: the wake goes to the radio.
func TestStandbyFromBluetoothWakesOnTheRadioWhenBlueZListsNoPairedPhone(t *testing.T) {
	t.Parallel()

	st := standbyFromBluetoothThenWake(t, false)
	if st.Source == sourceBluetooth {
		t.Fatal("woke into Bluetooth with nothing paired")
	}
}

// BlueZ that cannot be asked leaves the last answer: one failed ask on the way into standby
// does not send the wake to the radio.
func TestPairedPhoneKeepsTheLastAnswerWhenBlueZCannotBeAsked(t *testing.T) {
	t.Parallel()

	phone := &pairedPhone{bus: func(context.Context) (*sysbus.Conn, error) { return nil, context.DeadlineExceeded }}
	phone.paired.Store(true)
	phone.refresh(t.Context())

	if !phone.paired.Load() {
		t.Fatal("a failed ask forgot the paired phone")
	}
}
