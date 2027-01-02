// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package bluez

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/godbus/dbus/v5"

	"github.com/stein155/soundtap/app/internal/audio"
	"github.com/stein155/soundtap/app/internal/dbustest"
	"github.com/stein155/soundtap/app/internal/speakerstate"
	"github.com/stein155/soundtap/app/internal/sysbus"
)

// fakeBlueZ is BlueZ on a test bus: it answers the agent's calls, records every property
// write, and can call the agent or send it a signal.
type fakeBlueZ struct {
	t    *testing.T
	bus  *dbustest.Bus
	conn *dbus.Conn

	mu      sync.Mutex
	sets    []string // "path iface.Name=value"
	removed []dbus.ObjectPath
	devices []device
	// connected are the devices BlueZ has a link with; Disconnect drops one, records it in
	// dropped, and signals it gone with dropReason.
	connected map[dbus.ObjectPath]bool
	audio     map[dbus.ObjectPath]bool
	// transport is each device's A2DP transport object; like BlueZ, every link gets a fresh
	// one (fds counts them).
	transport  map[dbus.ObjectPath]dbus.ObjectPath
	fds        int
	dropped    []dbus.ObjectPath
	dropReason string
	agent      string // the unique name that registered the agent
	ready      chan struct{}
	// adapterLate is how many more adapter Gets fail before hci0 exists; until then every
	// adapter call fails too, as on a bluetoothd that has the bus name but no adapter yet.
	adapterLate int
	// hang, while set, holds every GetManagedObjects until it is closed, as a bluetoothd that
	// stopped answering.
	hang chan struct{}
	// held gets a token as each GetManagedObjects starts to wait on hang; lookups counts
	// them all, waiting those still held.
	held    chan struct{}
	lookups int
	waiting int
	// slow delays every GetManagedObjects, as a busy bluetoothd.
	slow time.Duration
	// pairing are the devices pair paired: a Trusted write sticks on them only, so a
	// device made untrusted stays so.
	pairing        map[dbus.ObjectPath]bool
	failObjects    int
	failDisconnect bool
}

var errUnknownObject = dbus.NewError("org.freedesktop.DBus.Error.UnknownObject", []any{"no such object"})

func newFake(t *testing.T, devs ...device) *fakeBlueZ {
	t.Helper()

	return newFakeOn(t, dbustest.New(t), devs...)
}

