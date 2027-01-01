// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

// Package bluez is soundtapd's Bluetooth pairing policy (ADR 0114): a real
// org.bluez.Agent1 over D-Bus, the pairing window, the adapter's name, and clearing
// pairings. bt.sh still starts the stack (attach, bluetoothd, bluealsa); everything that
// decides who may pair lives here, with tests.
//
// The rules are ADR 0055's: outside a window opened from the app or the key, the speaker
// cannot be found and the agent says no. Inside it, just-works pairing is accepted, and only
// the A2DP and AVRCP profiles. A device that pairs in the window is trusted, so it
// reconnects later without asking, and the window then ends 15 s on.
package bluez

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/godbus/dbus/v5"

	"github.com/stein155/soundtap/app/internal/safego"
	"github.com/stein155/soundtap/app/internal/sysbus"
)

const (
	service     = "org.bluez"
	adapterPath = dbus.ObjectPath("/org/bluez/hci0")
	agentPath   = dbus.ObjectPath("/org/soundtap/agent")
	propsIface  = "org.freedesktop.DBus.Properties"

	objectManagerIface = "org.freedesktop.DBus.ObjectManager"

	// PairWindow is how long the speaker can be found: stock's ready-to-pair state lasts
	// five minutes ("Starting 5 min deactivation timeout").
	PairWindow = 5 * time.Minute
	// afterPair keeps the window a little longer once a phone paired: its first A2DP link
	// may still need an answer from the agent.
	afterPair = 15 * time.Second
)

// How Run retries the bus and how often a session looks at the window.
const (
	firstRetry   = time.Second      // a bluetoothd restart is picked up within a second
	retryGrowth  = 2                // each failed session doubles the wait
	maxRetry     = 10 * time.Second // the longest wait between sessions
	busTimeout   = 5 * time.Second  // the handshake with the bus
	tickEvery    = 5 * time.Second  // closing an expired window, following the name
	callTimeout  = 5 * time.Second  // one property write
	adapterRetry = 250 * time.Millisecond
)

// The bodies of the signals a session reads: NameOwnerChanged's name, old owner and new
// owner; PropertiesChanged's interface and changed properties (and the invalidated ones).
const (
	nameOwnerChangedArgs  = 3
	propertiesChangedArgs = 2
)

const agentIface = "org.bluez.Agent1"

// ErrNotRunning is what Pair and Clear return while BlueZ is not on the bus.
var ErrNotRunning = errors.New("bluetooth is not running")

var (
	errBlueZGone = errors.New("bluetoothd left the bus")
	errBusClosed = errors.New("bus connection closed")
)

// rejected is the agent's no.
func rejected() *dbus.Error {
	return dbus.NewError("org.bluez.Error.Rejected", []any{"not in a pairing window"})
}

// Hooks are how the agent tells the daemon what happens on Bluetooth. They are fixed by New,
// before Run starts, and any of them may be nil.
type Hooks struct {
	// WantTrack keeps the bus quiet while Bluetooth is not the source: SetTrack and
	// PlayerStatus are only called while it says yes.
	WantTrack func() bool
	// SetTrack gets the connected phone's name and its track whenever they are read: on each
	// change BlueZ signals and on the agent's tick, so a phone that was already playing shows
	// too.
	SetTrack func(phone string, t Track)
	// PlayerStatus hears an AVRCP Status change, not a snapshot.
	PlayerStatus func(status string)
	// PhoneChanged runs when an AVRCP status comes from another phone than the last one,
	// before PlayerStatus hears that status.
	PhoneChanged func()
	// PhoneConnected runs when a phone's link comes up, a phone coming back included, with
	// that phone's device.
	PhoneConnected func(phone dbus.ObjectPath)
	// PhoneStarted runs, whatever the source, when a phone's AVRCP player turns from paused
	// or stopped to playing: someone started it. A player's first status is no start, except
	// the first status of a phone whose link just came up: a phone that connects, or comes
	// back, already playing was started.
	PhoneStarted func()
	// Paired runs once a device has paired and been trusted in the window, so the speaker can
	// stay on Bluetooth for the new phone (owner decision, 2026-12-01).
	Paired func()
	// LinkLost runs when a connected device's link times out. Stock retries the paired list
	// then. The Connected property independently triggers PhoneLeft.
	LinkLost func()
	// PhoneLeft runs when an audio device disconnects. The channel closes on reconnection;
	// the func it returns, if any, runs on its own goroutine.
	PhoneLeft func(back <-chan struct{}) func()
	// Output reports whether a device is a Bluetooth output: a speaker this one plays to
	// (ADR 0154). An output is no phone: its link takes nothing over and is never taken
	// over, its departure ends nothing, and clearing the pairings leaves it. Called
	// without the agent's lock.
	Output func(device dbus.ObjectPath) bool
}

