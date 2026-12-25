// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package btout

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"reflect"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/godbus/dbus/v5"

	"github.com/stein155/soundtap/app/internal/audio"
	"github.com/stein155/soundtap/app/internal/dbustest"
	"github.com/stein155/soundtap/app/internal/sysbus"
)

const (
	speakerAddr = "AA:BB:CC:DD:EE:01"
	speakerPath = dbus.ObjectPath("/org/bluez/hci0/dev_AA_BB_CC_DD_EE_01")
	pcmPath     = dbus.ObjectPath("/org/bluealsa/hci0/dev_AA_BB_CC_DD_EE_01/a2dpsrc/sink")
)

type props = map[string]dbus.Variant

// fake is BlueZ and bluealsa on one test bus connection: the objects a dial walks through,
// and a record of the calls that change something.
type fake struct {
	mu       sync.Mutex
	objs     objects
	powered  bool
	profiles []string // nil: bluealsa does not know the property
	pcm      props    // nil: no PCM yet
	pairErr  string   // the error name Pair answers, "" for success
	delay    uint16
	pcmGone  bool
	calls    []string
}

func (f *fake) record(call string) {
	f.mu.Lock()
	f.calls = append(f.calls, call)
	f.mu.Unlock()
}

func (f *fake) recorded() []string {
	f.mu.Lock()
	defer f.mu.Unlock()

	return slices.Clone(f.calls)
}

func speaker(paired bool, uuids []string, class uint32) map[string]props {
	return map[string]props{deviceIface: {
		"Address": dbus.MakeVariant(speakerAddr),
		"Alias":   dbus.MakeVariant("aa-bb"),
		"Name":    dbus.MakeVariant("Kitchen speaker"),
		"Paired":  dbus.MakeVariant(paired),
		"Trusted": dbus.MakeVariant(paired),
		"UUIDs":   dbus.MakeVariant(uuids),
		"Class":   dbus.MakeVariant(class),
	}}
}

func goodPCM() props {
	return props{
		"Device":    dbus.MakeVariant(speakerPath),
		"Transport": dbus.MakeVariant("A2DP-source"),
		"Mode":      dbus.MakeVariant("sink"),
		"Format":    dbus.MakeVariant(uint16(formatS16LE)),
		"Channels":  dbus.MakeVariant(byte(2)),
		"Rate":      dbus.MakeVariant(uint32(48000)),
	}
}

func path(msg dbus.Message) dbus.ObjectPath {
	p, _ := msg.Headers[dbus.FieldPath].Value().(dbus.ObjectPath)

	return p
}

func dbusErr(name string) *dbus.Error {
	return dbus.NewError(name, []any{"test"})
}

