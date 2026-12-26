// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

// Package btout plays the mix on a Bluetooth speaker or headphones: the speaker as the A2DP
// source, the device as the sink (ADR 0154). BlueZ pairs and connects the device; bluealsa,
// started by bt.sh with its a2dp-source profile while an output is kept, encodes SBC and
// hands soundtapd a pipe to write PCM into. Nothing else is added to the image.
package btout

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"net"
	"os"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/godbus/dbus/v5"
	"golang.org/x/sys/unix"

	"github.com/stein155/soundtap/app/internal/audio"
	"github.com/stein155/soundtap/app/internal/safego"
	"github.com/stein155/soundtap/app/internal/sysbus"
)

const (
	bluez        = "org.bluez"
	bluealsa     = "org.bluealsa"
	adapterPath  = dbus.ObjectPath("/org/bluez/hci0")
	adapterIface = "org.bluez.Adapter1"
	deviceIface  = "org.bluez.Device1"
	propsIface   = "org.freedesktop.DBus.Properties"
	managerPath  = dbus.ObjectPath("/org/bluealsa")
	pcmIface     = "org.bluealsa.PCM1"
	objectsCall  = "org.freedesktop.DBus.ObjectManager.GetManagedObjects"
	// sinkUUID is the A2DP Audio Sink service: what a speaker or headphones offer.
	sinkUUID = "0000110b-0000-1000-8000-00805f9b34fb"
	// sourceUUID is the A2DP Audio Source service, which BlueZ lists on the adapter once
	// bluealsa's source endpoint is registered with it.
	sourceUUID = "0000110a-0000-1000-8000-00805f9b34fb"
	// sourceProfile is bluealsa's name for the role in which this speaker sends.
	sourceProfile = "A2DP-source"
	// formatS16LE is bluealsa's PCM format code for signed 16-bit little-endian.
	formatS16LE = 0x8210
	// majorAudio is the major device class of speakers and headphones (Audio/Video), the
	// 5 bits above the minor class's 6 and the 2 format bits.
	majorAudio = 0x04
	majorShift = 8
	majorMask  = 0x1f
	// sbcRate is the other rate every SBC sink takes beside audio.SampleRate.
	sbcRate = 44100
	// frameBytes is one S16LE stereo frame, the only PCM format played.
	frameBytes = 4
	maxPercent = 100
)

const (
	// Latency is what a device is taken to keep before it sounds a block while bluealsa
	// reports no delay of its own: the middle of what Bluetooth speakers do. The row's
	// delay slider sets the rest.
	Latency = 200 * time.Millisecond
	// pipeMax is the most of the mix the pipe into bluealsa may hold: bluealsa takes it at
	// the radio's pace, and a block that would stand behind more is dropped, so a mix whose
	// clock runs a little fast never piles up.
	pipeMax = 100 * time.Millisecond
	// pollEvery is how often a session reads the device's delay, and so learns that it went.
	pollEvery = 2 * time.Second
	// stepEvery paces the waits for the stack and for the PCM.
	stepEvery   = 250 * time.Millisecond
	callTimeout = 5 * time.Second
	// roleWait is how long a dial waits for bt.sh to restart the stack with the source role.
	roleWait = 30 * time.Second
	// pcmWait is how long a connected device may take before bluealsa offers its PCM.
	pcmWait = 10 * time.Second
	// ScanTime is how long a search for devices runs: the radio's time is shared with the
	// Wi-Fi and with any phone, so only when the owner asks.
	ScanTime = 15 * time.Second
)

var (
	// ErrRefused is a device that will not pair, or one whose stream this speaker cannot
	// play.
	ErrRefused = errors.New("bluetooth device refused")
	// ErrGone is a device that did not answer: switched off or out of range.
	ErrGone = errors.New("bluetooth device did not answer")
	// errNoRole is a stack that did not come back with the source role in time.
	errNoRole = errors.New("bluetooth source role not started")
	errBadPCM = errors.New("bluetooth PCM format not playable")
	// errBusGone and errPCMGone are why a session that played ended: the system bus
	// connection closed, or bluealsa no longer has the PCM (the device went).
	errBusGone = errors.New("system bus connection closed")
	errPCMGone = errors.New("bluealsa no longer has the PCM")
)

