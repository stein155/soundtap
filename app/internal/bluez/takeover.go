// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package bluez

import (
	"context"
	"errors"
	"math"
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
// and the phone whose link came last is the one left. That list can already hold a phone
// that connected after the newcomer, its transport's signal still queued behind this one: at
// setup, on a loop running late, or a phone that left and came back. BlueZ sends every signal
// before its reply to the list, and the queue takes signals in order, so a transport in the
// list that the loop has not handled yet came after the newcomer's. Its device is left
// alone, trusted or not: one that pairs in the window is trusted by its Paired signal, also
// still queued, and then takes over with its own transport. A transport whose signal the
// queue dropped is never handled; resync deals with it.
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

	a.loop.seen[sig.Body[0].(dbus.ObjectPath)] = a.loop.gen //nolint:forcetypeassert // transportDevice checked it
	// An output's link is this speaker's own call (ADR 0154): it takes nothing over.
	if a.isOutput(newcomer) {
		return
	}
	// A phone the agent let pair again in the window: BlueZ leaves Paired true and sends no
	// signal, so its first transport, which needs the new key, stands for that signal.
	a.mu.Lock()

	repaired := a.repaired == newcomer
	if repaired {
		a.repaired = ""
	}
	a.mu.Unlock()

	if repaired {
		a.pairedInWindow(ctx, conn, newcomer, "again", true)
	}

	a.evictFor(ctx, conn, newcomer, unseenOnly)
}

// unseenOnly makes evictFor spare only devices with a transport the loop has not handled.
const unseenOnly = math.MaxUint64

// evictFor disconnects every connected device but newcomer, if newcomer is a connected,
// paired and trusted device in BlueZ's list. A connected and paired device with a transport
// the loop has not handled, or handled in generation newerFrom or later, is left: it came
// later than the newcomer.
func (a *Agent) evictFor(ctx context.Context, conn *sysbus.Conn, newcomer dbus.ObjectPath, newerFrom uint64) {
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

	newer := map[dbus.ObjectPath]bool{}

	for path, ifaces := range objs {
		dev := transportOwner(path, ifaces)
		if gen, ok := a.loop.seen[path]; dev != "" && (!ok || gen >= newerFrom) {
			newer[dev] = true
		}
	}

	dev := objs[newcomer][deviceIface]
	if !isTrue(dev["Connected"]) || !isTrue(dev["Paired"]) {
		return
	}

	a.ownAudio(newcomer)

	if !isTrue(dev["Trusted"]) {
		return
	}

	outputs := map[dbus.ObjectPath]bool{}

	eachOnAdapter(objs, deviceIface, func(path dbus.ObjectPath, _ map[string]dbus.Variant) {
		outputs[path] = a.isOutput(path)
	})

	eachOnAdapter(objs, deviceIface, func(path dbus.ObjectPath, props map[string]dbus.Variant) {
		// An output plays this speaker's mix; it rests by itself while a phone plays.
		if path == newcomer || outputs[path] || !isTrue(props["Connected"]) ||
			(newer[path] && isTrue(props["Paired"])) {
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

// followDrops ends the generation when the queue has dropped signals since last noticed,
// and runs the resync then due once every signal before them is handled.
func (a *Agent) followDrops(ctx context.Context, conn *sysbus.Conn) {
	if d := conn.Dropped(); d != a.loop.dropped {
		a.loop.dropped = d
		if !a.loop.resyncDue {
			a.loop.gen++
			a.loop.resyncDue = true
		}
	}

	if !a.loop.resyncDue || a.loop.resyncWait || len(a.loop.backlog) > 0 || len(conn.Signals()) > 0 {
		return
	}

	err := a.resync(ctx, conn)
	if err != nil {
		a.log.Warn("bluetooth resync after dropped signals", "err", err)
		// Bursts that drop signals during every lookup would otherwise start one lookup after
		// another, the tick never run.
		a.loop.resyncWait = true

		return
	}

	a.loop.resyncDue = false
}

// errDroppedAgain ends a resync whose lookup saw more signals dropped: it runs again once
// the queue is empty.
var errDroppedAgain = errors.New("more signals were dropped during the lookup")

// resync makes up for signals the queue dropped, once the loop has handled every signal
// that came before them. A transport in BlueZ's list whose signal came during the lookup is
// queued behind it, newer, and left to the loop. Any other transport the loop has not
// handled lost its signal. Each such transport takes over now, leaving the others like it
// and every transport handled since the drop was noticed: their order against a lost one is
// unknown, so a newer phone may stay beside an older one but never loses to it. Transports
// gone from the list are forgotten. A resync grants no trust: a phone whose Paired signal
// was lost stays untrusted, and is paired again in a window (owner decision, 2026-12-22).
func (a *Agent) resync(ctx context.Context, conn *sysbus.Conn) error {
	cctx, cancel := context.WithTimeout(ctx, callTimeout)
	objs, err := getManagedObjects(cctx, conn)

	cancel()

	if err != nil {
		return err
	}

	pending := a.takeQueue(conn)
	if conn.Dropped() != a.loop.dropped {
		return errDroppedAgain
	}

	seen := map[dbus.ObjectPath]uint64{}

	var lost []dbus.ObjectPath

	for path, ifaces := range objs {
		if transportOwner(path, ifaces) == "" {
			continue
		}

		if gen, ok := a.loop.seen[path]; ok {
			seen[path] = gen
		} else if !pending[path] {
			lost = append(lost, path)
		}
	}

	a.loop.seen = seen

	for _, path := range lost {
		if !a.isOutput(deviceOf(path)) {
			a.evictFor(ctx, conn, deviceOf(path), a.loop.gen)
		}
	}

	for _, path := range lost {
		a.loop.seen[path] = a.loop.gen
	}

	return nil
}

// takeQueue moves the signals waiting in the queue to the end of the backlog and returns the
// transports they announce. BlueZ sends every signal before its reply, so after a lookup
// they announce every transport in its answer that the loop has yet to handle, but for those
// whose signal was dropped.
func (a *Agent) takeQueue(conn *sysbus.Conn) map[dbus.ObjectPath]bool {
	announced := map[dbus.ObjectPath]bool{}

	for range len(conn.Signals()) {
		sig := <-conn.Signals()
		a.loop.backlog = append(a.loop.backlog, sig)

		if transportDevice(sig) != "" {
			announced[sig.Body[0].(dbus.ObjectPath)] = true //nolint:forcetypeassert // transportDevice checked it
		}
	}

	return announced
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

// notePhone tells Hooks.PhoneChanged when an AVRCP status comes from another phone than the
// last one, before that status is handed on.
func (a *Agent) notePhone(path dbus.ObjectPath) {
	a.mu.Lock()
	previous := a.phone
	a.phone = path
	a.mu.Unlock()

	if previous != "" && previous != path && a.hooks.PhoneChanged != nil {
		a.hooks.PhoneChanged()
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