// Agent keeps BlueZ in line with the pairing policy. The zero value is not usable; use New.
type Agent struct {
	log   *slog.Logger
	now   func() time.Time
	bus   string
	name  func() string
	hooks Hooks

	mu      sync.Mutex
	conn    *sysbus.Conn // nil while BlueZ or the bus is away
	until   time.Time    // end of the pairing window; zero when closed
	closing bool         // the window ended but closing it has not worked yet
	alias   string       // what the adapter was told

	playerStates map[dbus.ObjectPath]string
	linkedUp     map[dbus.ObjectPath]bool // devices whose link came up, until their first status
	phoneBack    chan struct{}
	departed     map[dbus.ObjectPath]bool
	audioDevices map[dbus.ObjectPath]bool
	phone        dbus.ObjectPath               // the device of the last AVRCP status, see notePhone
	takenOver    map[dbus.ObjectPath]time.Time // see takeOver: devices it disconnected, until when
	// expected is the one device soundtapd pairs as an output (Expect), until expectedUntil.
	expected      dbus.ObjectPath
	expectedUntil time.Time
	// repaired is a device the agent let pair again in the window, see takeOver.
	repaired dbus.ObjectPath

	loop loopState
}

// loopState is what the session loop alone touches. backlog holds the signals setup or a
// resync took off the queue to see which transports in BlueZ's list are still to be handled;
// the loop handles them, in order, before the queue. seen holds the transports the loop has
// handled or found at setup, each with the generation it was in; a generation ends when the
// queue is noticed to have dropped signals, and resync, due then, runs once the queue is empty.
type loopState struct {
	backlog   []*dbus.Signal
	seen      map[dbus.ObjectPath]uint64
	gen       uint64
	dropped   uint64 // the queue's drop count, as last noticed
	resyncDue bool
	// resyncWait holds a failed resync's retry until the next tick.
	resyncWait bool
}

// New returns an agent for the system bus. name gives the speaker's name for the adapter's
// alias, as phones list it.
//
//nolint:gocritic // hugeParam: hooks are fixed here, the agent keeps its own copy
func New(log *slog.Logger, name func() string, hooks Hooks) *Agent {
	return &Agent{
		log: log, now: time.Now, bus: sysbus.Address, name: name, hooks: hooks,
		phoneBack: make(chan struct{}), departed: map[dbus.ObjectPath]bool{}, linkedUp: map[dbus.ObjectPath]bool{},
		audioDevices: map[dbus.ObjectPath]bool{}, takenOver: map[dbus.ObjectPath]time.Time{},
		loop: loopState{
			seen: map[dbus.ObjectPath]uint64{},
		},
	}
}

// Run keeps the agent registered until ctx ends: it connects, waits for BlueZ, registers,
// and starts over whenever bluetoothd or the bus goes away. bt.sh restarts bluetoothd, and a
// new bluetoothd knows no agent.
func (a *Agent) Run(ctx context.Context) {
	for wait := firstRetry; ctx.Err() == nil; {
		err := a.session(ctx)
		if a.registered() {
			wait = firstRetry // it worked: a bluetoothd restart is picked up within a second
		}

		a.setConn(nil)

		if ctx.Err() != nil {
			return
		}

		if err != nil && !errors.Is(err, errBlueZGone) {
			a.log.Debug("bluetooth agent", "err", err)
		}

		select {
		case <-ctx.Done():
		case <-time.After(wait):
		}

		wait = min(wait*retryGrowth, maxRetry)
	}
}

// Pairing reports whether the pairing window is open, for the ST20 panel.
func (a *Agent) Pairing() bool {
	a.mu.Lock()
	defer a.mu.Unlock()

	return a.windowOpenLocked()
}