// Bus opens a connection to the system bus; the caller closes it.
type Bus func(ctx context.Context) (*sysbus.Conn, error)

// Stack reaches BlueZ and bluealsa for the outputs.
type Stack struct {
	Bus Bus
	// Expect has the pairing agent answer for the one device this speaker pairs, without
	// a pairing window; the func it returns ends that. Nil leaves the agent as it is.
	Expect func(device dbus.ObjectPath) (done func())
	// open is bluealsa's PCM1.Open; a test swaps it, as its bus passes no descriptors.
	open func(ctx context.Context, conn *sysbus.Conn, pcm dbus.ObjectPath) (*os.File, *os.File, error)
	// scanTime is how long Scan searches; 0 is ScanTime. A test shortens it.
	scanTime time.Duration
}

// Found is a device a search found.
type Found struct {
	Addr string
	Name string
}

// DevicePath is BlueZ's object for the device at addr (AA:BB:CC:DD:EE:FF).
func DevicePath(addr string) dbus.ObjectPath {
	return adapterPath + "/dev_" + dbus.ObjectPath(strings.ReplaceAll(strings.ToUpper(addr), ":", "_"))
}

// Address is the device address of a BlueZ object under the adapter, "" for any other.
func Address(path dbus.ObjectPath) string {
	rest, ok := strings.CutPrefix(string(path), string(adapterPath)+"/dev_")
	if !ok {
		return ""
	}

	rest, _, _ = strings.Cut(rest, "/")
	addr := strings.ReplaceAll(rest, "_", ":")

	_, err := net.ParseMAC(addr)
	if err != nil || len(addr) != len("00:00:00:00:00:00") {
		return ""
	}

	return addr
}

// objects is ObjectManager.GetManagedObjects' answer.
type objects = map[dbus.ObjectPath]map[string]map[string]dbus.Variant

func managed(ctx context.Context, conn *sysbus.Conn) (objects, error) {
	ctx, cancel := context.WithTimeout(ctx, callTimeout)
	defer cancel()

	var objs objects

	err := conn.Object(bluez, "/").CallWithContext(ctx, objectsCall, 0).Store(&objs)
	if err != nil {
		return nil, fmt.Errorf("bluez objects: %w", err)
	}

	return objs, nil
}

// call calls BlueZ.
func call(ctx context.Context, conn *sysbus.Conn, path dbus.ObjectPath, iface, member string, args ...any) error {
	_, err := conn.Call(ctx, bluez, path, iface, member, args...)
	if err != nil {
		return fmt.Errorf("%s.%s: %w", iface, member, err)
	}

	return nil
}

func flag(props map[string]dbus.Variant, key string) bool {
	b, _ := props[key].Value().(bool)

	return b
}

// Scan searches for speakers and headphones for ScanTime and returns those that are not
// paired. It searches classic Bluetooth only: A2DP is not on Low Energy.
func (s *Stack) Scan(ctx context.Context) ([]Found, error) {
	conn, err := s.Bus(ctx)
	if err != nil {
		return nil, err
	}
	defer func() { _ = conn.Close() }()

	filter := map[string]dbus.Variant{"Transport": dbus.MakeVariant("bredr")}

	err = call(ctx, conn, adapterPath, adapterIface, "SetDiscoveryFilter", filter)
	if err == nil {
		err = call(ctx, conn, adapterPath, adapterIface, "StartDiscovery")
	}

	if err != nil {
		return nil, err
	}

	scanFor := s.scanTime
	if scanFor == 0 {
		scanFor = ScanTime
	}

	select {
	case <-ctx.Done():
	case <-time.After(scanFor):
	}

	// The search also ends with this connection; stopping it now frees the radio at once.
	stop, cancel := context.WithTimeout(context.WithoutCancel(ctx), callTimeout)
	_ = call(stop, conn, adapterPath, adapterIface, "StopDiscovery")

	cancel()

	objs, err := managed(context.WithoutCancel(ctx), conn)
	if err != nil {
		return nil, err
	}

	return sinks(objs), nil
}

