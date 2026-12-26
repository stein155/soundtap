// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package cast

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"encoding/binary"
	"encoding/json"
	"errors"
	"io"
	"math/big"
	"net"
	"net/http"
	"net/netip"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stein155/soundtap/app/internal/audio"
)

// standIn is a Cast device for the tests: it speaks the protocol as far as a sender needs,
// and fetches the stream it is told to load as a device does.
type standIn struct {
	t        *testing.T
	listener net.Listener
	// apps is what runs on it before the sender launches its own.
	apps []application
	// launchFails has it answer the launch with an error.
	launchFails bool
	// noTransport launches the media receiver without a transport to it; noFetch does not
	// fetch the stream; deaf answers nothing on the platform's namespace.
	noTransport, noFetch, deaf bool
	// leftover is the media status of a media receiver in apps.
	leftover []any
	// keeps is how much of the stream it holds before it plays, as it reports.
	keeps time.Duration
	// muted is a device muted on its own controls before the sender came; launchMuted one
	// muted there while the sender started.
	muted, launchMuted bool

	mu       sync.Mutex
	conn     *tls.Conn
	said     []map[string]any // what the sender said, but for pings and pongs
	pongs    int
	url      string
	stream   bytes.Buffer // what it fetched, the header included
	fetchErr error
}

func certificate(t *testing.T) tls.Certificate {
	t.Helper()

	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}

	template := &x509.Certificate{SerialNumber: big.NewInt(1), NotAfter: time.Now().Add(time.Hour)}

	der, err := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}

	return tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key}
}

func newStandIn(t *testing.T) *standIn {
	t.Helper()

	listener, err := tls.Listen("tcp4", "127.0.0.1:0", &tls.Config{
		Certificates: []tls.Certificate{certificate(t)}, MinVersion: tls.VersionTLS12,
	})
	if err != nil {
		t.Fatal(err)
	}

	device := &standIn{t: t, listener: listener, keeps: 2 * time.Second}
	t.Cleanup(func() {
		_ = listener.Close()

		device.mu.Lock()
		defer device.mu.Unlock()

		if device.conn != nil {
			_ = device.conn.Close()
		}
	})

	go device.serve() //nolint:nolintlint // a test's device

	return device
}

func (d *standIn) addr() netip.AddrPort {
	return netip.MustParseAddrPort(d.listener.Addr().String())
}

func (d *standIn) serve() {
	raw, err := d.listener.Accept()
	if err != nil {
		return
	}

	conn, _ := raw.(*tls.Conn)

	d.mu.Lock()
	d.conn = conn
	d.mu.Unlock()

	for {
		got, err := readFrame(conn)
		if err != nil {
			return
		}

		var msg map[string]any
		if json.Unmarshal([]byte(got.payload), &msg) != nil {
			d.t.Errorf("not JSON: %q", got.payload)

			return
		}

		d.answer(got, msg)
	}
}

// answer is the device's side of one message.
func (d *standIn) answer(got frame, msg map[string]any) {
	kind, _ := msg["type"].(string)
	request, _ := msg["requestId"].(float64)

	d.mu.Lock()

	switch kind {
	case "PING":
		d.mu.Unlock()
		d.say(nsHeartbeat, got.source, map[string]any{"type": "PONG"})

		return
	case "PONG":
		d.pongs++
		d.mu.Unlock()

		return
	default:
	}

	d.said = append(d.said, msg)
	d.mu.Unlock()

	switch {
	case d.deaf && got.namespace == nsReceiver:
	case kind == "GET_STATUS" && got.namespace == nsReceiver:
		d.say(nsReceiver, got.source, map[string]any{
			"type": "RECEIVER_STATUS", "requestId": request, "status": map[string]any{
				"applications": d.apps, "volume": map[string]any{"level": 0.5, "muted": d.muted},
			},
		})
	case kind == "LAUNCH" && d.launchFails:
		d.say(nsReceiver, got.source, map[string]any{
			"type": "LAUNCH_ERROR", "requestId": request, "reason": "NOT_FOUND",
		})
	case kind == "LAUNCH":
		d.running(request)
	case kind == "LOAD":
		media, _ := msg["media"].(map[string]any)
		url, _ := media["contentId"].(string)

		d.mu.Lock()
		d.url = url
		d.mu.Unlock()

		if !d.noFetch {
			go d.fetch(url) //nolint:nolintlint // a test's device
		}
	case kind == "GET_STATUS" && got.namespace == nsMedia && got.destination != "transport-1":
		d.say(nsMedia, got.source, map[string]any{"type": "MEDIA_STATUS", "requestId": request, "status": d.leftover})
	case kind == "STOP":
		d.say(nsReceiver, got.source, map[string]any{
			"type": "RECEIVER_STATUS", "requestId": request, "status": map[string]any{"applications": []any{}},
		})
	case kind == "GET_STATUS" && got.namespace == nsMedia:
		d.mu.Lock()
		played := float64(d.stream.Len()-44)/audio.BytesPerSecond - d.keeps.Seconds()
		d.mu.Unlock()

		d.say(nsMedia, got.source, map[string]any{"type": "MEDIA_STATUS", "requestId": request, "status": []any{
			map[string]any{"mediaSessionId": 1, "playerState": "PLAYING", "currentTime": max(played, 0)},
		}})
	default:
	}
}