// Pair opens the pairing window (POST /api/bluetooth/pair, the Bluetooth key's hold).
func (a *Agent) Pair(ctx context.Context) error {
	a.mu.Lock()

	conn := a.conn
	if conn == nil {
		a.mu.Unlock()

		return ErrNotRunning
	}

	a.until = a.now().Add(PairWindow)
	a.closing = false
	a.repaired = ""
	a.mu.Unlock()

	err := applyOpen(ctx, conn)
	if err != nil {
		return err
	}

	a.log.Info("bluetooth pairing window open", "seconds", int(PairWindow.Seconds()))

	return nil
}

// expectFor bounds how long Expect answers for a device: a pairing that has not ended by
// then failed.
const expectFor = time.Minute

// Expect has the agent answer yes for device while soundtapd pairs it as an output: the
// owner picked that device on the Group page, and this speaker calls it, so no pairing
// window opens and the speaker stays unfound (ADR 0154). An old device that asks for a PIN
// gets 0000. The func it returns ends that; so does the next Expect.
func (a *Agent) Expect(device dbus.ObjectPath) func() {
	a.mu.Lock()
	a.expected, a.expectedUntil = device, a.now().Add(expectFor)
	a.mu.Unlock()

	return func() {
		a.mu.Lock()
		defer a.mu.Unlock()

		if a.expected == device {
			a.expected, a.expectedUntil = "", time.Time{}
		}
	}
}

// Clear forgets every paired device but the outputs (POST /api/bluetooth/clear; no key
// hold clears them). It returns how many it removed.
func (a *Agent) Clear(ctx context.Context) (int, error) {
	a.mu.Lock()
	conn := a.conn
	a.mu.Unlock()

	if conn == nil {
		return 0, ErrNotRunning
	}

	devs, err := devices(ctx, conn)
	if err != nil {
		return 0, err
	}

	removed := 0

	var errs []error

	for _, d := range devs {
		if !d.paired || a.isOutput(d.path) {
			continue
		}

		_, err := conn.Call(ctx, service, adapterPath, "org.bluez.Adapter1", "RemoveDevice", d.path)
		if err != nil {
			errs = append(errs, err)

			continue
		}

		removed++
	}

	a.log.Info("bluetooth pairings cleared", "removed", removed, "failed", len(errs))

	return removed, errors.Join(errs...)
}

// DropIdle disconnects every connected phone but those in keep: Bluetooth was left a minute
// ago, and stock drops an idle link then. A phone that connected since is no idle one
// (followBluetooth). An output is this speaker's own link (ADR 0154) and stays.
func (a *Agent) DropIdle(ctx context.Context, keep []dbus.ObjectPath) error {
	a.mu.Lock()
	conn := a.conn
	a.mu.Unlock()

	if conn == nil {
		return ErrNotRunning
	}

	devs, err := devices(ctx, conn)
	if err != nil {
		return err
	}

	var errs []error

	for _, d := range devs {
		if !d.connected || a.isOutput(d.path) || slices.Contains(keep, d.path) {
			continue
		}

		_, err := conn.Call(ctx, service, d.path, deviceIface, "Disconnect")
		if err != nil {
			errs = append(errs, err)
		}
	}

	return errors.Join(errs...)
}

// expectingLocked reports whether device is the output being paired. The caller holds mu.
func (a *Agent) expectingLocked(device dbus.ObjectPath) bool {
	return device != "" && device == a.expected && a.now().Before(a.expectedUntil)
}

// isOutput reports whether device is a Bluetooth output. Call it without mu.
func (a *Agent) isOutput(device dbus.ObjectPath) bool {
	return a.hooks.Output != nil && device != "" && a.hooks.Output(device)
}