// newFakeOn puts a BlueZ on bus, as a restarted bluetoothd does.
func newFakeOn(t *testing.T, bus *dbustest.Bus, devs ...device) *fakeBlueZ {
	t.Helper()
	fake := &fakeBlueZ{
		t: t, bus: bus, conn: bus.Connect(t),
		mu: sync.Mutex{}, sets: nil, removed: nil, devices: devs,
		connected: map[dbus.ObjectPath]bool{}, audio: map[dbus.ObjectPath]bool{},
		transport: map[dbus.ObjectPath]dbus.ObjectPath{}, fds: 0,
		dropped: nil, dropReason: "org.bluez.Reason.Local",
		agent: "", ready: make(chan struct{}), adapterLate: 0, hang: nil,
		held: make(chan struct{}, 4), lookups: 0, waiting: 0, slow: 0, pairing: map[dbus.ObjectPath]bool{},
		failObjects: 0, failDisconnect: false,
	}

	var once sync.Once
	// Properties answer on every object under /org/bluez. godbus looks a path up as an
	// export of its own before its parents' subtrees, so the adapter carries them too.
	props := map[string]any{
		"Set": func(msg dbus.Message, iface, name string, value dbus.Variant) *dbus.Error {
			path := msg.Headers[dbus.FieldPath].Value().(dbus.ObjectPath)
			if fake.adapterMissing(path) {
				return errUnknownObject
			}

			fake.mu.Lock()
			fake.sets = append(fake.sets,
				fmt.Sprintf("%s %s.%s=%v", path, strings.TrimPrefix(iface, "org.bluez."), name, value.Value()))

			for i := range fake.devices {
				if fake.devices[i].path == path && name == "Trusted" && fake.pairing[path] {
					fake.devices[i].trusted, _ = value.Value().(bool)
				}
			}
			fake.mu.Unlock()

			return nil
		},
		"Get": func(msg dbus.Message, _, _ string) (dbus.Variant, *dbus.Error) {
			if fake.adapterMissingOnGet(msg.Headers[dbus.FieldPath].Value().(dbus.ObjectPath)) {
				return dbus.Variant{}, errUnknownObject
			}

			return dbus.MakeVariant("02:00:00:00:00:01"), nil
		},
	}

	exports := []struct {
		path    dbus.ObjectPath
		iface   string
		methods map[string]any
		subtree bool
	}{
		{"/org/bluez", "org.bluez.AgentManager1", map[string]any{
			"RegisterAgent": func(from dbus.Sender, _ dbus.ObjectPath, _ string) *dbus.Error {
				fake.mu.Lock()
				fake.agent = string(from)
				fake.mu.Unlock()

				return nil
			},
			"RequestDefaultAgent": func(dbus.ObjectPath) *dbus.Error {
				once.Do(func() { close(fake.ready) })

				return nil
			},
		}, false},
		{"/", "org.freedesktop.DBus.ObjectManager", map[string]any{
			"GetManagedObjects": func() (managedObjects, *dbus.Error) {
				fake.mu.Lock()
				hang, slow := fake.hang, fake.slow
				fake.lookups++

				fail := fake.failObjects > 0
				if fail {
					fake.failObjects--
				}
				fake.mu.Unlock()

				if fail {
					return nil, errUnknownObject
				}

				if hang != nil {
					fake.mu.Lock()
					fake.waiting++
					fake.mu.Unlock()

					select {
					case fake.held <- struct{}{}:
					default:
					}

					<-hang

					fake.mu.Lock()
					fake.waiting--
					fake.mu.Unlock()
				}

				time.Sleep(slow)

				return fake.objects(), nil
			},
		}, false},
		{"/org/bluez", propsIface, props, true},
		{adapterPath, propsIface, props, true},
		{adapterPath, "org.bluez.Adapter1", map[string]any{
			"RemoveDevice": func(dev dbus.ObjectPath) *dbus.Error {
				fake.mu.Lock()
				fake.removed = append(fake.removed, dev)
				fake.mu.Unlock()

				return nil
			},
		}, true},
		{adapterPath, deviceIface, map[string]any{
			"Disconnect": func(msg dbus.Message) *dbus.Error {
				fake.mu.Lock()
				fail := fake.failDisconnect
				fake.mu.Unlock()

				if fail {
					return errUnknownObject
				}

				path := msg.Headers[dbus.FieldPath].Value().(dbus.ObjectPath)
				if path != markerDev { // the marker stays, unnoticed
					fake.drop(path)
				}

				return nil
			},
		}, true},
	}
	for _, exp := range exports {
		export := fake.conn.ExportMethodTable
		if exp.subtree {
			export = fake.conn.ExportSubtreeMethodTable
		}

		err := export(exp.methods, exp.path, exp.iface)
		if err != nil {
			t.Fatal(err)
		}
	}

	reply, err := fake.conn.RequestName(service, 0)
	if err != nil || reply != dbus.RequestNameReplyPrimaryOwner {
		t.Fatalf("RequestName(%s) = %v, %v", service, reply, err)
	}

	return fake
}

// adapterMissing reports whether a call on path finds no adapter yet.
func (f *fakeBlueZ) adapterMissing(path dbus.ObjectPath) bool {
	f.mu.Lock()
	defer f.mu.Unlock()

	return f.adapterLate > 0 && strings.HasPrefix(string(path), string(adapterPath))
}

// adapterMissingOnGet is adapterMissing for a Get, which counts down.
func (f *fakeBlueZ) adapterMissingOnGet(path dbus.ObjectPath) bool {
	f.mu.Lock()
	defer f.mu.Unlock()

	late := f.adapterLate > 0 && strings.HasPrefix(string(path), string(adapterPath))
	if late {
		f.adapterLate--
	}

	return late
}

func (f *fakeBlueZ) objects() managedObjects {
	f.mu.Lock()
	defer f.mu.Unlock()

	objs := managedObjects{adapterPath: {"org.bluez.Adapter1": {}}}

	for _, dev := range f.devices {
		if f.audio[dev.path] {
			objs[f.transport[dev.path]] = map[string]map[string]dbus.Variant{transportIface: {}}
		}

		objs[dev.path] = map[string]map[string]dbus.Variant{deviceIface: {
			"Paired": dbus.MakeVariant(dev.paired), "Trusted": dbus.MakeVariant(dev.trusted),
			"Connected": dbus.MakeVariant(f.connected[dev.path]),
			"Address":   dbus.MakeVariant("02:00:00:00:00:01"),
		}}
	}

	return objs
}

// link brings up a bare ACL link to path, before any authentication: Device1 Connected.
func (f *fakeBlueZ) link(path dbus.ObjectPath) {
	f.mu.Lock()
	f.connected[path] = true
	f.mu.Unlock()
	f.emit(path, propsIface+".PropertiesChanged", deviceIface,
		map[string]dbus.Variant{"Connected": dbus.MakeVariant(true)}, []string{})
}

// pair is a device completing pairing: Device1 Paired.
func (f *fakeBlueZ) pair(path dbus.ObjectPath) {
	f.mu.Lock()
	for i := range f.devices {
		if f.devices[i].path == path {
			f.devices[i].paired = true
		}
	}

	f.pairing[path] = true
	f.mu.Unlock()
	f.emit(path, propsIface+".PropertiesChanged", deviceIface,
		map[string]dbus.Variant{"Paired": dbus.MakeVariant(true)}, []string{})
}