// running says the media receiver runs, after a launch.
func (d *standIn) running(request float64) {
	transport := "transport-1"
	if d.noTransport {
		transport = ""
	}

	apps := []application{{AppID: mediaReceiver, SessionID: "session-1", TransportID: transport}}
	muted := d.muted || d.launchMuted

	d.say(nsReceiver, senderID, map[string]any{
		"type": "RECEIVER_STATUS", "requestId": request,
		"status": map[string]any{"applications": apps, "volume": map[string]any{"level": 0.2, "muted": muted}},
	})
}

// say sends the sender a message.
func (d *standIn) say(namespace, sender string, msg map[string]any) {
	payload, err := json.Marshal(msg)
	if err != nil {
		d.t.Error(err)
	}

	d.mu.Lock()
	defer d.mu.Unlock()

	_, _ = d.conn.Write(encodeFrame(frame{
		source: platformID, destination: sender, namespace: namespace, payload: string(payload),
	}))
}

// fetch reads the stream as a device does, until it ends.
func (d *standIn) fetch(url string) {
	resp, err := http.Get(url) //nolint:noctx // the URL the sender gave
	if err != nil {
		d.mu.Lock()
		d.fetchErr = err
		d.mu.Unlock()

		return
	}
	defer resp.Body.Close()

	if resp.Header.Get("Content-Type") != "audio/wav" {
		d.t.Errorf("stream of type %q", resp.Header.Get("Content-Type"))
	}

	var chunk [4096]byte

	for {
		n, err := resp.Body.Read(chunk[:])

		d.mu.Lock()
		d.stream.Write(chunk[:n])
		d.mu.Unlock()

		if err != nil {
			return
		}
	}
}

func (d *standIn) fetched() []byte {
	d.mu.Lock()
	defer d.mu.Unlock()

	return bytes.Clone(d.stream.Bytes())
}

func (d *standIn) types() []string {
	d.mu.Lock()
	defer d.mu.Unlock()

	types := make([]string, 0, len(d.said))

	for _, msg := range d.said {
		kind, _ := msg["type"].(string)
		types = append(types, kind)
	}

	return types
}

func (d *standIn) last(kind string) map[string]any {
	d.mu.Lock()
	defer d.mu.Unlock()

	for _, msg := range slices.Backward(d.said) {
		if msg["type"] == kind {
			return msg
		}
	}

	return nil
}

func eventually(t *testing.T, check func() bool) {
	t.Helper()

	for range 600 {
		if check() {
			return
		}

		time.Sleep(5 * time.Millisecond)
	}

	t.Fatal("did not happen within 3 s")
}

func dialStandIn(t *testing.T, device *standIn) *Session {
	t.Helper()

	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()

	session, err := Dial(ctx, device.addr(), 20)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(session.Close)

	return session
}

func block(value int16) []byte {
	pcm := make([]byte, audio.BlockBytes)
	for i := 0; i < len(pcm); i += 2 {
		binary.LittleEndian.PutUint16(pcm[i:], uint16(value))
	}

	return pcm
}