// sinks are the unpaired devices in objs that take audio: they offer the A2DP sink, or
// say they are audio devices when they say nothing of their services.
func sinks(objs objects) []Found {
	var found []Found

	for _, path := range slices.Sorted(maps.Keys(objs)) {
		props, ok := objs[path][deviceIface]
		if !ok || flag(props, "Paired") || Address(path) == "" {
			continue
		}

		uuids, _ := props["UUIDs"].Value().([]string)
		class, _ := props["Class"].Value().(uint32)

		if !slices.Contains(uuids, sinkUUID) && (len(uuids) > 0 || (class>>majorShift)&majorMask != majorAudio) {
			continue
		}

		name, _ := props["Alias"].Value().(string)
		if n, _ := props["Name"].Value().(string); n != "" {
			name = n
		}

		found = append(found, Found{Addr: Address(path), Name: name})
	}

	return found
}

// Forget removes the pairing with addr. A device BlueZ does not know is forgotten already.
func (s *Stack) Forget(ctx context.Context, addr string) error {
	conn, err := s.Bus(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = conn.Close() }()

	err = call(ctx, conn, adapterPath, adapterIface, "RemoveDevice", DevicePath(addr))
	if err != nil && sysbus.ErrorName(err) != "org.bluez.Error.DoesNotExist" {
		return err
	}

	return nil
}

// Pair pairs with the device at addr and trusts it, if it is not yet. Pairing needs no
// source role: it is done as soon as a found device is chosen, while BlueZ still knows it.
func (s *Stack) Pair(ctx context.Context, addr string) error {
	conn, err := s.Bus(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = conn.Close() }()

	return s.bond(ctx, conn, DevicePath(addr))
}

// Dial pairs with the device at addr if it is not yet, connects its A2DP sink and opens
// bluealsa's PCM for it. The device stays paired whatever comes after. ctx bounds the dial
// only: the session ends when its bus connection closes, so that lives until Close.
func (s *Stack) Dial(ctx context.Context, addr string) (*Session, error) {
	conn, err := s.Bus(context.WithoutCancel(ctx))
	if err != nil {
		return nil, err
	}

	session, err := s.connect(ctx, conn, DevicePath(addr))
	if err != nil {
		_ = conn.Close()

		return nil, err
	}

	return session, nil
}

func (s *Stack) connect(ctx context.Context, conn *sysbus.Conn, dev dbus.ObjectPath) (*Session, error) {
	err := s.bond(ctx, conn, dev)
	if err != nil {
		return nil, err
	}

	err = waitRole(ctx, conn)
	if err != nil {
		return nil, err
	}

	err = call(ctx, conn, dev, deviceIface, "ConnectProfile", sinkUUID)
	if err != nil && sysbus.ErrorName(err) != "org.bluez.Error.AlreadyConnected" {
		return nil, fmt.Errorf("%w: %w", ErrGone, err)
	}

	session, err := s.openPCM(ctx, conn, dev)
	if err != nil {
		disconnect(ctx, conn, dev)

		return nil, err
	}

	return session, nil
}

// bond pairs with dev and trusts it, so that it may connect back on its own. One paired
// before is left as it is.
func (s *Stack) bond(ctx context.Context, conn *sysbus.Conn, dev dbus.ObjectPath) error {
	objs, err := managed(ctx, conn)
	if err != nil {
		return err
	}

	props, ok := objs[dev][deviceIface]
	if !ok {
		// Neither paired nor found by a recent search.
		return ErrGone
	}

	if !flag(props, "Paired") {
		if s.Expect != nil {
			done := s.Expect(dev)
			defer done()
		}

		err = call(ctx, conn, dev, deviceIface, "Pair")
		if err != nil && ctx.Err() != nil {
			s.cancelPairing(context.WithoutCancel(ctx), dev)
		}

		switch name := sysbus.ErrorName(err); {
		case err == nil, name == "org.bluez.Error.AlreadyExists":
		case strings.HasPrefix(name, "org.bluez.Error.Authentication"):
			return fmt.Errorf("%w: %w", ErrRefused, err)
		default:
			return fmt.Errorf("%w: %w", ErrGone, err)
		}
	}

	if flag(props, "Trusted") {
		return nil
	}

	return call(ctx, conn, dev, propsIface, "Set", deviceIface, "Trusted", dbus.MakeVariant(true))
}

