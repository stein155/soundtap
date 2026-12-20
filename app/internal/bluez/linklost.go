// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package bluez

import (
	"strings"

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
// paired list then; a phone whose user disconnected it on purpose (reason Remote) is not
// retried but goes to OnPhoneLeft, which can put the speaker in standby.
func (a *Agent) OnLinkLost(f func()) {
	a.mu.Lock()
	defer a.mu.Unlock()

	a.linkLost = f
}

// OnPhoneLeft sets what runs when a connected device closed its link itself (reason Remote):
// the phone's user is done with the speaker.
func (a *Agent) OnPhoneLeft(f func()) {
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
	if len(sig.Body) == 0 {
		return
	}

	// The agent closed this link itself for a newer phone: no recall, no standby.
	if a.wasTakenOver(sig.Path) {
		a.log.Info("bluetooth device disconnected for a newer one", "device", sig.Path)

		return
	}

	a.mu.Lock()
	for path := range a.playerStates {
		if strings.HasPrefix(string(path), string(sig.Path)+"/") {
			delete(a.playerStates, path)
		}
	}

	hooks := map[any]func(){reasonTimeout: a.linkLost, reasonRemote: a.phoneLeft}
	a.mu.Unlock()

	run := hooks[sig.Body[0]]
	if run == nil {
		return
	}

	if sig.Body[0] == reasonTimeout {
		a.log.Info("bluetooth link lost", "device", sig.Path)
		safego.Go("bluez.linkLost", run)

		return
	}

	a.log.Info("bluetooth phone disconnected", "device", sig.Path)
	safego.Go("bluez.phoneLeft", run)
}