// serve puts f on a test bus and returns a Stack that dials it; its open hands out pipes.
func serve(t *testing.T, f *fake) (*Stack, *pipes) {
	t.Helper()

	bus := dbustest.New(t)
	conn := bus.Connect(t)

	exports := []struct {
		table map[string]any
		path  dbus.ObjectPath
		iface string
	}{
		{map[string]any{
			"GetManagedObjects": func() (objects, *dbus.Error) {
				f.mu.Lock()
				defer f.mu.Unlock()

				return f.objs, nil
			},
		}, "/", "org.freedesktop.DBus.ObjectManager"},
		{map[string]any{
			"SetDiscoveryFilter": func(filter props) *dbus.Error {
				transport, _ := filter["Transport"].Value().(string)
				f.record("filter " + transport)

				return nil
			},
			"StartDiscovery": func() *dbus.Error { f.record("start"); return nil },
			"StopDiscovery":  func() *dbus.Error { f.record("stop"); return nil },
			"RemoveDevice": func(dev dbus.ObjectPath) *dbus.Error {
				f.record("remove " + string(dev))
				if dev != speakerPath {
					return dbusErr("org.bluez.Error.DoesNotExist")
				}

				return nil
			},
		}, adapterPath, adapterIface},
	}
	for _, e := range exports {
		if err := conn.ExportMethodTable(e.table, e.path, e.iface); err != nil {
			t.Fatal(err)
		}
	}

	err := conn.ExportSubtreeMethodTable(map[string]any{
		"Pair": func() *dbus.Error {
			f.record("pair")
			f.mu.Lock()
			defer f.mu.Unlock()

			if f.pairErr != "" {
				return dbusErr(f.pairErr)
			}

			return nil
		},
		"ConnectProfile": func(uuid string) *dbus.Error { f.record("connect " + uuid); return nil },
		"Disconnect":     func() *dbus.Error { f.record("disconnect"); return nil },
	}, "/org/bluez/hci0", deviceIface)
	if err != nil {
		t.Fatal(err)
	}

	// godbus offers a subtree's methods below the nearest exported path only, so the
	// properties go on both roots.
	properties := map[string]any{
		"Get": func(iface, name string) (dbus.Variant, *dbus.Error) {
			f.mu.Lock()
			defer f.mu.Unlock()

			switch {
			case iface == adapterIface && name == "Powered":
				return dbus.MakeVariant(f.powered), nil
			case iface == managerIface && name == "Profiles" && f.profiles != nil:
				return dbus.MakeVariant(f.profiles), nil
			case iface == pcmIface && name == "Delay" && !f.pcmGone:
				return dbus.MakeVariant(f.delay), nil
			case iface == pcmIface:
				return dbus.Variant{}, dbusErr("org.freedesktop.DBus.Error.UnknownObject")
			}

			return dbus.Variant{}, dbusErr("org.freedesktop.DBus.Error.InvalidArgs")
		},
		"Set": func(msg dbus.Message, iface, name string, value dbus.Variant) *dbus.Error {
			f.record("set " + string(path(msg)) + " " + name + " " + value.String())

			return nil
		},
	}
	for _, root := range []dbus.ObjectPath{adapterPath, managerPath} {
		if err := conn.ExportSubtreeMethodTable(properties, root, propsIface); err != nil {
			t.Fatal(err)
		}
	}

	err = conn.ExportMethodTable(map[string]any{
		"GetPCMs": func() (map[dbus.ObjectPath]props, *dbus.Error) {
			f.mu.Lock()
			defer f.mu.Unlock()

			if f.pcm == nil {
				return map[dbus.ObjectPath]props{}, nil
			}

			return map[dbus.ObjectPath]props{pcmPath: f.pcm}, nil
		},
	}, managerPath, managerIface)
	if err != nil {
		t.Fatal(err)
	}

	for _, name := range []string{bluez, bluealsa} {
		if _, err := conn.RequestName(name, 0); err != nil {
			t.Fatal(err)
		}
	}

	p := &pipes{}
	stack := &Stack{
		scanTime: 50 * time.Millisecond,
		Bus:      func(ctx context.Context) (*sysbus.Conn, error) { return sysbus.Dial(ctx, bus.Addr, 5*time.Second) },
		open: func(_ context.Context, _ *sysbus.Conn, pcm dbus.ObjectPath) (*os.File, *os.File, error) {
			if pcm != pcmPath {
				t.Errorf("opened %s", pcm)
			}

			return p.open(t)
		},
	}

	return stack, p
}

// pipes stands in for bluealsa's end of the PCM: the test reads what a session writes.
type pipes struct {
	read *os.File
}

func (p *pipes) open(t *testing.T) (*os.File, *os.File, error) {
	t.Helper()

	r, w, err := os.Pipe()
	if err != nil {
		return nil, nil, err
	}

	cr, cw, err := os.Pipe()
	if err != nil {
		return nil, nil, err
	}

	t.Cleanup(func() { _ = r.Close(); _ = cr.Close() })
	p.read = r

	return w, cw, nil
}

func dialable() *fake {
	return &fake{
		objs:     objects{speakerPath: speaker(false, []string{sinkUUID}, 0)},
		powered:  true,
		profiles: []string{"A2DP-sink", "A2DP-source"},
		pcm:      goodPCM(),
		delay:    1500,
	}
}

func block(sample int16) []byte {
	b := make([]byte, audio.BlockBytes)
	for i := 0; i < len(b); i += 2 {
		b[i], b[i+1] = byte(sample), byte(sample>>8) //nolint:gosec // G115: the low and high byte
	}

	return b
}

func TestAddressAndPath(t *testing.T) {
	t.Parallel()

	if got := DevicePath("aa:bb:cc:dd:ee:01"); got != speakerPath {
		t.Errorf("DevicePath = %s", got)
	}

	for p, want := range map[dbus.ObjectPath]string{
		speakerPath:                             speakerAddr,
		speakerPath + "/fd0":                    speakerAddr,
		"/org/bluez/hci0":                       "",
		"/org/bluez/hci0/dev_XX":                "",
		"/org/bluez/hci1/dev_AA_BB_CC_DD_EE_01": "",
	} {
		if got := Address(p); got != want {
			t.Errorf("Address(%s) = %q, want %q", p, got, want)
		}
	}
}