// session is one connection to the bus, for as long as BlueZ stays on it.
func (a *Agent) session(ctx context.Context) error {
	conn, err := sysbus.Dial(ctx, a.bus, busTimeout)
	if err != nil {
		return fmt.Errorf("system bus: %w", err)
	}
	defer func() { _ = conn.Close() }()

	err = conn.ExportMethodTable(a.agentMethods(), agentPath, agentIface)
	if err != nil {
		return fmt.Errorf("export the agent: %w", err)
	}

	err = subscribe(ctx, conn)
	if err != nil {
		return err
	}

	err = a.setup(ctx, conn)
	if err != nil {
		return err
	}

	a.mu.Lock()
	a.playerStates = nil
	clear(a.linkedUp) // a phone connected before this bluetoothd is no link just come up
	a.mu.Unlock()

	a.setConn(conn)
	a.log.Info("bluetooth pairing agent registered", "alias", a.alias)

	tick := time.NewTicker(tickEvery)
	defer tick.Stop()

	for {
		a.followDrops(ctx, conn)

		if len(a.loop.backlog) > 0 && ctx.Err() == nil {
			sig := a.loop.backlog[0]
			a.loop.backlog = a.loop.backlog[1:]

			err := a.handleSignal(ctx, conn, sig)
			if err != nil {
				return err
			}

			continue
		}

		select {
		case <-ctx.Done():
			return nil
		case <-conn.Done():
			return errBusClosed
		case sig := <-conn.Signals():
			err := a.handleSignal(ctx, conn, sig)
			if err != nil {
				return err
			}
		case <-tick.C:
			a.tick(ctx, conn)
		}
	}
}

// handleSignal acts on one signal the match rules let through; errBlueZGone ends the
// session.
func (a *Agent) handleSignal(ctx context.Context, conn *sysbus.Conn, sig *dbus.Signal) error {
	switch sig.Name {
	case "org.freedesktop.DBus.NameOwnerChanged":
		if len(sig.Body) == nameOwnerChangedArgs && sig.Body[0] == service && sig.Body[2] == "" {
			a.log.Info("bluetoothd left the bus; waiting for it to come back")

			return errBlueZGone
		}
	case deviceIface + ".Disconnected":
		a.deviceDisconnected(sig)
	case propsIface + ".PropertiesChanged":
		if len(sig.Body) > 0 && sig.Body[0] == playerIface {
			a.playerStatusChanged(sig)
			a.followTrack(ctx, conn)

			return nil
		}

		a.devicePropertiesChanged(ctx, conn, sig)
	case objectManagerIface + ".InterfacesAdded":
		a.takeOver(ctx, conn, sig)
	case objectManagerIface + ".InterfacesRemoved":
		a.deviceRemoved(sig)
	default: // nothing else is asked for
	}

	return nil
}

// setup registers the agent on a BlueZ that just appeared and puts the adapter in the
// state the policy says: named, every paired device trusted, the window as it stands.
func (a *Agent) setup(ctx context.Context, conn *sysbus.Conn) error {
	_, err := conn.Call(ctx, service, "/org/bluez", "org.bluez.AgentManager1", "RegisterAgent",
		agentPath, "NoInputNoOutput")
	if err != nil {
		return fmt.Errorf("register the agent: %w", err)
	}

	_, err = conn.Call(ctx, service, "/org/bluez", "org.bluez.AgentManager1", "RequestDefaultAgent", agentPath)
	if err != nil {
		return fmt.Errorf("make the agent the default: %w", err)
	}

	waitAdapter(ctx, conn)

	err = setProp(ctx, conn, adapterPath, "org.bluez.Adapter1", "Powered", true)
	if err != nil {
		a.log.Warn("bluetooth power on", "err", err)
	}

	a.mu.Lock()
	a.alias = ""
	a.mu.Unlock()
	a.followName(ctx, conn)
	// Pairing only ever happens inside a window, so every paired device is one to trust;
	// this also covers pairings made before the window existed.
	devs, err := devices(ctx, conn)
	if err != nil {
		return err
	}

	err = a.rememberAudio(ctx, conn)
	if err != nil {
		return err
	}

	for _, d := range devs {
		if d.paired && !d.trusted {
			err := setProp(ctx, conn, d.path, deviceIface, "Trusted", true)
			if err != nil {
				a.log.Warn("bluetooth trust", "device", d.path, "err", err)
			}
		}
	}

	a.mu.Lock()

	open := a.windowOpenLocked()
	if !open {
		a.closing = true // like stock, a start opens no window
	}
	a.mu.Unlock()

	if open {
		return applyOpen(ctx, conn)
	}

	a.tick(ctx, conn)

	return nil
}