// cancelPairing stops a pairing BlueZ goes on with after the call gave up, so the radio is
// free again at once. Over a connection of its own: the call's went with its context.
func (s *Stack) cancelPairing(ctx context.Context, dev dbus.ObjectPath) {
	ctx, cancel := context.WithTimeout(ctx, callTimeout)
	defer cancel()

	conn, err := s.Bus(ctx)
	if err != nil {
		return // no bus: nothing to tell BlueZ
	}
	defer func() { _ = conn.Close() }()

	_ = call(ctx, conn, dev, deviceIface, "CancelPairing") // no pairing left to cancel
}

// waitRole waits until the adapter is powered and offers the A2DP source service: bt.sh
// restarts bluealsa with the source role once the outputs file names a Bluetooth output
// (ADR 0154). BlueZ lists the service only once bluealsa's source endpoint is registered with
// it; bluealsa names the role a moment before that, and a connect then is refused with
// "Protocol not available".
func waitRole(ctx context.Context, conn *sysbus.Conn) error {
	ctx, cancel := context.WithTimeout(ctx, roleWait)
	defer cancel()

	for {
		if hasRole(ctx, conn) {
			return nil
		}

		select {
		case <-ctx.Done():
			return errNoRole
		case <-time.After(stepEvery):
		}
	}
}

func hasRole(ctx context.Context, conn *sysbus.Conn) bool {
	ctx, cancel := context.WithTimeout(ctx, callTimeout)
	defer cancel()

	var powered bool

	err := conn.Object(bluez, adapterPath).CallWithContext(ctx, propsIface+".Get", 0, adapterIface, "Powered").
		Store(&powered)
	if err != nil || !powered {
		return false
	}

	var uuids []string

	err = conn.Object(bluez, adapterPath).CallWithContext(ctx, propsIface+".Get", 0, adapterIface, "UUIDs").
		Store(&uuids)

	return err == nil && slices.Contains(uuids, sourceUUID)
}

// pcm is one of bluealsa's PCMs with the properties a session needs.
type pcm struct {
	path     dbus.ObjectPath
	format   uint16
	channels byte
	rate     uint32
}

// findPCM is bluealsa's PCM that plays to dev, if it has one yet.
func findPCM(ctx context.Context, conn *sysbus.Conn, dev dbus.ObjectPath) (pcm, bool) {
	ctx, cancel := context.WithTimeout(ctx, callTimeout)
	defer cancel()

	// bluealsa 4.3, which the image ships, lists its PCMs as objects only: its manager has no
	// GetPCMs.
	var objs objects

	err := conn.Object(bluealsa, managerPath).CallWithContext(ctx, objectsCall, 0).Store(&objs)
	if err != nil {
		return pcm{}, false
	}

	for path, ifaces := range objs {
		props, ok := ifaces[pcmIface]
		if !ok {
			continue
		}

		device, _ := props["Device"].Value().(dbus.ObjectPath)
		transport, _ := props["Transport"].Value().(string)
		mode, _ := props["Mode"].Value().(string)

		if device == dev && strings.HasPrefix(transport, sourceProfile) && mode == "sink" {
			found := pcm{path: path}
			found.format, _ = props["Format"].Value().(uint16)
			found.channels, _ = props["Channels"].Value().(byte)
			found.rate, _ = props["Sampling"].Value().(uint32)

			return found, true
		}
	}

	return pcm{}, false
}

