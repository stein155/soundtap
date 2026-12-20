// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package bluez

import (
	"github.com/godbus/dbus/v5"

	"github.com/stein155/soundtap/app/internal/safego"
)

// BlueZ's Device1.Disconnected reasons: reasonTimeout for a link that was lost (the phone
// walked out of range) rather than closed by either side, reasonRemote for one the phone
// closed (its user disconnected the speaker or turned Bluetooth off).
const (
	reasonTimeout = "org.bluez.Reason.Timeout"
	reasonRemote  = "org.bluez.Reason.Remote"
)

// OnLinkLost sets what runs when a connected device's link times out. Stock retries the
// paired list then. The Connected property independently triggers OnPhoneLeft.
func (a *Agent) OnLinkLost(f func()) {
	a.mu.Lock()
	defer a.mu.Unlock()

	a.linkLost = f
}

// OnPhoneLeft sets what runs when a device disconnects. The channel closes on reconnection.
func (a *Agent) OnPhoneLeft(f func(<-chan struct{}) func()) {
	a.mu.Lock()
	defer a.mu.Unlock()

	a.phoneLeft = f
}

// OnPaired sets what runs once a device has paired and been trusted in the window, so the
// speaker can stay on Bluetooth for the new phone (owner decision, 2026-12-01).
func (a *Agent) OnPaired(f func()) {
	a.mu.Lock()
	defer a.mu.Unlock()

	a.paired = f
}

// deviceDisconnected handles Device1.Disconnected(reason, message), BlueZ 5.68 and later.
func (a *Agent) deviceDisconnected(sig *dbus.Signal) {
	a.clearDevicePlayerStates(sig.Path)

	if len(sig.Body) == 0 {
		return
	}

	// The agent closed this link itself for a newer phone: no recall, no standby.
	if a.wasTakenOver(sig.Path) {
		a.log.Info("bluetooth device disconnected for a newer one", "device", sig.Path)

		return
	}

	if sig.Body[0] != reasonTimeout {
		return
	}

	a.mu.Lock()
	run := a.linkLost
	a.mu.Unlock()

	if run != nil {
		a.log.Info("bluetooth link lost", "device", sig.Path)
		safego.Go("bluez.linkLost", run)
	}
}