// connect is a phone connecting for audio: the link, then its A2DP transport.
func (f *fakeBlueZ) connect(path dbus.ObjectPath) {
	f.link(path)
	f.mu.Lock()
	f.audio[path] = true
	transport := path + dbus.ObjectPath(fmt.Sprintf("/sep1/fd%d", f.fds))
	f.transport[path] = transport
	f.fds++
	f.mu.Unlock()
	f.emit("/", objectManagerIface+".InterfacesAdded", transport,
		map[string]map[string]dbus.Variant{transportIface: {"State": dbus.MakeVariant("idle")}})
}

// drop is BlueZ's Device1.Disconnect: the link goes, with a Disconnected signal. It counts
// as dropped once its signals are out, so a test that waits for the drop and ends does not
// close the bus under them.
func (f *fakeBlueZ) drop(path dbus.ObjectPath) {
	f.mu.Lock()
	f.connected[path] = false
	f.audio[path] = false
	reason := f.dropReason
	f.mu.Unlock()
	f.emit(path, deviceIface+".Disconnected", reason, "")
	f.emit(path, propsIface+".PropertiesChanged", deviceIface,
		map[string]dbus.Variant{"Connected": dbus.MakeVariant(false)}, []string{})
	f.mu.Lock()
	f.dropped = append(f.dropped, path)
	f.mu.Unlock()
}

// leave is a phone going by itself: its transport, then its link.
func (f *fakeBlueZ) leave(path dbus.ObjectPath) {
	f.mu.Lock()
	f.connected[path] = false
	f.audio[path] = false
	transport := f.transport[path]
	f.mu.Unlock()
	f.emit("/", objectManagerIface+".InterfacesRemoved", transport, []string{transportIface})
	f.emit(path, deviceIface+".Disconnected", "org.bluez.Reason.Remote", "")
	f.emit(path, propsIface+".PropertiesChanged", deviceIface,
		map[string]dbus.Variant{"Connected": dbus.MakeVariant(false)}, []string{})
}

// holdObjects holds every GetManagedObjects until the returned release is called, or one
// that starts before a later hold replaces it. A test that ends first releases it.
func (f *fakeBlueZ) holdObjects() func() {
	hang := make(chan struct{})

	f.mu.Lock()
	f.hang = hang
	f.mu.Unlock()

	var once sync.Once

	release := func() {
		once.Do(func() {
			f.mu.Lock()
			if f.hang == hang {
				f.hang = nil
			}
			f.mu.Unlock()
			close(hang)
		})
	}
	f.t.Cleanup(release)

	return release
}

// waitHeld returns once a GetManagedObjects waits on a hold.
func (f *fakeBlueZ) waitHeld(t *testing.T) {
	t.Helper()

	select {
	case <-f.held:
	case <-time.After(5 * time.Second):
		t.Fatal("no device list lookup started")
	}
}

// markerDev is a paired, untrusted device that stays connected: its transport makes the agent
// note it as playing and disconnect nobody, which tells a test that the signals before it are
// handled.
const markerDev = adapterPath + "/dev_M"

// addMarker lists markerDev; handled needs it.
func (f *fakeBlueZ) addMarker() {
	f.mu.Lock()
	f.devices = append(f.devices, device{path: markerDev, paired: true, trusted: false})
	f.connected[markerDev] = true
	f.mu.Unlock()
}

// handled returns once agent has handled every signal BlueZ sent before it.
func (f *fakeBlueZ) handled(t *testing.T, agent *Agent) {
	t.Helper()

	f.mu.Lock()
	transport := markerDev + dbus.ObjectPath(fmt.Sprintf("/sep1/fd%d", f.fds))
	f.fds++
	f.mu.Unlock()
	f.emit("/", objectManagerIface+".InterfacesAdded", transport,
		map[string]map[string]dbus.Variant{transportIface: {"State": dbus.MakeVariant("idle")}})
	waitFor(t, func() bool {
		agent.mu.Lock()
		defer agent.mu.Unlock()

		noted := agent.audioDevices[markerDev]
		delete(agent.audioDevices, markerDev)

		return noted
	})
}

// firstDrops waits for a disconnect and returns the devices dropped so far.
func (f *fakeBlueZ) firstDrops(t *testing.T) []dbus.ObjectPath {
	t.Helper()
	waitFor(t, func() bool {
		f.mu.Lock()
		defer f.mu.Unlock()

		return len(f.dropped) > 0
	})

	return f.takeDropped()
}

func (f *fakeBlueZ) takeDropped() []dbus.ObjectPath {
	f.mu.Lock()
	defer f.mu.Unlock()

	out := f.dropped
	f.dropped = nil

	return out
}

func (f *fakeBlueZ) takeSets() []string {
	f.mu.Lock()
	defer f.mu.Unlock()

	out := f.sets
	f.sets = nil

	return out
}