// openPCM waits for bluealsa's PCM to dev and opens it.
func (s *Stack) openPCM(ctx context.Context, conn *sysbus.Conn, dev dbus.ObjectPath) (*Session, error) {
	wait, cancel := context.WithTimeout(ctx, pcmWait)
	defer cancel()

	var target pcm

	for found := false; !found; {
		target, found = findPCM(wait, conn, dev)
		if found {
			break
		}

		select {
		case <-wait.Done():
			return nil, fmt.Errorf("%w: no PCM", ErrGone)
		case <-time.After(stepEvery):
		}
	}

	// SBC sinks all take 44100 and 48000 Hz in stereo; bluealsa picks one of them.
	if target.format != formatS16LE || target.channels != 2 ||
		(target.rate != audio.SampleRate && target.rate != sbcRate) {
		return nil, fmt.Errorf("%w: %w: %#x %d ch %d Hz",
			ErrRefused, errBadPCM, target.format, target.channels, target.rate)
	}

	open := s.open
	if open == nil {
		open = openPCM
	}

	stream, control, err := open(ctx, conn, target.path)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrGone, err)
	}

	// Fd once: every call sets the descriptor back to blocking.
	descriptor := int(stream.Fd())

	err = unix.SetNonblock(descriptor, true)
	if err != nil {
		_ = stream.Close()
		_ = control.Close()

		return nil, fmt.Errorf("pcm pipe: %w", err)
	}

	session := &Session{
		conn: conn, dev: dev, pcm: target.path, stream: stream, control: control,
		fd: descriptor, done: make(chan struct{}),
		max:       int(pipeMax * time.Duration(audio.BytesPerSecond) / time.Second),
		perSecond: int(target.rate) * frameBytes,
	}
	// A block that does not fit whole would be cut mid-frame and shift every sample after
	// it, so the cap also stays inside the pipe.
	size, err := pipeSize(session.fd)
	if err == nil {
		session.max = min(session.max, size)
	}

	if target.rate != audio.SampleRate {
		session.resampler = audio.NewResampler(int(target.rate))
	}

	session.readDelay(ctx)

	safego.Go("btout.watch", session.watch)

	return session, nil
}

// openPCM is bluealsa's PCM1.Open: the stream pipe and the controller socket.
func openPCM(ctx context.Context, conn *sysbus.Conn, path dbus.ObjectPath) (*os.File, *os.File, error) {
	ctx, cancel := context.WithTimeout(ctx, callTimeout)
	defer cancel()

	var stream, control dbus.UnixFD

	err := conn.Object(bluealsa, path).CallWithContext(ctx, pcmIface+".Open", 0).Store(&stream, &control)
	if err != nil {
		return nil, nil, fmt.Errorf("open %s: %w", path, err)
	}

	streamFile := os.NewFile(uintptr(stream), "bluealsa-pcm")   //nolint:gosec // G115: never negative
	controlFile := os.NewFile(uintptr(control), "bluealsa-ctl") //nolint:gosec // G115: never negative

	return streamFile, controlFile, nil
}

// disconnect drops the link with dev, which leaves the device free for its owner.
func disconnect(ctx context.Context, conn *sysbus.Conn, dev dbus.ObjectPath) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), callTimeout)
	defer cancel()

	_ = call(ctx, conn, dev, deviceIface, "Disconnect")
}

// Session is one open stream to a Bluetooth device.
type Session struct {
	conn      *sysbus.Conn
	dev, pcm  dbus.ObjectPath
	stream    *os.File
	control   *os.File
	fd        int
	max       int // pipeMax in bytes
	perSecond int // the PCM's bytes a second
	resampler *audio.Resampler
	buf       []byte

	percent atomic.Int32 // silent until SetVolume
	delay   atomic.Int64 // what bluealsa reports, 0 when nothing
	closing atomic.Bool
	hungUp  atomic.Bool
	err     error // why it ended: set once, before done closes
	once    sync.Once
	done    chan struct{}
}

// Write passes one block of the mix to the device at the session's volume. It never waits:
// what bluealsa has not taken yet bounds what is written. lead is not used: a Bluetooth
// sink plays what it gets as it gets it.
func (s *Session) Write(pcm []byte, _ time.Duration) {
	if s.ended() {
		return
	}

	if s.resampler != nil {
		pcm = s.resampler.Convert(pcm)
	}

	waiting, err := pipeHolds(s.fd)
	if err == nil && waiting+len(pcm) > s.max {
		return
	}

	_, _ = audio.WriteGain(pipe{s}, pcm, audio.VolumeGain(int(s.percent.Load())), &s.buf)
}