func (a *Agent) setConn(conn *sysbus.Conn) {
	a.mu.Lock()
	a.conn = conn
	a.mu.Unlock()
}

func (a *Agent) registered() bool {
	a.mu.Lock()
	defer a.mu.Unlock()

	return a.conn != nil
}

func (a *Agent) windowOpenLocked() bool { return !a.until.IsZero() && a.now().Before(a.until) }

// tick closes an expired window and follows a rename. Closing is retried until it works.
//
// Two things measured on the Wireless Link shape the close: BlueZ's own DiscoverableTimeout
// leaves the controller answering inquiries while it reports Discoverable: no, so main.conf
// has 0 and the close is a real write; and writing Discoverable false also turns connectable
// off, so a paired phone could not connect until Connectable goes back on.
func (a *Agent) tick(ctx context.Context, conn *sysbus.Conn) {
	a.mu.Lock()
	if !a.until.IsZero() && !a.windowOpenLocked() {
		a.until = time.Time{}
		a.closing = true
	}

	closing := a.closing
	a.mu.Unlock()

	a.loop.resyncWait = false

	if closing {
		err := setProp(ctx, conn, adapterPath, "org.bluez.Adapter1", "Discoverable", false)
		if err == nil {
			err = setProp(ctx, conn, adapterPath, "org.bluez.Adapter1", "Pairable", false)
		}

		if err == nil {
			err = setProp(ctx, conn, adapterPath, "org.bluez.Adapter1", "Connectable", true)
		}

		a.mu.Lock()
		if err == nil && a.until.IsZero() {
			a.closing = false
		}
		a.mu.Unlock()

		if err == nil {
			a.log.Info("bluetooth pairing window closed")
		}
	}

	a.followName(ctx, conn)
	a.followTrack(ctx, conn)
}

// followName sets the adapter's alias to the speaker's name. Without one BlueZ advertises
// the hostname, the same on every speaker we build.
func (a *Agent) followName(ctx context.Context, conn *sysbus.Conn) {
	name := strings.TrimSpace(a.name())
	a.mu.Lock()
	same := name == "" || name == a.alias
	a.mu.Unlock()

	if same {
		return
	}

	err := setProp(ctx, conn, adapterPath, "org.bluez.Adapter1", "Alias", name)
	if err != nil {
		a.log.Warn("bluetooth rename", "name", name, "err", err)

		return
	}

	a.mu.Lock()
	a.alias = name
	a.mu.Unlock()
}

// devicePropertiesChanged trusts a device that paired inside the window.
func (a *Agent) devicePropertiesChanged(ctx context.Context, conn *sysbus.Conn, sig *dbus.Signal) {
	if len(sig.Body) < propertiesChangedArgs || sig.Body[0] != deviceIface {
		return
	}

	changed, _ := sig.Body[1].(map[string]dbus.Variant)
	a.deviceConnectionChanged(sig.Path, changed)

	paired, bonded := false, false

	for _, key := range []string{"Paired", "Bonded"} {
		if v, ok := changed[key]; ok && isTrue(v) {
			paired = true
			bonded = bonded || key == "Bonded"
		}
	}

	// An output pairs at soundtapd's call, which trusts it itself; it is no phone to
	// select Bluetooth for.
	if !paired || a.isOutput(sig.Path) {
		return
	}

	a.mu.Lock()
	if a.repaired == sig.Path {
		a.repaired = ""
	}
	a.mu.Unlock()

	// Paired alone means no link key was stored: the device is forgotten on disconnect.
	a.pairedInWindow(ctx, conn, sig.Path, "bonded", bonded)
}

// pairedInWindow trusts a device that paired while the window is open, ends the window 15 s
// on, and selects Bluetooth for it.
func (a *Agent) pairedInWindow(ctx context.Context, conn *sysbus.Conn, path dbus.ObjectPath, logAttrs ...any) {
	a.mu.Lock()

	open := a.windowOpenLocked()
	if open {
		a.until = a.now().Add(afterPair)
	}
	a.mu.Unlock()

	if !open {
		return
	}

	err := setProp(ctx, conn, path, deviceIface, "Trusted", true)
	if err != nil {
		a.log.Warn("bluetooth trust", "device", path, "err", err)

		return
	}

	a.log.Info("bluetooth device paired and trusted", append([]any{"device", path}, logAttrs...)...)

	// Pairing selects Bluetooth: a phone that leaves before its audio starts ends it too.
	a.ownAudio(path)

	if a.hooks.Paired != nil {
		a.hooks.Paired()
	}
}