// ask calls the agent like bluetoothd does and returns its error name, "" for yes.
func (f *fakeBlueZ) ask(member string, args ...any) string {
	f.mu.Lock()
	agent := f.agent
	f.mu.Unlock()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	err := f.conn.Object(agent, agentPath).CallWithContext(ctx, agentIface+"."+member, 0, args...).Err
	if errors.Is(err, context.DeadlineExceeded) {
		f.t.Fatal("agent did not answer " + member)
	}

	return sysbus.ErrorName(err)
}

// emit sends a signal from BlueZ.
func (f *fakeBlueZ) emit(path dbus.ObjectPath, name string, body ...any) {
	err := f.conn.Emit(path, name, body...)
	if err != nil {
		f.t.Fatal(err)
	}
}

type clock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *clock) now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()

	return c.t
}

func (c *clock) add(d time.Duration) {
	c.mu.Lock()
	c.t = c.t.Add(d)
	c.mu.Unlock()
}

func start(t *testing.T, fake *fakeBlueZ) (*Agent, *clock, context.Context) {
	t.Helper()

	return startWith(t, fake, noHooks())
}

// startWith is start with hooks.
//
//nolint:gocritic // hugeParam: handed on to New, which keeps its own copy
func startWith(t *testing.T, fake *fakeBlueZ, hooks Hooks) (*Agent, *clock, context.Context) {
	t.Helper()

	agent, clk, ctx := launch(t, fake, hooks)
	waitFor(t, agent.registered)

	return agent, clk, ctx
}

// launch runs an agent on fake and returns once it has registered with BlueZ, before the
// rest of its setup.
//
//nolint:gocritic // hugeParam: handed on to New, which keeps its own copy
func launch(t *testing.T, fake *fakeBlueZ, hooks Hooks) (*Agent, *clock, context.Context) {
	t.Helper()
	clk := &clock{mu: sync.Mutex{}, t: time.Unix(1_800_000_000, 0)}
	agent := New(slog.New(slog.DiscardHandler), func() string { return "Keuken" }, hooks)
	agent.bus, agent.now = fake.bus.Addr, clk.now
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)

	go agent.Run(ctx)

	select {
	case <-fake.ready:
	case <-time.After(5 * time.Second):
		t.Fatal("agent never registered")
	}

	return agent, clk, ctx
}

// noHooks is an agent that tells nobody anything; a test sets the hooks it follows.
func noHooks() Hooks {
	return Hooks{
		WantTrack: nil, SetTrack: nil, PlayerStatus: nil, PhoneChanged: nil, PhoneConnected: nil, PhoneStarted: nil,
		Paired: nil, LinkLost: nil, PhoneLeft: nil, Output: nil,
	}
}

// trackHooks wants the track and hands each AVRCP status to status.
func trackHooks(status func(string)) Hooks {
	hooks := noHooks()
	hooks.WantTrack, hooks.SetTrack, hooks.PlayerStatus = func() bool { return true }, func(string, Track) {}, status

	return hooks
}

func waitFor(t *testing.T, ok func() bool) {
	t.Helper()

	for range 500 {
		if ok() {
			return
		}

		time.Sleep(10 * time.Millisecond)
	}

	t.Fatal("condition never held")
}

const (
	a2dpSink     = "0000110b-0000-1000-8000-00805f9b34fb"
	rejectedName = "org.bluez.Error.Rejected"
)