// A search lists unpaired audio devices only: what takes A2DP, or an audio device that has
// not said what it takes yet. Phones, paired devices and keyboards stay out.
func TestSinksAreUnpairedAudioDevices(t *testing.T) {
	t.Parallel()

	phone := speaker(false, []string{"0000110a-0000-1000-8000-00805f9b34fb"}, 0x5a020c)
	keyboard := speaker(false, nil, 0x002540)
	quiet := speaker(false, nil, 0x240414) // audio, no UUIDs yet
	paired := speaker(true, []string{sinkUUID}, 0)

	got := sinks(objects{
		speakerPath:                             speaker(false, []string{sinkUUID}, 0),
		"/org/bluez/hci0/dev_AA_BB_CC_DD_EE_02": phone,
		"/org/bluez/hci0/dev_AA_BB_CC_DD_EE_03": keyboard,
		"/org/bluez/hci0/dev_AA_BB_CC_DD_EE_04": quiet,
		"/org/bluez/hci0/dev_AA_BB_CC_DD_EE_05": paired,
		adapterPath:                             {adapterIface: {}},
	})

	want := []Found{{Addr: speakerAddr, Name: "Kitchen speaker"}, {Addr: "AA:BB:CC:DD:EE:04", Name: "Kitchen speaker"}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("sinks = %#v", got)
	}
}

func TestScanSearchesClassicOnlyAndStops(t *testing.T) {
	t.Parallel()

	f := dialable()
	stack, _ := serve(t, f)

	found, err := stack.Scan(context.Background())
	if err != nil {
		t.Fatal(err)
	}

	if len(found) != 1 || found[0].Addr != speakerAddr {
		t.Errorf("found %#v", found)
	}

	if got, want := f.recorded(), []string{"filter bredr", "start", "stop"}; !reflect.DeepEqual(got, want) {
		t.Errorf("calls = %q, want %q", got, want)
	}
}

func TestForgetRemovesAndToleratesUnknown(t *testing.T) {
	t.Parallel()

	f := dialable()
	stack, _ := serve(t, f)

	if err := stack.Forget(context.Background(), speakerAddr); err != nil {
		t.Fatal(err)
	}

	if err := stack.Forget(context.Background(), "AA:BB:CC:DD:EE:09"); err != nil {
		t.Errorf("forgetting an unknown device: %v", err)
	}

	if got := f.recorded(); len(got) != 2 || got[0] != "remove "+string(speakerPath) {
		t.Errorf("calls = %q", got)
	}
}

// A dial pairs with the agent told to expect this one device, trusts it, connects its sink
// and opens the PCM; Close drops the link.
func TestDialPairsTrustsConnectsAndCloses(t *testing.T) {
	t.Parallel()

	f := dialable()
	stack, pipes := serve(t, f)

	var expected []dbus.ObjectPath

	ended := 0
	stack.Expect = func(dev dbus.ObjectPath) func() {
		expected = append(expected, dev)

		return func() { ended++ }
	}

	session, err := stack.Dial(context.Background(), speakerAddr)
	if err != nil {
		t.Fatal(err)
	}

	if !slices.Equal(expected, []dbus.ObjectPath{speakerPath}) || ended != 1 {
		t.Errorf("expected %v, ended %d times", expected, ended)
	}

	want := []string{"pair", "set " + string(speakerPath) + " Trusted true", "connect " + sinkUUID}
	if got := f.recorded(); !reflect.DeepEqual(got, want) {
		t.Errorf("calls = %q, want %q", got, want)
	}

	// bluealsa's delay is 1500 tenths of a millisecond.
	if d, ok := session.Buffered(); !ok || d != 150*time.Millisecond {
		t.Errorf("Buffered = %v %v", d, ok)
	}

	// Silent until SetVolume; at full volume the block passes as it is.
	in := block(1000)
	session.Write(in, 0)

	got := make([]byte, len(in))
	if _, err := io.ReadFull(pipes.read, got); err != nil {
		t.Fatal(err)
	}

	if !bytes.Equal(got, make([]byte, len(in))) {
		t.Error("a session that was given no volume was not silent")
	}

	_ = session.SetVolume(context.Background(), 100)
	session.Write(in, 0)

	if _, err := io.ReadFull(pipes.read, got); err != nil {
		t.Fatal(err)
	}

	if !bytes.Equal(got, in) {
		t.Error("full volume changed the block")
	}

	session.Close()

	if !session.ended() || session.HungUp() {
		t.Errorf("after Close: ended %v, hung up %v", session.ended(), session.HungUp())
	}

	if calls := f.recorded(); calls[len(calls)-1] != "disconnect" {
		t.Errorf("Close did not drop the link: %q", calls)
	}
}