// pipe writes to the session's stream without waiting.
type pipe struct{ s *Session }

func (p pipe) Write(data []byte) (int, error) {
	n, err := unix.Write(p.s.fd, data)

	switch {
	case err == nil:
		return n, nil
	case errors.Is(err, unix.EAGAIN):
		return len(data), nil // dropped: bluealsa is behind
	default:
		// EPIPE: bluealsa closed the PCM, the device went.
		p.s.end(true, fmt.Errorf("bluealsa pcm: %w", err))

		return 0, fmt.Errorf("pcm pipe: %w", err)
	}
}

// SetVolume sets the level the samples are scaled to (the speaker's own volume curve).
func (s *Session) SetVolume(_ context.Context, percent int) error {
	s.percent.Store(int32(min(max(percent, 0), maxPercent)))

	return nil
}

// Buffered is how long a block written now takes to sound: what the pipe still holds, then
// what bluealsa reports, or Latency while it reports nothing.
func (s *Session) Buffered() (time.Duration, bool) {
	wait := time.Duration(s.delay.Load())
	if wait <= 0 {
		wait = Latency
	}

	waiting, err := pipeHolds(s.fd)
	if err == nil && s.perSecond > 0 {
		wait += time.Duration(waiting) * time.Second / time.Duration(s.perSecond)
	}

	return wait, true
}

// Done is closed when the session ended.
func (s *Session) Done() <-chan struct{} { return s.done }

// HungUp reports, after Done, that the device ended the session itself: switched off, out
// of range, or taken by its owner.
func (s *Session) HungUp() bool { return s.hungUp.Load() }

// Err is, after Done, why the session ended; nil after Close.
func (s *Session) Err() error {
	select {
	case <-s.done:
		return s.err
	default:
		return nil
	}
}

// Close ends the session and drops the link, so that the device is free. Only Close
// closes the pipe: Write may run until it is called, and must never find its descriptor
// given to another file.
func (s *Session) Close() {
	s.closing.Store(true)
	s.end(false, nil)
	_ = s.stream.Close()
	_ = s.control.Close()
	disconnect(context.Background(), s.conn, s.dev)
	_ = s.conn.Close()
}

func (s *Session) ended() bool {
	select {
	case <-s.done:
		return true
	default:
		return false
	}
}

// end marks the session over once; hungUp says the device went, unless Close came first.
func (s *Session) end(hungUp bool, err error) {
	s.once.Do(func() {
		s.hungUp.Store(hungUp && !s.closing.Load())
		s.err = err
		close(s.done)
	})
}

// watch reads the device's delay until the session ends; a PCM that is gone ends it.
func (s *Session) watch() {
	ticker := time.NewTicker(pollEvery)
	defer ticker.Stop()

	for {
		select {
		case <-s.done:
			return
		case <-s.conn.Done():
			s.end(true, errBusGone)

			return
		case <-ticker.C:
			if !s.readDelay(context.Background()) {
				s.end(true, errPCMGone)

				return
			}
		}
	}
}

// readDelay reads bluealsa's Delay (tenths of a ms) and reports whether the PCM is still
// there.
func (s *Session) readDelay(ctx context.Context) bool {
	ctx, cancel := context.WithTimeout(ctx, callTimeout)
	defer cancel()

	var tenths uint16

	err := s.conn.Object(bluealsa, s.pcm).CallWithContext(ctx, propsIface+".Get", 0, pcmIface, "Delay").Store(&tenths)
	if err != nil {
		// Any answer but the delay is a PCM, or a bluealsa, that is gone; no answer at all
		// is a slow bus.
		return sysbus.ErrorName(err) == ""
	}

	s.delay.Store(int64(time.Duration(tenths) * 100 * time.Microsecond))

	return true
}