// A session launches the media receiver, loads its stream, and the device gets the mix as
// it was written, sample for sample, after a WAV header of the mix's format.
func TestStreamReachesTheDevice(t *testing.T) {
	t.Parallel()

	device := newStandIn(t)
	session := dialStandIn(t, device)

	want := []string{"CONNECT", "GET_STATUS", setVolume, setVolume, "LAUNCH", "CONNECT", "LOAD"}

	eventually(t, func() bool { return len(device.types()) == len(want) })

	if got := device.types(); !slices.Equal(got, want) {
		t.Fatalf("said %v, want %v", got, want)
	}

	load := device.last("LOAD")
	media, _ := load["media"].(map[string]any)

	if media["contentType"] != "audio/wav" || media["streamType"] != "LIVE" {
		t.Fatalf("loaded %v", load)
	}

	// Nothing fetches the stream until the device asks: what comes before is not kept.
	eventually(t, func() bool { return session.streams.Load() == 1 })

	var mix []byte

	for i := range int16(20) {
		pcm := block(i)
		session.Write(pcm, 0)

		mix = append(mix, pcm...)

		time.Sleep(time.Millisecond)
	}

	eventually(t, func() bool { return len(device.fetched()) >= 44+len(mix) })

	got := device.fetched()
	header := got[:44]

	if string(header[:4]) != "RIFF" || string(header[8:16]) != "WAVEfmt " || string(header[36:40]) != "data" {
		t.Fatalf("header %q", header)
	}

	rate, channels := binary.LittleEndian.Uint32(header[24:]), binary.LittleEndian.Uint16(header[22:])
	if rate != 48000 || channels != 2 {
		t.Fatalf("%d Hz, %d channels", rate, channels)
	}

	if !bytes.Equal(got[44:], mix) {
		t.Fatal("the stream is not what was written")
	}
}

// The device's status tells how much it keeps before it plays.
func TestBufferedIsMeasured(t *testing.T) {
	t.Parallel()

	device := newStandIn(t)
	session := dialStandIn(t, device)

	eventually(t, func() bool { return session.streams.Load() == 1 })

	// Three seconds of mix in: the device reports having played one of them.
	for range 150 {
		session.Write(block(1), 0)
		time.Sleep(time.Millisecond)
	}

	eventually(t, func() bool { return len(device.fetched()) == 44+150*audio.BlockBytes })

	if _, known := session.Buffered(); known {
		t.Fatal("known before the device said")
	}

	_ = session.send(nsMedia, session.transport, &message{Type: "GET_STATUS", RequestID: 99})

	eventually(t, func() bool {
		_, known := session.Buffered()

		return known
	})

	if got, _ := session.Buffered(); got != 2*time.Second {
		t.Fatalf("buffered %v, want 2s", got)
	}

	// A later measure moves it an eighth of the way.
	device.mu.Lock()
	device.keeps = 3 * time.Second
	device.mu.Unlock()

	_ = session.send(nsMedia, session.transport, &message{Type: "GET_STATUS", RequestID: 100})

	eventually(t, func() bool {
		got, _ := session.Buffered()

		return got == 2*time.Second+time.Second/8
	})
}

// A dial that fails after the launch stops the media receiver it launched.
func TestFailedStartFreesTheDevice(t *testing.T) {
	t.Parallel()

	device := newStandIn(t)
	device.noTransport = true

	_, err := Dial(t.Context(), device.addr(), 20)
	if !errors.Is(err, ErrRefused) {
		t.Fatalf("err %v, want ErrRefused", err)
	}

	eventually(t, func() bool { return device.last("STOP") != nil })
}

// A cancelled dial does not wait for a device that does not answer.
func TestCancelledDialReturns(t *testing.T) {
	t.Parallel()

	device := newStandIn(t)
	device.deaf = true

	ctx, cancel := context.WithCancel(t.Context())
	time.AfterFunc(50*time.Millisecond, cancel)

	start := time.Now()

	_, err := Dial(ctx, device.addr(), 20)
	if err == nil || time.Since(start) > time.Second {
		t.Fatalf("err %v after %v", err, time.Since(start))
	}
}

// A device that cannot fetch the stream fails the load: that is the network's doing, not
// the device's.
func TestUnfetchedStreamIsNotAHangUp(t *testing.T) {
	t.Parallel()

	device := newStandIn(t)
	device.noFetch = true
	session := dialStandIn(t, device)

	device.say(nsMedia, senderID, map[string]any{"type": "LOAD_FAILED", "requestId": 0})

	<-session.Done()

	if session.HungUp() {
		t.Fatal("an unfetched stream counts as hung up")
	}
}