func TestDialOfAPairedDeviceSkipsPairing(t *testing.T) {
	t.Parallel()

	f := dialable()
	f.objs = objects{speakerPath: speaker(true, []string{sinkUUID}, 0)}
	stack, _ := serve(t, f)

	stack.Expect = func(dbus.ObjectPath) func() {
		t.Error("the agent was told to expect a paired device")

		return func() {}
	}

	session, err := stack.Dial(context.Background(), speakerAddr)
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()

	if got := f.recorded(); !reflect.DeepEqual(got, []string{"connect " + sinkUUID}) {
		t.Errorf("calls = %q", got)
	}
}

func TestDialFailures(t *testing.T) {
	t.Parallel()

	cases := map[string]struct {
		change func(*fake)
		want   error
	}{
		"not found": {func(f *fake) { f.objs = objects{} }, ErrGone},
		"wrong PIN": {func(f *fake) { f.pairErr = "org.bluez.Error.AuthenticationFailed" }, ErrRefused},
		"no answer": {func(f *fake) { f.pairErr = "org.bluez.Error.ConnectionAttemptFailed" }, ErrGone},
		"mono PCM":  {func(f *fake) { f.pcm["Channels"] = dbus.MakeVariant(byte(1)) }, ErrRefused},
		"odd rate":  {func(f *fake) { f.pcm["Rate"] = dbus.MakeVariant(uint32(16000)) }, ErrRefused},
		"no role":   {func(f *fake) { f.profiles = []string{"A2DP-sink"} }, errNoRole},
		"radio off": {func(f *fake) { f.powered = false }, errNoRole},
		"no PCM":    {func(f *fake) { f.pcm = nil }, ErrGone},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			f := dialable()
			c.change(f)
			stack, _ := serve(t, f)

			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			defer cancel()

			session, err := stack.Dial(ctx, speakerAddr)
			if session != nil {
				session.Close()
			}

			if !errors.Is(err, c.want) {
				t.Errorf("err = %v, want %v", err, c.want)
			}
		})
	}
}

// A bluealsa that does not list its profiles is taken at its word.
func TestRoleUnknownToBluealsaIsAccepted(t *testing.T) {
	t.Parallel()

	f := dialable()
	f.profiles = nil
	stack, _ := serve(t, f)

	session, err := stack.Dial(context.Background(), speakerAddr)
	if err != nil {
		t.Fatal(err)
	}

	session.Close()
}

// A pipe that holds pipeMax already takes no more: the block is dropped, not queued.
func TestWriteDropsBeyondTheCap(t *testing.T) {
	t.Parallel()

	stack, pipes := serve(t, dialable())

	session, err := stack.Dial(context.Background(), speakerAddr)
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()

	_ = session.SetVolume(context.Background(), 100)
	for range 50 {
		session.Write(block(1), 0)
	}

	limit := int(pipeMax * time.Duration(audio.BytesPerSecond) / time.Second)
	buf := make([]byte, 50*audio.BlockBytes)

	_ = pipes.read.SetReadDeadline(time.Now().Add(200 * time.Millisecond))

	n := 0
	for {
		m, err := pipes.read.Read(buf[n:])
		n += m

		if err != nil || m == 0 {
			break
		}
	}

	if n == 0 || n > limit || n%audio.BlockBytes != 0 {
		t.Errorf("pipe held %d bytes, cap %d, block %d", n, limit, audio.BlockBytes)
	}
}

// bluealsa closing the PCM (the device went) ends the session as hung up.
func TestBrokenPipeHangsUp(t *testing.T) {
	t.Parallel()

	stack, pipes := serve(t, dialable())

	session, err := stack.Dial(context.Background(), speakerAddr)
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()

	_ = pipes.read.Close()

	session.Write(block(1), 0)

	select {
	case <-session.Done():
	case <-time.After(time.Second):
		t.Fatal("not ended")
	}

	if !session.HungUp() {
		t.Error("a broken pipe did not count as the device hanging up")
	}
}

// A PCM that bluealsa no longer has ends the session at the next delay read.
func TestGonePCMEndsTheSession(t *testing.T) {
	t.Parallel()

	f := dialable()
	stack, _ := serve(t, f)

	session, err := stack.Dial(context.Background(), speakerAddr)
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()

	if !session.readDelay(context.Background()) {
		t.Fatal("a PCM that is there read as gone")
	}

	f.mu.Lock()
	f.pcmGone = true
	f.mu.Unlock()

	if session.readDelay(context.Background()) {
		t.Error("a gone PCM read as there")
	}
}
