// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package btout

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"reflect"
	"slices"
	"sync"
	"syscall"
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
	uuids    []string      // the adapter's services: Audio Source once bluealsa registered it
	pcm      props         // nil: no PCM yet
	pairErr  string        // the error name Pair answers, "" for success
	pairWait time.Duration // how long Pair takes to answer
	delay    uint16
	pcmGone  bool
	calls    []string
}

func (stub *fake) record(call string) {
	stub.mu.Lock()
	stub.calls = append(stub.calls, call)
	stub.mu.Unlock()
}

func (stub *fake) recorded() []string {
	stub.mu.Lock()
	defer stub.mu.Unlock()

	return slices.Clone(stub.calls)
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
		"Sampling":  dbus.MakeVariant(uint32(48000)),
	}
}

func path(msg dbus.Message) dbus.ObjectPath {
	p, _ := msg.Headers[dbus.FieldPath].Value().(dbus.ObjectPath)

	return p
}

func dbusErr(name string) *dbus.Error {
	return dbus.NewError(name, []any{"test"})
}

// serve puts stub on a test bus and returns a Stack that dials it; its open hands out pipes.
func serve(t *testing.T, stub *fake) (*Stack, *pipes) {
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
				stub.mu.Lock()
				defer stub.mu.Unlock()

				return stub.objs, nil
			},
		}, "/", "org.freedesktop.DBus.ObjectManager"},
		{map[string]any{
			"SetDiscoveryFilter": func(filter props) *dbus.Error {
				transport, _ := filter["Transport"].Value().(string)
				stub.record("filter " + transport)

				return nil
			},
			"StartDiscovery": func() *dbus.Error {
				stub.record("start")

				return nil
			},
			"StopDiscovery": func() *dbus.Error {
				stub.record("stop")

				return nil
			},
			"RemoveDevice": func(dev dbus.ObjectPath) *dbus.Error {
				stub.record("remove " + string(dev))

				if dev != speakerPath {
					return dbusErr("org.bluez.Error.DoesNotExist")
				}

				return nil
			},
		}, adapterPath, adapterIface},
	}
	for _, e := range exports {
		err := conn.ExportMethodTable(e.table, e.path, e.iface)
		if err != nil {
			t.Fatal(err)
		}
	}

	err := conn.ExportSubtreeMethodTable(map[string]any{
		"Pair": func() *dbus.Error {
			stub.record("pair")

			time.Sleep(stub.pairWait)

			stub.mu.Lock()
			defer stub.mu.Unlock()

			if stub.pairErr != "" {
				return dbusErr(stub.pairErr)
			}

			return nil
		},
		"CancelPairing": func() *dbus.Error {
			stub.record("cancel pairing")

			return nil
		},
		"ConnectProfile": func(uuid string) *dbus.Error {
			stub.record("connect " + uuid)

			return nil
		},
		"Disconnect": func() *dbus.Error {
			stub.record("disconnect")

			return nil
		},
	}, "/org/bluez/hci0", deviceIface)
	if err != nil {
		t.Fatal(err)
	}

	// godbus offers a subtree's methods below the nearest exported path only, so the
	// properties go on both roots.
	properties := map[string]any{
		"Get": func(iface, name string) (dbus.Variant, *dbus.Error) {
			stub.mu.Lock()
			defer stub.mu.Unlock()

			switch {
			case iface == adapterIface && name == "Powered":
				return dbus.MakeVariant(stub.powered), nil
			case iface == adapterIface && name == "UUIDs":
				return dbus.MakeVariant(stub.uuids), nil
			case iface == pcmIface && name == "Delay" && !stub.pcmGone:
				return dbus.MakeVariant(stub.delay), nil
			case iface == pcmIface:
				return dbus.Variant{}, dbusErr("org.freedesktop.DBus.Error.UnknownObject")
			}

			return dbus.Variant{}, dbusErr("org.freedesktop.DBus.Error.InvalidArgs")
		},
		"Set": func(msg dbus.Message, _, name string, value dbus.Variant) *dbus.Error {
			stub.record("set " + string(path(msg)) + " " + name + " " + value.String())

			return nil
		},
	}
	for _, root := range []dbus.ObjectPath{adapterPath, managerPath} {
		err = conn.ExportSubtreeMethodTable(properties, root, propsIface)
		if err != nil {
			t.Fatal(err)
		}
	}

	// bluealsa 4.3 lists its PCMs as objects, beside others; its manager has no GetPCMs.
	err = conn.ExportMethodTable(map[string]any{
		"GetManagedObjects": func() (objects, *dbus.Error) {
			stub.mu.Lock()
			defer stub.mu.Unlock()

			objs := objects{"/org/bluealsa/hci0/dev_AA_BB_CC_DD_EE_01/rfcomm": {"org.bluealsa.RFCOMM1": {}}}
			if stub.pcm != nil {
				objs[pcmPath] = map[string]props{pcmIface: stub.pcm}
			}

			return objs, nil
		},
	}, managerPath, "org.freedesktop.DBus.ObjectManager")
	if err != nil {
		t.Fatal(err)
	}

	for _, name := range []string{bluez, bluealsa} {
		_, err = conn.RequestName(name, 0)
		if err != nil {
			t.Fatal(err)
		}
	}

	ends := &pipes{}
	stack := &Stack{
		scanTime: 50 * time.Millisecond,
		Bus:      func(ctx context.Context) (*sysbus.Conn, error) { return sysbus.Dial(ctx, bus.Addr, 5*time.Second) },
		open: func(_ context.Context, _ *sysbus.Conn, pcm dbus.ObjectPath) (*os.File, *os.File, error) {
			if pcm != pcmPath {
				t.Errorf("opened %s", pcm)
			}

			return ends.open(t)
		},
	}

	return stack, ends
}