// The volume is the device's own: a level, and 0 mutes it.
func TestVolumeIsTheDevices(t *testing.T) {
	t.Parallel()

	device := newStandIn(t)
	session := dialStandIn(t, device)

	err := session.SetVolume(t.Context(), 30)
	if err != nil {
		t.Fatal(err)
	}

	eventually(t, func() bool { return len(device.types()) >= 9 })

	err = session.SetVolume(t.Context(), 0)
	if err != nil {
		t.Fatal(err)
	}

	eventually(t, func() bool { return len(device.types()) >= 10 })

	device.mu.Lock()
	volumes := make([]any, 0, 3)

	for _, msg := range device.said[7:] {
		volumes = append(volumes, msg["volume"])
	}
	device.mu.Unlock()

	got, err := json.Marshal(volumes)
	if err != nil || string(got) != `[{"level":0.3},{"muted":false},{"muted":true}]` {
		t.Fatalf("volumes %s", got)
	}
}

// A device muted on its own controls (its maker's app, a phone, a voice) stays muted when a
// session starts: the level is set, the mute is left, and the session says it is muted.
func TestMutedDeviceStaysMuted(t *testing.T) {
	t.Parallel()

	device := newStandIn(t)
	device.muted = true
	session := dialStandIn(t, device)

	eventually(t, func() bool { return slices.Contains(device.types(), "LOAD") })

	device.mu.Lock()
	volumes := []any{}

	for _, msg := range device.said {
		if msg["type"] == setVolume {
			volumes = append(volumes, msg["volume"])
		}
	}
	device.mu.Unlock()

	got, err := json.Marshal(volumes)
	if err != nil || string(got) != `[{"level":0.2},{"muted":true}]` {
		t.Fatalf("volumes %s", got)
	}

	if muted, changed := session.Muted(); !muted || !changed {
		t.Fatalf("muted %v, changed %v", muted, changed)
	}
}

// A device muted on its own controls while the session starts is heard.
func TestMutedWhileStartingIsHeard(t *testing.T) {
	t.Parallel()

	device := newStandIn(t)
	device.launchMuted = true
	session := dialStandIn(t, device)

	if muted, changed := session.Muted(); !muted || !changed {
		t.Fatalf("muted %v, changed %v", muted, changed)
	}
}

// A mute or unmute on the device while it plays is heard, once each.
func TestDeviceMuteIsHeard(t *testing.T) {
	t.Parallel()

	device := newStandIn(t)
	session := dialStandIn(t, device)

	if muted, changed := session.Muted(); muted || !changed {
		t.Fatalf("at the start: muted %v, changed %v", muted, changed)
	}

	if _, changed := session.Muted(); changed {
		t.Fatal("changed twice")
	}

	status := func(request int, muted bool) {
		apps := []application{{AppID: mediaReceiver, SessionID: "session-1", TransportID: "transport-1"}}
		device.say(nsReceiver, senderID, map[string]any{
			"type": "RECEIVER_STATUS", "requestId": request,
			"status": map[string]any{"applications": apps, "volume": map[string]any{"level": 0.2, "muted": muted}},
		})
	}

	// The answer to a volume this session set is no news: it may come after a newer one.
	status(50, true)
	status(51, false)
	time.Sleep(20 * time.Millisecond)

	if _, changed := session.Muted(); changed {
		t.Fatal("its own volume taken for the device's")
	}

	for _, want := range []bool{true, false} {
		status(0, want)
		status(0, want)

		eventually(t, func() bool {
			muted, changed := session.Muted()

			return changed && muted == want
		})

		time.Sleep(20 * time.Millisecond)

		if _, changed := session.Muted(); changed {
			t.Fatalf("muted %v heard twice", want)
		}
	}
}

// A device that runs something else is not taken from whoever uses it; its idle screen
// does not count.
func TestBusyDeviceIsLeftAlone(t *testing.T) {
	t.Parallel()

	idle := newStandIn(t)
	idle.apps = []application{{AppID: "E8C28D3C", SessionID: "backdrop", IsIdleScreen: true}}
	dialStandIn(t, idle)

	busy := newStandIn(t)
	busy.apps = []application{{AppID: "2872939A", SessionID: "other"}}

	_, err := Dial(t.Context(), busy.addr(), 20)
	if !errors.Is(err, ErrBusy) {
		t.Fatalf("err %v, want ErrBusy", err)
	}

	if slices.Contains(busy.types(), "LAUNCH") {
		t.Fatal("launched on a busy device")
	}

	paused := newStandIn(t)
	paused.apps = []application{{AppID: mediaReceiver, SessionID: "phone", TransportID: "phone"}}
	paused.leftover = []any{map[string]any{"mediaSessionId": 1, "playerState": "PAUSED"}}

	_, err = Dial(t.Context(), paused.addr(), 20)
	if !errors.Is(err, ErrBusy) || slices.Contains(paused.types(), "STOP") {
		t.Fatalf("err %v, said %v: a paused cast was taken", err, paused.types())
	}

	refusing := newStandIn(t)
	refusing.launchFails = true

	_, err = Dial(t.Context(), refusing.addr(), 20)
	if !errors.Is(err, ErrRefused) {
		t.Fatalf("err %v, want ErrRefused", err)
	}
}