func TestStartTrustsPairedClosesWindowAndNames(t *testing.T) {
	t.Parallel()

	fake := newFake(t,
		device{path: adapterPath + "/dev_A", paired: true, trusted: false},
		device{path: adapterPath + "/dev_B", paired: true, trusted: true},
		device{path: adapterPath + "/dev_C", paired: false, trusted: false})
	start(t, fake)

	want := []string{
		"/org/bluez/hci0 Adapter1.Powered=true",
		"/org/bluez/hci0 Adapter1.Alias=Keuken",
		"/org/bluez/hci0/dev_A Device1.Trusted=true",
		"/org/bluez/hci0 Adapter1.Discoverable=false",
		"/org/bluez/hci0 Adapter1.Pairable=false",
		"/org/bluez/hci0 Adapter1.Connectable=true",
	}
	if got := fake.takeSets(); strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("writes at start:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

func TestStartWaitsForTheAdapter(t *testing.T) {
	t.Parallel()

	fake := newFake(t)
	fake.mu.Lock()
	fake.adapterLate = 3
	fake.mu.Unlock()
	start(t, fake)

	if got := fake.takeSets(); len(got) == 0 || got[0] != "/org/bluez/hci0 Adapter1.Powered=true" {
		t.Fatalf("writes at start: %v, want the adapter powered once it appeared", got)
	}
}

func TestAgentSaysNoOutsideTheWindow(t *testing.T) {
	t.Parallel()

	fake := newFake(t)
	start(t, fake)

	dev := adapterPath + "/dev_X"
	for _, call := range []struct {
		member string
		args   []any
	}{
		{"RequestAuthorization", []any{dev}},
		{"RequestConfirmation", []any{dev, uint32(123456)}},
		{"AuthorizeService", []any{dev, a2dpSink}},
		{"RequestPinCode", []any{dev}},
		{"RequestPasskey", []any{dev}},
	} {
		if got := fake.ask(call.member, call.args...); got != "org.bluez.Error.Rejected" {
			t.Errorf("%s outside the window: %q, want Rejected", call.member, got)
		}
	}
	// What only informs the agent is acknowledged, in or out of the window.
	for _, call := range []struct {
		member string
		args   []any
	}{
		{"Cancel", nil},
		{"DisplayPasskey", []any{dev, uint32(123456), uint16(0)}},
	} {
		if got := fake.ask(call.member, call.args...); got != "" {
			t.Errorf("%s: %q, want an empty answer", call.member, got)
		}
	}
	// A call with other arguments than Agent1's is refused, not taken as a yes.
	if got := fake.ask("RequestAuthorization", "not a path"); got == "" {
		t.Error("RequestAuthorization with a string argument was answered yes")
	}
}

func TestWindowPairTrustAndClose(t *testing.T) {
	t.Parallel()

	fake := newFake(t)
	paired := make(chan struct{}, 2)
	hooks := noHooks()
	hooks.Paired = func() { paired <- struct{}{} }
	agent, clk, ctx := startWith(t, fake, hooks)
	fake.takeSets()

	err := agent.Pair(ctx)
	if err != nil {
		t.Fatal(err)
	}

	got := fake.takeSets()
	if strings.Join(got, ",") != "/org/bluez/hci0 Adapter1.Pairable=true,/org/bluez/hci0 Adapter1.Discoverable=true" {
		t.Fatalf("open writes %v", got)
	}

	dev := adapterPath + "/dev_X"
	if got := fake.ask("RequestAuthorization", dev); got != "" {
		t.Errorf("authorization in the window: %q", got)
	}

	if got := fake.ask("RequestConfirmation", dev, uint32(123456)); got != "" {
		t.Errorf("confirmation in the window: %q", got)
	}

	if got := fake.ask("AuthorizeService", dev, a2dpSink); got != "" {
		t.Errorf("A2DP in the window: %q", got)
	}

	if got := fake.ask("AuthorizeService", dev, "00001105-0000-1000-8000-00805f9b34fb"); got != rejectedName {
		t.Errorf("OBEX push in the window: %q, want Rejected", got)
	}

	if got := fake.ask("RequestPinCode", dev); got != rejectedName {
		t.Errorf("PIN code in the window: %q, want Rejected", got)
	}

	// The phone paired: it is trusted, and the window ends 15 s later.
	fake.emit(dev, propsIface+".PropertiesChanged", deviceIface,
		map[string]dbus.Variant{"Paired": dbus.MakeVariant(true)}, []string{})
	waitFor(t, func() bool {
		return slices.Contains(fake.takeSets(), "/org/bluez/hci0/dev_X Device1.Trusted=true")
	})

	select {
	case <-paired:
	case <-time.After(5 * time.Second):
		t.Fatal("a pairing in the window did not reach Hooks.Paired")
	}

	clk.add(afterPair + time.Second)
	agent.mu.Lock()
	conn := agent.conn
	agent.mu.Unlock()
	agent.tick(ctx, conn)

	if got := fake.takeSets(); len(got) < 3 || got[0] != "/org/bluez/hci0 Adapter1.Discoverable=false" {
		t.Fatalf("close writes %v", got)
	}

	if got := fake.ask("RequestAuthorization", adapterPath+"/dev_Y"); got != "org.bluez.Error.Rejected" {
		t.Errorf("after the window: %q", got)
	}
}

// A device that pairs outside the window is not trusted: only the window's pairings are.
func TestPairedOutsideTheWindowIsNotTrusted(t *testing.T) {
	t.Parallel()

	fake := newFake(t)
	hooks := noHooks()
	hooks.Paired = func() { t.Error("a pairing outside the window reached Hooks.Paired") }
	startWith(t, fake, hooks)
	fake.takeSets()

	fake.emit(adapterPath+"/dev_X", propsIface+".PropertiesChanged", deviceIface,
		map[string]dbus.Variant{"Paired": dbus.MakeVariant(true)}, []string{})
	time.Sleep(200 * time.Millisecond)

	for _, s := range fake.takeSets() {
		if strings.Contains(s, "dev_X") {
			t.Fatalf("a pairing outside the window was written to: %s", s)
		}
	}
}

func TestBlueZRestartReregisters(t *testing.T) {
	t.Parallel()

	fake := newFake(t)
	agent, _, _ := start(t, fake)
	_ = fake.conn.Close() // bluetoothd leaves the bus
	// The session ends: Pair says Bluetooth is not running until BlueZ is back.
	waitFor(t, func() bool { return !agent.registered() })

	err := agent.Pair(context.Background())
	if !errors.Is(err, ErrNotRunning) {
		t.Fatalf("Pair while BlueZ is away = %v", err)
	}

	again := newFakeOn(t, fake.bus)
	select {
	case <-again.ready:
	case <-time.After(10 * time.Second):
		t.Fatal("the agent did not register with the new bluetoothd")
	}

	waitFor(t, agent.registered)

	if got := again.ask("RequestAuthorization", adapterPath+"/dev_X"); got != "org.bluez.Error.Rejected" {
		t.Errorf("the new bluetoothd's agent said %q outside the window", got)
	}
}

func TestClear(t *testing.T) {
	t.Parallel()

	fake := newFake(t,
		device{path: adapterPath + "/dev_A", paired: true, trusted: false},
		device{path: adapterPath + "/dev_C", paired: false, trusted: false})
	agent, _, ctx := start(t, fake)

	n, err := agent.Clear(ctx)
	if err != nil || n != 1 {
		t.Fatalf("Clear = %d, %v", n, err)
	}

	fake.mu.Lock()
	defer fake.mu.Unlock()

	if len(fake.removed) != 1 || fake.removed[0] != adapterPath+"/dev_A" {
		t.Fatalf("removed %v", fake.removed)
	}
}

// DropIdle disconnects the connected phones but those it is told to keep; an output and a
// device without a link are left alone.
func TestDropIdle(t *testing.T) {
	t.Parallel()

	idle, kept, out, gone := adapterPath+"/dev_A", adapterPath+"/dev_B", adapterPath+"/dev_C", adapterPath+"/dev_D"
	fake := newFake(t,
		device{path: idle, paired: true, trusted: true}, device{path: kept, paired: true, trusted: true},
		device{path: out, paired: true, trusted: true}, device{path: gone, paired: true, trusted: true})
	hooks := noHooks()
	hooks.Output = func(device dbus.ObjectPath) bool { return device == out }
	agent, _, ctx := startWith(t, fake, hooks)

	fake.mu.Lock()
	fake.connected[idle], fake.connected[kept], fake.connected[out] = true, true, true
	fake.mu.Unlock()

	err := agent.DropIdle(ctx, []dbus.ObjectPath{kept})
	if err != nil {
		t.Fatal(err)
	}

	fake.mu.Lock()
	defer fake.mu.Unlock()

	if !slices.Equal(fake.dropped, []dbus.ObjectPath{idle}) {
		t.Fatalf("dropped %v, want only the idle phone", fake.dropped)
	}
}

func TestPairWithoutBlueZ(t *testing.T) {
	t.Parallel()

	agent := New(slog.New(slog.DiscardHandler), func() string { return "" }, noHooks())

	err := agent.Pair(context.Background())
	if !errors.Is(err, ErrNotRunning) {
		t.Fatalf("Pair without BlueZ = %v", err)
	}
}

func TestAudioProfile(t *testing.T) {
	t.Parallel()

	for uuid, want := range map[string]bool{
		"0000110a-0000-1000-8000-00805f9b34fb": true, "0000110E-0000-1000-8000-00805F9B34FB": true,
		"0000110f-0000-1000-8000-00805f9b34fb": false, "00001105-0000-1000-8000-00805f9b34fb": false,
		"0000110b": false,
	} {
		if audioProfile(uuid) != want {
			t.Errorf("audioProfile(%s) != %v", uuid, want)
		}
	}
}

// A phone can pause and resume between A2DP Running samples. AVRCP's new playing
// signal must lift the local pause even though the audio stream never went idle.
func TestPlayerResumeSignalOpensPausedAudio(t *testing.T) {
	t.Parallel()

	fake := newFake(t)
	speaker := speakerstate.New()

	err := speaker.SetSource(t.Context(), "BLUETOOTH")
	if err != nil {
		t.Fatal(err)
	}

	statuses := make(chan string, 3)
	_, _, ctx := startWith(t, fake, trackHooks(func(status string) {
		speaker.BluetoothStatusChanged(status)

		statuses <- status
	}))

	speaker.ApplyKey("PAUSE")

	mixer := audio.NewMixer(io.Discard, true)
	mixer.SetPrebuffer(20 * time.Millisecond)
	mixer.SetInputAllowed(func() bool { return speaker.StatusSnapshot().PlayStatus != "PAUSE_STATE" })

	reader, writer := io.Pipe()
	defer reader.Close()
	defer writer.Close()

	go func() { _ = mixer.Run(ctx, reader) }()

	player := adapterPath + "/dev_X/player0"
	// This queued playing report precedes any acknowledgement of our pause.
	fake.emit(player, propsIface+".PropertiesChanged", playerIface,
		map[string]dbus.Variant{"Status": dbus.MakeVariant("playing")}, []string{})

	select {
	case <-statuses:
	case <-time.After(5 * time.Second):
		t.Fatal("listener did not receive stale playing")
	}

	if got := speaker.StatusSnapshot().PlayStatus; got != "PAUSE_STATE" {
		t.Fatalf("stale playing opened gate: %s", got)
	}

	// Metadata and the prior playing snapshot are not a fresh playing signal.
	fake.emit(player, propsIface+".PropertiesChanged", playerIface,
		map[string]dbus.Variant{"Track": dbus.MakeVariant(map[string]dbus.Variant{})}, []string{})

	pcm := make([]byte, audio.BytesPerSecond*2)
	for i := range pcm {
		pcm[i] = 1
	}

	done := make(chan error, 1)

	go func() { _, writeErr := writer.Write(pcm); done <- writeErr }()

	select {
	case writeErr := <-done:
		if writeErr != nil {
			t.Fatal(writeErr)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("paused input was not drained")
	}

	time.Sleep(300 * time.Millisecond)

	if got := mixer.Health().SourceNonzeroBlocks; got != 0 {
		t.Fatalf("pause tail reached output: %d blocks", got)
	}

	fake.emit(player, propsIface+".PropertiesChanged", playerIface,
		map[string]dbus.Variant{"Status": dbus.MakeVariant("paused")}, []string{})

	select {
	case <-statuses:
	case <-time.After(5 * time.Second):
		t.Fatal("listener did not receive paused acknowledgement")
	}

	fake.emit(player, propsIface+".PropertiesChanged", playerIface,
		map[string]dbus.Variant{"Status": dbus.MakeVariant("playing")}, []string{})
	waitFor(t, func() bool { return speaker.StatusSnapshot().PlayStatus != "PAUSE_STATE" })

	go func() { _, writeErr := writer.Write(pcm); done <- writeErr }()

	waitFor(t, func() bool { return mixer.Health().SourceNonzeroBlocks > 0 })
}

// Some phones never acknowledge pause; a later playing change may resume them.
func TestPlayerResumeSignalAfterPauseTimeout(t *testing.T) {
	t.Parallel()

	fake := newFake(t)
	speaker := speakerstate.New()

	err := speaker.SetSource(t.Context(), "BLUETOOTH")
	if err != nil {
		t.Fatal(err)
	}

	startWith(t, fake, trackHooks(speaker.BluetoothStatusChanged))
	speaker.ApplyKey("PAUSE")
	time.Sleep(2100 * time.Millisecond)
	fake.emit(adapterPath+"/dev_X/player0", propsIface+".PropertiesChanged", playerIface,
		map[string]dbus.Variant{"Status": dbus.MakeVariant("playing")}, []string{})
	waitFor(t, func() bool { return speaker.StatusSnapshot().PlayStatus != "PAUSE_STATE" })
}

func TestPlayerStatusDeduplicatesPerConnection(t *testing.T) {
	t.Parallel()

	var statuses []string

	agent := New(slog.New(slog.DiscardHandler), func() string { return "" },
		trackHooks(func(status string) { statuses = append(statuses, status) }))

	player := adapterPath + "/dev_X/player0"
	signal := &dbus.Signal{Sender: "", Path: player, Name: "", Body: []any{
		playerIface,
		map[string]dbus.Variant{"Status": dbus.MakeVariant("playing")},
		[]string{},
	}, Sequence: 0}
	agent.playerStatusChanged(signal)
	agent.playerStatusChanged(signal)
	agent.deviceDisconnected(&dbus.Signal{
		Sender: "", Path: adapterPath + "/dev_X", Name: "", Body: []any{"unknown"}, Sequence: 0,
	})
	agent.playerStatusChanged(signal)

	if !slices.Equal(statuses, []string{"playing", "playing"}) {
		t.Fatalf("statuses = %v, want one event per connection", statuses)
	}
}

// A property-only departure clears AVRCP state even when takeover caused it.
func TestPlayerStatusAfterPropertyOnlyDisconnect(t *testing.T) {
	t.Parallel()

	var statuses []string

	agent := New(slog.New(slog.DiscardHandler), func() string { return "" },
		trackHooks(func(status string) { statuses = append(statuses, status) }))

	player := phoneA + "/player0"
	signal := &dbus.Signal{Sender: "", Path: player, Name: "", Body: []any{
		playerIface, map[string]dbus.Variant{"Status": dbus.MakeVariant("paused")}, []string{},
	}, Sequence: 0}
	agent.playerStatusChanged(signal)
	agent.expectGone(phoneA)
	agent.deviceConnectionChanged(phoneA, map[string]dbus.Variant{"Connected": dbus.MakeVariant(false)})
	agent.deviceConnectionChanged(phoneA, map[string]dbus.Variant{"Connected": dbus.MakeVariant(true)})
	agent.playerStatusChanged(signal)

	if !slices.Equal(statuses, []string{"paused", "paused"}) {
		t.Fatalf("statuses = %v, want one event per connection", statuses)
	}
}

// A phone that is started, from paused or stopped, is heard whatever the source; a player's
// first status, a seek ending or an output's player is no start.
func TestPhoneStartedOnlyOnAStart(t *testing.T) {
	t.Parallel()

	for _, test := range []struct {
		name     string
		device   dbus.ObjectPath
		statuses []string
		want     int
	}{
		{"paused then playing", phoneA, []string{"paused", "playing"}, 1},
		{"stopped then playing", phoneA, []string{"stopped", "playing"}, 1},
		{"first status playing", phoneA, []string{"playing"}, 0},
		{"playing again after a seek", phoneA, []string{"playing", "forward-seek", "playing"}, 0},
		{"paused, playing, paused, playing", phoneA, []string{"paused", "playing", "paused", "playing"}, 2},
		{"an output's player", phoneB, []string{"paused", "playing"}, 0},
		{"another app started", phoneA, []string{"paused", "player1/playing"}, 1},
		{"another app while one plays", phoneA, []string{"playing", "player1/playing"}, 0},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			started := 0
			hooks := noHooks()
			hooks.PhoneStarted = func() { started++ }
			hooks.Output = func(device dbus.ObjectPath) bool { return device == phoneB }
			agent := New(slog.New(slog.DiscardHandler), func() string { return "" }, hooks)

			for _, entry := range test.statuses {
				player, status, ok := strings.Cut(entry, "/")
				if !ok {
					player, status = "player0", entry
				}

				agent.playerStatusChanged(&dbus.Signal{
					Sender: "", Path: test.device + "/" + dbus.ObjectPath(player), Name: "", Sequence: 0, Body: []any{
						playerIface, map[string]dbus.Variant{"Status": dbus.MakeVariant(status)}, []string{},
					},
				})
			}

			if started != test.want {
				t.Fatalf("started %d times, want %d", started, test.want)
			}
		})
	}
}

// A phone whose link comes up and whose first status is playing was started, whether it
// was paused before it left or never heard: a phone that comes back already playing takes
// the speaker. A seek after that is no second start, and a phone heard first as paused
// starts only when it plays.
func TestPhoneStartedOnAReconnect(t *testing.T) {
	t.Parallel()

	for _, test := range []struct {
		name          string
		before, after []string
		want          int
	}{
		{"paused, back playing", []string{"paused"}, []string{"playing"}, 1},
		{"never heard, back playing", nil, []string{"playing"}, 1},
		{"back playing, then a seek", nil, []string{"playing", "forward-seek", "playing"}, 1},
		{"back paused", []string{"playing"}, []string{"paused"}, 0},
		{"back paused, then playing", nil, []string{"paused", "playing"}, 1},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			started := 0
			hooks := noHooks()
			hooks.PhoneStarted = func() { started++ }
			agent := New(slog.New(slog.DiscardHandler), func() string { return "" }, hooks)

			status := func(s string) {
				agent.playerStatusChanged(&dbus.Signal{Sender: "", Path: phoneA + "/player0", Name: "", Body: []any{
					playerIface, map[string]dbus.Variant{"Status": dbus.MakeVariant(s)}, []string{},
				}, Sequence: 0})
			}
			link := func(on bool) {
				agent.deviceConnectionChanged(phoneA, map[string]dbus.Variant{"Connected": dbus.MakeVariant(on)})
			}

			for _, s := range test.before {
				status(s)
			}

			link(false)
			link(true)

			for _, s := range test.after {
				status(s)
			}

			if started != test.want {
				t.Fatalf("started %d times, want %d", started, test.want)
			}
		})
	}
}

// A phone's link coming up is told, a phone coming back included; an output's link, or one
// going down, is not.
func TestPhoneConnectedOnAPhonesLink(t *testing.T) {
	t.Parallel()

	var connects []dbus.ObjectPath

	hooks := noHooks()
	hooks.PhoneConnected = func(phone dbus.ObjectPath) { connects = append(connects, phone) }
	hooks.Output = func(device dbus.ObjectPath) bool { return device == phoneB }
	agent := New(slog.New(slog.DiscardHandler), func() string { return "" }, hooks)

	link := func(device dbus.ObjectPath, on bool) {
		agent.deviceConnectionChanged(device, map[string]dbus.Variant{"Connected": dbus.MakeVariant(on)})
	}

	link(phoneA, true)
	link(phoneA, false)
	link(phoneA, true)
	link(phoneB, true)

	if !slices.Equal(connects, []dbus.ObjectPath{phoneA, phoneA}) {
		t.Fatalf("told connects %v, want phone A twice", connects)
	}
}