// agentMethods is org.bluez.Agent1 as BlueZ calls it, each answer from decide. A call with
// other arguments, or a method not listed, is refused by godbus.
func (a *Agent) agentMethods() map[string]any {
	return map[string]any{
		"Release": func() *dbus.Error { return a.decide("Release") },
		"Cancel":  func() *dbus.Error { return a.decide("Cancel") },
		"DisplayPinCode": func(dbus.ObjectPath, string) *dbus.Error {
			return a.decide("DisplayPinCode")
		},
		"DisplayPasskey": func(dbus.ObjectPath, uint32, uint16) *dbus.Error {
			return a.decide("DisplayPasskey")
		},
		// The code an old device without a keypad asks for; only an output being paired
		// is given one (ADR 0154), the same that device's manual names.
		"RequestPinCode": func(device dbus.ObjectPath) (string, *dbus.Error) {
			return outputPIN, a.decideFor(device, "RequestPinCode", "")
		},
		"RequestPasskey": func(device dbus.ObjectPath) (uint32, *dbus.Error) {
			return 0, a.decideFor(device, "RequestPasskey", "")
		},
		"RequestConfirmation": func(device dbus.ObjectPath, _ uint32) *dbus.Error {
			return a.decideFor(device, "RequestConfirmation", "")
		},
		"RequestAuthorization": func(device dbus.ObjectPath) *dbus.Error {
			return a.decideFor(device, "RequestAuthorization", "")
		},
		"AuthorizeService": func(device dbus.ObjectPath, uuid string) *dbus.Error {
			return a.decideFor(device, "AuthorizeService", uuid)
		},
	}
}

// outputPIN is the PIN a Bluetooth speaker without a keypad expects.
const outputPIN = "0000"

// decide answers one Agent1 call that names no device: nil is yes.
func (a *Agent) decide(member string) *dbus.Error { return a.decideFor("", member, "") }

// decideFor answers one Agent1 call about device. Inside the window every device is
// answered as ADR 0055 says; outside it only the output soundtapd pairs (Expect), for
// which the codes are answered too.
func (a *Agent) decideFor(device dbus.ObjectPath, member, uuid string) *dbus.Error {
	a.mu.Lock()
	open := a.windowOpenLocked()
	expected := a.expectingLocked(device)
	a.mu.Unlock()

	switch member {
	case "Release", "Cancel", "DisplayPinCode", "DisplayPasskey":
		return nil
	case "RequestAuthorization", "RequestConfirmation":
		if open && !expected {
			// It may be a phone that forgot the speaker pairing again: its Paired stays
			// true, so no signal says when that pairing is done (takeOver).
			a.mu.Lock()
			a.repaired = device
			a.mu.Unlock()
		}

		if open || expected {
			return nil
		}
	case "RequestPinCode", "RequestPasskey":
		if expected {
			return nil
		}
	case "AuthorizeService":
		if (open || expected) && audioProfile(uuid) {
			return nil
		}
	default: // anything else is refused below
	}

	a.log.Info("bluetooth agent said no", "request", member)

	return rejected()
}

func applyOpen(ctx context.Context, conn *sysbus.Conn) error {
	err := setProp(ctx, conn, adapterPath, "org.bluez.Adapter1", "Pairable", true)
	if err != nil {
		return err
	}

	return setProp(ctx, conn, adapterPath, "org.bluez.Adapter1", "Discoverable", true)
}