// A media receiver that plays nothing, as a soundtapd that died leaves behind, is stopped,
// and the device is taken: the volume is set before the stream is loaded.
func TestLeftoverReceiverIsStopped(t *testing.T) {
	t.Parallel()

	device := newStandIn(t)
	device.apps = []application{{AppID: mediaReceiver, SessionID: "left", TransportID: "left"}}
	device.leftover = []any{}

	dialStandIn(t, device)

	eventually(t, func() bool { return device.last("LOAD") != nil })

	if stop := device.last("STOP"); stop["sessionId"] != "left" {
		t.Fatalf("stopped %v", stop)
	}

	said := device.types()
	if slices.Index(said, setVolume) > slices.Index(said, "LOAD") || !slices.Contains(said, setVolume) {
		t.Fatalf("said %v: the volume after the load", said)
	}
}

// Somebody who casts something else to the device ends the session as the device's doing,
// and the session does not stop what now runs.
func TestAnotherAppHangsUp(t *testing.T) {
	t.Parallel()

	device := newStandIn(t)
	session := dialStandIn(t, device)

	device.say(nsReceiver, senderID, map[string]any{"type": "RECEIVER_STATUS", "requestId": 0, "status": map[string]any{
		"applications": []application{{AppID: "2872939A", SessionID: "other", TransportID: "other"}},
	}})

	<-session.Done()

	if !session.HungUp() {
		t.Fatal("not hung up")
	}

	if !errors.Is(session.Err(), errDeviceEnded) || !strings.Contains(session.Err().Error(), "RECEIVER_STATUS") {
		t.Fatalf("err %v does not say what the device said", session.Err())
	}

	session.Close()
	time.Sleep(50 * time.Millisecond)

	if slices.Contains(device.types(), "STOP") {
		t.Fatal("stopped another app")
	}
}

// Close stops the media receiver, which frees the device, and closes the stream's port.
func TestCloseFreesTheDevice(t *testing.T) {
	t.Parallel()

	device := newStandIn(t)
	session := dialStandIn(t, device)

	eventually(t, func() bool { return session.streams.Load() == 1 })

	device.mu.Lock()
	url := device.url
	device.mu.Unlock()

	session.Close()

	if session.HungUp() || session.Err() != nil {
		t.Fatalf("hung up %v, err %v", session.HungUp(), session.Err())
	}

	eventually(t, func() bool { return device.last("STOP") != nil })

	if stop := device.last("STOP"); stop["sessionId"] != "session-1" {
		t.Fatalf("stopped %v", stop)
	}

	resp, err := http.Get(url) //nolint:noctx // the URL the sender gave
	if err == nil {
		_ = resp.Body.Close()

		t.Fatal("the stream is still served")
	}
}

// A device that goes silent is gone: the session ends, not as the device's doing.
func TestNetworkDropIsNotAHangUp(t *testing.T) {
	t.Parallel()

	device := newStandIn(t)
	session := dialStandIn(t, device)

	device.mu.Lock()
	_ = device.conn.Close()
	device.mu.Unlock()

	<-session.Done()

	if session.HungUp() {
		t.Fatal("a dropped connection counts as hung up")
	}
}

// A device that fetches the stream again gets it on from where the first request stopped:
// no block is lost between the two.
func TestRefetchLosesNothing(t *testing.T) {
	t.Parallel()

	device := newStandIn(t)
	session := dialStandIn(t, device)

	eventually(t, func() bool { return session.streams.Load() == 1 })

	for value := range int16(5) {
		session.Write(block(value), 0)
		time.Sleep(time.Millisecond)
	}

	eventually(t, func() bool { return len(device.fetched()) == 44+5*audio.BlockBytes })

	device.mu.Lock()
	url := device.url
	device.mu.Unlock()

	go device.fetch(url) //nolint:nolintlint // the device again

	eventually(t, func() bool { return session.streams.Load() == 2 })

	for value := range int16(5) {
		session.Write(block(5+value), 0)
		time.Sleep(time.Millisecond)
	}

	eventually(t, func() bool { return len(device.fetched()) == 2*44+10*audio.BlockBytes })

	again := device.fetched()[2*44+5*audio.BlockBytes:]
	if got := int16(binary.LittleEndian.Uint16(again[audio.BlockBytes/2:])); got != 5 {
		t.Fatalf("the second request starts with block %d, want 5", got)
	}
}