// pipes stands in for bluealsa's end of the PCM: the test reads what a session writes.
type pipes struct {
	read *os.File
}

func (p *pipes) open(t *testing.T) (*os.File, *os.File, error) {
	t.Helper()

	stream, streamEnd, err := os.Pipe()
	if err != nil {
		return nil, nil, fmt.Errorf("stream pipe: %w", err)
	}

	control, controlEnd, err := os.Pipe()
	if err != nil {
		return nil, nil, fmt.Errorf("control pipe: %w", err)
	}

	t.Cleanup(func() { _ = stream.Close(); _ = control.Close() })

	p.read = stream

	return streamEnd, controlEnd, nil
}

func dialable() *fake {
	return &fake{
		objs:    objects{speakerPath: speaker(false, []string{sinkUUID}, 0)},
		powered: true,
		uuids:   []string{sinkUUID, sourceUUID},
		pcm:     goodPCM(),
		delay:   1500,
	}
}

func block(sample int16) []byte {
	b := make([]byte, audio.BlockBytes)
	for i := 0; i < len(b); i += 2 {
		b[i], b[i+1] = byte(sample), byte(sample>>8)
	}

	return b
}

func TestAddressAndPath(t *testing.T) {
	t.Parallel()

	if got := DevicePath("aa:bb:cc:dd:ee:01"); got != speakerPath {
		t.Errorf("DevicePath = %s", got)
	}

	for objPath, want := range map[dbus.ObjectPath]string{
		speakerPath:                             speakerAddr,
		speakerPath + "/fd0":                    speakerAddr,
		"/org/bluez/hci0":                       "",
		"/org/bluez/hci0/dev_XX":                "",
		"/org/bluez/hci1/dev_AA_BB_CC_DD_EE_01": "",
	} {
		if got := Address(objPath); got != want {
			t.Errorf("Address(%s) = %q, want %q", objPath, got, want)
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

	stub := dialable()
	stack, _ := serve(t, stub)

	found, err := stack.Scan(context.Background())
	if err != nil {
		t.Fatal(err)
	}

	if len(found) != 1 || found[0].Addr != speakerAddr {
		t.Errorf("found %#v", found)
	}

	if got, want := stub.recorded(), []string{"filter bredr", "start", "stop"}; !reflect.DeepEqual(got, want) {
		t.Errorf("calls = %q, want %q", got, want)
	}
}

func TestForgetRemovesAndToleratesUnknown(t *testing.T) {
	t.Parallel()

	stub := dialable()
	stack, _ := serve(t, stub)

	err := stack.Forget(context.Background(), speakerAddr)
	if err != nil {
		t.Fatal(err)
	}

	err = stack.Forget(context.Background(), "AA:BB:CC:DD:EE:09")
	if err != nil {
		t.Errorf("forgetting an unknown device: %v", err)
	}

	if got := stub.recorded(); len(got) != 2 || got[0] != "remove "+string(speakerPath) {
		t.Errorf("calls = %q", got)
	}
}

// A dial pairs with the agent told to expect this one device, trusts it, connects its sink
// and opens the PCM; Close drops the link.
func TestDialPairsTrustsConnectsAndCloses(t *testing.T) {
	t.Parallel()

	stub := dialable()
	stack, pipes := serve(t, stub)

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
	if got := stub.recorded(); !reflect.DeepEqual(got, want) {
		t.Errorf("calls = %q, want %q", got, want)
	}

	// bluealsa's delay is 1500 tenths of a millisecond.
	if d, ok := session.Buffered(); !ok || d != 150*time.Millisecond {
		t.Errorf("Buffered = %v %v", d, ok)
	}

	// Silent until SetVolume; at full volume the block passes as it is.
	pcm := block(1000)
	session.Write(pcm, 0)

	got := make([]byte, len(pcm))

	_, err = io.ReadFull(pipes.read, got)
	if err != nil {
		t.Fatal(err)
	}

	if !bytes.Equal(got, make([]byte, len(pcm))) {
		t.Error("a session that was given no volume was not silent")
	}

	_ = session.SetVolume(context.Background(), 100)
	session.Write(pcm, 0)

	_, err = io.ReadFull(pipes.read, got)
	if err != nil {
		t.Fatal(err)
	}

	if !bytes.Equal(got, pcm) {
		t.Error("full volume changed the block")
	}

	session.Close()

	if !session.ended() || session.HungUp() {
		t.Errorf("after Close: ended %v, hung up %v", session.ended(), session.HungUp())
	}

	if calls := stub.recorded(); calls[len(calls)-1] != "disconnect" {
		t.Errorf("Close did not drop the link: %q", calls)
	}
}

// A session outlives the dial's context: the hub cancels it as soon as the dial returns.
func TestSessionOutlivesTheDialContext(t *testing.T) {
	t.Parallel()

	stack, _ := serve(t, dialable())

	ctx, cancel := context.WithCancel(context.Background())

	session, err := stack.Dial(ctx, speakerAddr)
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()

	cancel()

	select {
	case <-session.Done():
		t.Errorf("the session ended with the dial's context, hung up %v", session.HungUp())
	case <-time.After(pollEvery + time.Second):
	}
}

// The dial waits for BlueZ to list the source service: bluealsa names its role a moment
// before its endpoint is registered, and a connect then is refused.
func TestDialWaitsForTheSourceService(t *testing.T) {
	t.Parallel()

	stub := dialable()
	stub.uuids = []string{sinkUUID}
	stack, _ := serve(t, stub)

	time.AfterFunc(300*time.Millisecond, func() {
		stub.mu.Lock()
		stub.uuids = []string{sinkUUID, sourceUUID}
		stub.mu.Unlock()
	})

	start := time.Now()

	session, err := stack.Dial(context.Background(), speakerAddr)
	if err != nil {
		t.Fatal(err)
	}

	session.Close()

	if waited := time.Since(start); waited < 300*time.Millisecond {
		t.Errorf("connected after %v, before the source service was listed", waited)
	}
}

// Pair pairs and trusts with no source role: bluealsa may be restarting meanwhile.
func TestPairNeedsNoRole(t *testing.T) {
	t.Parallel()

	stub := dialable()
	stub.uuids = []string{sinkUUID}
	stack, _ := serve(t, stub)

	err := stack.Pair(context.Background(), speakerAddr)
	if err != nil {
		t.Fatal(err)
	}

	want := []string{"pair", "set " + string(speakerPath) + " Trusted true"}
	if got := stub.recorded(); !reflect.DeepEqual(got, want) {
		t.Errorf("calls = %q, want %q", got, want)
	}
}

func TestPairCancelledOnTimeout(t *testing.T) {
	t.Parallel()

	stub := dialable()
	stub.pairWait = time.Second // the stub answers one call at a time: CancelPairing waits for it
	stack, _ := serve(t, stub)

	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()

	err := stack.Pair(ctx, speakerAddr)
	if !errors.Is(err, ErrGone) {
		t.Fatalf("err = %v, want ErrGone", err)
	}

	// BlueZ is told to stop pairing, so the radio is free again at once.
	want := []string{"pair", "cancel pairing"}
	if got := stub.recorded(); !reflect.DeepEqual(got, want) {
		t.Errorf("calls = %q, want %q", got, want)
	}
}

func TestDialOfAPairedDeviceSkipsPairing(t *testing.T) {
	t.Parallel()

	stub := dialable()
	stub.objs = objects{speakerPath: speaker(true, []string{sinkUUID}, 0)}
	stack, _ := serve(t, stub)

	stack.Expect = func(dbus.ObjectPath) func() {
		t.Error("the agent was told to expect a paired device")

		return func() {}
	}

	session, err := stack.Dial(context.Background(), speakerAddr)
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()

	if got := stub.recorded(); !reflect.DeepEqual(got, []string{"connect " + sinkUUID}) {
		t.Errorf("calls = %q", got)
	}
}

func TestDialFailures(t *testing.T) {
	t.Parallel()

	cases := map[string]struct {
		change func(*fake)
		want   error
	}{
		"not found": {func(stub *fake) { stub.objs = objects{} }, ErrGone},
		"wrong PIN": {func(stub *fake) { stub.pairErr = "org.bluez.Error.AuthenticationFailed" }, ErrRefused},
		"no answer": {func(stub *fake) { stub.pairErr = "org.bluez.Error.ConnectionAttemptFailed" }, ErrGone},
		"mono PCM":  {func(stub *fake) { stub.pcm["Channels"] = dbus.MakeVariant(byte(1)) }, ErrRefused},
		"odd rate":  {func(stub *fake) { stub.pcm["Sampling"] = dbus.MakeVariant(uint32(16000)) }, ErrRefused},
		"no role":   {func(stub *fake) { stub.uuids = []string{sinkUUID} }, errNoRole},
		"radio off": {func(stub *fake) { stub.powered = false }, errNoRole},
		"no PCM":    {func(stub *fake) { stub.pcm = nil }, ErrGone},
	}
	for name, testCase := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			stub := dialable()
			testCase.change(stub)
			stack, _ := serve(t, stub)

			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			defer cancel()

			session, err := stack.Dial(ctx, speakerAddr)
			if session != nil {
				session.Close()
			}

			if !errors.Is(err, testCase.want) {
				t.Errorf("err = %v, want %v", err, testCase.want)
			}
		})
	}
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

	total := 0
	for {
		m, err := pipes.read.Read(buf[total:])
		total += m

		if err != nil || m == 0 {
			break
		}
	}

	if total == 0 || total > limit || total%audio.BlockBytes != 0 {
		t.Errorf("pipe held %d bytes, cap %d, block %d", total, limit, audio.BlockBytes)
	}

	// What waits in the pipe sounds after bluealsa's own delay: it counts too.
	empty, _ := session.Buffered()
	session.Write(block(1), 0)

	full, _ := session.Buffered()
	if want := time.Duration(audio.BlockBytes) * time.Second / time.Duration(audio.BytesPerSecond); full-empty != want {
		t.Errorf("a block in the pipe added %v, want %v", full-empty, want)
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

	if !errors.Is(session.Err(), syscall.EPIPE) {
		t.Errorf("err %v, not the broken pipe", session.Err())
	}
}

// A PCM that bluealsa no longer has ends the session at the next delay read.
func TestGonePCMEndsTheSession(t *testing.T) {
	t.Parallel()

	stub := dialable()
	stack, _ := serve(t, stub)

	session, err := stack.Dial(context.Background(), speakerAddr)
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()

	if !session.readDelay(context.Background()) {
		t.Fatal("a PCM that is there read as gone")
	}

	stub.mu.Lock()
	stub.pcmGone = true
	stub.mu.Unlock()

	if session.readDelay(context.Background()) {
		t.Error("a gone PCM read as there")
	}
}