// subscribe asks the bus for the signals a session follows: bluetoothd leaving, a device
// pairing or a player changing, an audio link that opened, and a link that dropped.
func subscribe(ctx context.Context, conn *sysbus.Conn) error {
	for _, rule := range [][]dbus.MatchOption{
		{
			dbus.WithMatchSender("org.freedesktop.DBus"), dbus.WithMatchMember("NameOwnerChanged"),
			dbus.WithMatchArg(0, service),
		},
		{
			dbus.WithMatchSender(service), dbus.WithMatchInterface(propsIface),
			dbus.WithMatchMember("PropertiesChanged"), dbus.WithMatchArg(0, deviceIface),
		},
		{
			dbus.WithMatchSender(service), dbus.WithMatchInterface(propsIface),
			dbus.WithMatchMember("PropertiesChanged"), dbus.WithMatchArg(0, playerIface),
		},
		{dbus.WithMatchSender(service), dbus.WithMatchInterface(deviceIface), dbus.WithMatchMember("Disconnected")},
		{
			dbus.WithMatchSender(service), dbus.WithMatchInterface(objectManagerIface),
			dbus.WithMatchMember("InterfacesAdded"),
		},
		{
			dbus.WithMatchSender(service), dbus.WithMatchInterface(objectManagerIface),
			dbus.WithMatchMember("InterfacesRemoved"),
		},
	} {
		err := conn.AddMatchSignalContext(ctx, rule...)
		if err != nil {
			return fmt.Errorf("match rule: %w", err)
		}
	}

	return nil
}

// audioProfile reports whether uuid is A2DP (0x110a-0x110d) or AVRCP (0x110e): the only
// profiles a speaker has a use for.
func audioProfile(uuid string) bool {
	u := strings.ToLower(uuid)

	return len(u) == 36 && strings.HasPrefix(u, "0000110") && u[7] >= 'a' && u[7] <= 'e' &&
		strings.HasSuffix(u, "-0000-1000-8000-00805f9b34fb")
}

type device struct {
	path                       dbus.ObjectPath
	paired, trusted, connected bool
}

// managedObjects is ObjectManager.GetManagedObjects' answer: per object path, per
// interface, its properties.
type managedObjects = map[dbus.ObjectPath]map[string]map[string]dbus.Variant

func getManagedObjects(ctx context.Context, conn *sysbus.Conn) (managedObjects, error) {
	var objs managedObjects

	err := conn.Object(service, "/").
		CallWithContext(ctx, objectManagerIface+".GetManagedObjects", 0).Store(&objs)
	if err != nil {
		return objs, fmt.Errorf("bluez objects: %w", err)
	}

	return objs, nil
}

// devices lists the adapter's remote devices from GetManagedObjects, in path order.
func devices(ctx context.Context, conn *sysbus.Conn) ([]device, error) {
	objs, err := getManagedObjects(ctx, conn)
	if err != nil {
		return nil, err
	}

	var devs []device

	eachOnAdapter(objs, deviceIface, func(path dbus.ObjectPath, props map[string]dbus.Variant) {
		devs = append(devs, device{
			path: path, paired: isTrue(props["Paired"]), trusted: isTrue(props["Trusted"]),
			connected: isTrue(props["Connected"]),
		})
	})

	return devs, nil
}

// adapterWait bounds how long setup waits for the adapter to appear on the bus.
const adapterWait = 10 * time.Second

// waitAdapter returns once BlueZ serves the adapter, or after adapterWait. bluetoothd
// takes the bus name before it has registered hci0: power, name and trust set in that gap
// failed with UnknownObject at every boot of the Wireless Link, and power is set only here.
func waitAdapter(ctx context.Context, conn *sysbus.Conn) {
	for end := time.Now().Add(adapterWait); time.Now().Before(end); {
		cctx, cancel := context.WithTimeout(ctx, time.Second)
		_, err := conn.Call(cctx, service, adapterPath, propsIface, "Get", "org.bluez.Adapter1", "Address")

		cancel()

		if err == nil || ctx.Err() != nil {
			return
		}

		select {
		case <-ctx.Done():
			return
		case <-time.After(adapterRetry):
		}
	}
}

func setProp(ctx context.Context, conn *sysbus.Conn, path dbus.ObjectPath, iface, name string, v any) error {
	ctx, cancel := context.WithTimeout(ctx, callTimeout)
	defer cancel()

	_, err := conn.Call(ctx, service, path, propsIface, "Set", iface, name, dbus.MakeVariant(v))
	if err != nil {
		return fmt.Errorf("set %s %s: %w", path, name, err)
	}

	return nil
}