// The stream answers the device's address alone, and on its own path alone.
func TestStreamOnlyForTheDevice(t *testing.T) {
	t.Parallel()

	device := newStandIn(t)
	session := dialStandIn(t, device)

	eventually(t, func() bool { return session.streams.Load() == 1 })

	device.mu.Lock()
	url := device.url
	device.mu.Unlock()

	// Another host: 127.0.0.2 is this machine too, under an address that is not the
	// device's.
	other := &http.Client{Transport: &http.Transport{DialContext: (&net.Dialer{
		LocalAddr: &net.TCPAddr{IP: net.IPv4(127, 0, 0, 2)},
	}).DialContext}}

	resp, err := other.Get(url) //nolint:noctx // a test's request
	if err == nil {
		_ = resp.Body.Close()

		t.Fatalf("another address got %s", resp.Status)
	}

	guess := url[:strings.LastIndex(url, "/")] + "/stream.wav"

	resp, err = http.Get(guess) //nolint:noctx // a test's request
	if err != nil {
		t.Fatal(err)
	}

	_, _ = io.Copy(io.Discard, resp.Body)
	_ = resp.Body.Close()

	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("a guessed path got %s", resp.Status)
	}
}

// The device's pings are answered: it drops a sender that does not.
func TestPingsAreAnswered(t *testing.T) {
	t.Parallel()

	device := newStandIn(t)
	dialStandIn(t, device)

	device.say(nsHeartbeat, senderID, map[string]any{"type": "PING"})

	eventually(t, func() bool {
		device.mu.Lock()
		defer device.mu.Unlock()

		return device.pongs == 1
	})
}

// A frame goes as protobuf with every required field, and comes back the same.
func TestFrameRoundTrip(t *testing.T) {
	t.Parallel()

	sent := frame{source: senderID, destination: platformID, namespace: nsReceiver, payload: `{"type":"PING"}`}
	wire := encodeFrame(sent)

	if n := binary.BigEndian.Uint32(wire); int(n) != len(wire)-4 {
		t.Fatalf("length %d of %d", n, len(wire)-4)
	}

	// protocol_version 0, as field 1 varint, comes first.
	if wire[4] != 0x08 || wire[5] != 0 {
		t.Fatalf("starts % x", wire[4:6])
	}

	out, err := readFrame(bytes.NewReader(wire))
	if err != nil || out != sent {
		t.Fatalf("%+v, %v", out, err)
	}

	_, err = readFrame(bytes.NewReader([]byte{0, 2, 0, 0}))
	if !errors.Is(err, ErrAnswer) {
		t.Fatalf("an oversized frame: %v", err)
	}

	_, err = decodeFrame([]byte{0x22, 0x10, 'x'})
	if !errors.Is(err, ErrAnswer) {
		t.Fatalf("a field past the frame: %v", err)
	}
}

// A device paused from a phone or its maker's app is stopped by its owner: the live stream
// never resumes where it was, so the session ends as the device's doing, and the media
// receiver is stopped rather than left paused to hold the device.
func TestPausedByTheOwnerHangsUp(t *testing.T) {
	t.Parallel()

	device := newStandIn(t)
	session := dialStandIn(t, device)

	eventually(t, func() bool { return session.streams.Load() == 1 })

	paused := map[string]any{"type": "MEDIA_STATUS", "requestId": 0, "status": []any{
		map[string]any{"mediaSessionId": 1, "playerState": "PAUSED", "currentTime": 3},
	}}
	device.say(nsMedia, senderID, paused)

	// One status that says paused may be a voice assistant's question; the next one too is
	// the owner's pause.
	select {
	case <-session.Done():
		t.Fatal("one paused status ended the session")
	case <-time.After(100 * time.Millisecond):
	}

	device.say(nsMedia, senderID, paused)

	select {
	case <-session.Done():
	case <-time.After(3 * time.Second):
		t.Fatal("a paused device still counts as playing")
	}

	if !session.HungUp() || !strings.Contains(session.Err().Error(), "PAUSED") {
		t.Fatalf("hung up %v, err %v", session.HungUp(), session.Err())
	}

	eventually(t, func() bool { return device.last("STOP") != nil })

	if stop := device.last("STOP"); stop["sessionId"] != "session-1" {
		t.Fatalf("stopped %v", stop)
	}
}
