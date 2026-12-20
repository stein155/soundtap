// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package bluez

import (
	"context"
	"strings"
	"time"

	"github.com/godbus/dbus/v5"

	"github.com/stein155/soundtap/app/internal/sysbus"
)

// takeoverForget is how long a device the agent disconnected for a takeover stays expected
// to go: its own Disconnected signal comes well within it, and a real loss later is
// handled as one again.
const takeoverForget = 10 * time.Second

// transportIface is an A2DP stream's object, under its device's path.
const transportIface = "org.bluez.MediaTransport1"

// interfacesAddedArgs is ObjectManager.InterfacesAdded's body: the object and its interfaces.
const interfacesAddedArgs = 2

// takeOver lets the trusted phone that just opened an audio link play alone (owner decision,
// 2026-12-20): every other connected device is disconnected. It runs on the session's
// signal loop, so decisions come one at a time; each reads BlueZ's connected list again,
// and the phone whose link came last as seen here is the one left.
//
// The trigger is an A2DP transport appearing (InterfacesAdded with MediaTransport1), not
// Device1 Connected: that is set for a bare ACL link, before any authentication, so a device
// sending the address of an absent paired phone would get it. A transport needs AVDTP, which
// BlueZ only runs on an encrypted link, so the newcomer holds the link key. It must also be
// paired and trusted; a phone that pairs in the window is trusted before its transport comes.
func (a *Agent) takeOver(ctx context.Context, conn *sysbus.Conn, sig *dbus.Signal) {
	newcomer := transportDevice(sig)
	if newcomer == "" {
		return
	}

	cctx, cancel := context.WithTimeout(ctx, callTimeout)
	objs, err := getManagedObjects(cctx, conn)

	cancel()

	if err != nil {
		a.log.Warn("bluetooth takeover: no device list", "err", err)
		// A transport needs an encrypted link, so its phone plays now: its departure must
		// still end Bluetooth. Only the eviction waits for the next transport.
		a.ownAudio(newcomer)

		return
	}

	dev := objs[newcomer][deviceIface]
	if !isTrue(dev["Connected"]) || !isTrue(dev["Paired"]) {
		return
	}

	a.ownAudio(newcomer)

	if !isTrue(dev["Trusted"]) {
		return
	}

	eachOnAdapter(objs, deviceIface, func(path dbus.ObjectPath, props map[string]dbus.Variant) {
		if path == newcomer || !isTrue(props["Connected"]) {
			return
		}

		a.expectGone(path)
		a.log.Info("bluetooth takeover: disconnecting the previous device", "device", path, "new", newcomer)

		cctx, cancel := context.WithTimeout(ctx, callTimeout)
		defer cancel()

		_, err := conn.Call(cctx, service, path, deviceIface, "Disconnect")
		if err != nil {
			a.mu.Lock()
			delete(a.takenOver, path)
			a.mu.Unlock()

			a.log.Warn("bluetooth takeover", "device", path, "err", err)
		}
	})
}

// transportDevice is the device whose A2DP transport an InterfacesAdded signal announces
// (/org/bluez/hci0/dev_XX/sepN/fdN gives /org/bluez/hci0/dev_XX); "" for any other signal.
func transportDevice(sig *dbus.Signal) dbus.ObjectPath {
	if len(sig.Body) < interfacesAddedArgs {
		return ""
	}

	path, _ := sig.Body[0].(dbus.ObjectPath)
	ifaces, _ := sig.Body[1].(map[string]map[string]dbus.Variant)

	return transportOwner(path, ifaces)
}

func transportOwner(path dbus.ObjectPath, ifaces map[string]map[string]dbus.Variant) dbus.ObjectPath {
	if _, transport := ifaces[transportIface]; !transport {
		return ""
	}

	return deviceOf(path)
}

// deviceOf is the adapter's device an object belongs to (/org/bluez/hci0/dev_XX/player0
// gives /org/bluez/hci0/dev_XX); "" for an object outside a device.
func deviceOf(path dbus.ObjectPath) dbus.ObjectPath {
	rest, ok := strings.CutPrefix(string(path), string(adapterPath)+"/")
	if !ok || !strings.HasPrefix(rest, "dev_") {
		return ""
	}

	dev, _, _ := strings.Cut(rest, "/")

	return adapterPath + "/" + dbus.ObjectPath(dev)
}

// ownAudio records that path's phone now plays: its departure ends Bluetooth, and any
// earlier phone's grace is over.
func (a *Agent) ownAudio(path dbus.ObjectPath) {
	a.mu.Lock()
	a.audioDevices[path] = true
	clear(a.departed)
	close(a.phoneBack)
	a.phoneBack = make(chan struct{})
	a.mu.Unlock()
}

// notePhone tells OnPhoneChanged when an AVRCP status comes from another phone than the
// last one, before that status is handed on.
func (a *Agent) notePhone(path dbus.ObjectPath) {
	a.mu.Lock()
	previous, changed := a.phone, a.phoneChanged
	a.phone = path
	a.mu.Unlock()

	if previous != "" && previous != path && changed != nil {
		changed()
	}
}

// expectGone notes that path is being disconnected for a takeover.
func (a *Agent) expectGone(path dbus.ObjectPath) {
	a.mu.Lock()
	defer a.mu.Unlock()

	now := a.now()

	for p, until := range a.takenOver {
		if !now.Before(until) {
			delete(a.takenOver, p)
		}
	}

	a.takenOver[path] = now.Add(takeoverForget)
}

// wasTakenOver reports whether path's disconnect was a takeover's.
func (a *Agent) wasTakenOver(path dbus.ObjectPath) bool {
	a.mu.Lock()
	defer a.mu.Unlock()

	until, ok := a.takenOver[path]

	return ok && a.now().Before(until)
}