// isTrue reports whether v holds the boolean true.
func isTrue(v dbus.Variant) bool {
	b, _ := v.Value().(bool)

	return b
}

// rememberAudio restores already-connected transports after the agent starts.
func (a *Agent) rememberAudio(ctx context.Context, conn *sysbus.Conn) error {
	objs, err := getManagedObjects(ctx, conn)
	if err != nil {
		return err
	}

	outputs := map[dbus.ObjectPath]bool{}

	for path := range objs {
		if _, ok := objs[path][deviceIface]; ok && a.isOutput(path) {
			outputs[path] = true
		}
	}

	a.mu.Lock()
	defer a.mu.Unlock()

	a.audioDevices = map[dbus.ObjectPath]bool{}
	// Every signal BlueZ sent before the list is queued or dropped now. Transports the queued
	// ones announce are the loop's to handle; the list's other transports count as seen. If
	// signals were dropped, any of those may be newer, its signal lost: they stay unseen, so
	// takeovers leave them, and the resync finds their order unknown.
	a.loop.backlog = nil
	announced := a.takeQueue(conn)
	a.loop.dropped = conn.Dropped()
	a.loop.resyncDue = a.loop.dropped > 0
	a.loop.resyncWait = false
	a.loop.seen = map[dbus.ObjectPath]uint64{}

	for path, ifaces := range objs {
		if transportOwner(path, ifaces) != "" && !announced[path] && !a.loop.resyncDue {
			a.loop.seen[path] = a.loop.gen
		}
	}

	for path, ifaces := range objs {
		device := transportOwner(path, ifaces)
		if device != "" && !outputs[device] && isTrue(objs[device][deviceIface]["Connected"]) &&
			isTrue(objs[device][deviceIface]["Paired"]) {
			a.audioDevices[device] = true
		}
	}

	return nil
}

// deviceConnectionChanged follows the link state of a device.
func (a *Agent) deviceConnectionChanged(path dbus.ObjectPath, changed map[string]dbus.Variant) {
	value, ok := changed["Connected"]
	if !ok {
		return
	}

	if isTrue(value) {
		a.mu.Lock()
		delete(a.takenOver, path)
		a.linkedUp[path] = true

		back := a.departed[path]
		a.mu.Unlock()

		if back {
			a.ownAudio(path)
		}

		if a.hooks.PhoneConnected != nil && !a.isOutput(path) {
			a.hooks.PhoneConnected(path)
		}

		return
	}

	a.clearDevicePlayerStates(path)

	a.mu.Lock()
	delete(a.linkedUp, path)
	known := a.audioDevices[path]
	delete(a.audioDevices, path)
	taken := a.now().Before(a.takenOver[path])

	if a.repaired == path { // a pairing that ended without a transport
		a.repaired = ""
	}

	if known && !taken {
		close(a.phoneBack)
		a.phoneBack = make(chan struct{})
		a.departed[path] = true
	}

	back := a.phoneBack
	a.mu.Unlock()

	if known && !taken {
		var run func()
		if a.hooks.PhoneLeft != nil {
			run = a.hooks.PhoneLeft(back)
		}

		if run == nil {
			a.clearDepartures(back)

			return
		}

		safego.Go("bluez.phoneLeft", func() {
			run()
			a.clearDepartures(back)
		})
	}
}

// clearDepartures forgets devices once the corresponding grace has ended.
func (a *Agent) clearDepartures(back <-chan struct{}) {
	a.mu.Lock()
	defer a.mu.Unlock()

	if back == a.phoneBack {
		clear(a.departed)
	}
}

// deviceRemoved forgets a transport that went and handles unpairing a connected audio
// device, once.
func (a *Agent) deviceRemoved(sig *dbus.Signal) {
	if len(sig.Body) < interfacesAddedArgs {
		return
	}

	path, _ := sig.Body[0].(dbus.ObjectPath)
	ifaces, _ := sig.Body[1].([]string)

	if slices.Contains(ifaces, transportIface) {
		delete(a.loop.seen, path)
	}

	if slices.Contains(ifaces, deviceIface) {
		a.deviceConnectionChanged(path, map[string]dbus.Variant{"Connected": dbus.MakeVariant(false)})
	}
}
