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

	if a.hooks.LinkLost != nil {
		a.log.Info("bluetooth link lost", "device", sig.Path)
		safego.Go("bluez.linkLost", a.hooks.LinkLost)
	}
}
