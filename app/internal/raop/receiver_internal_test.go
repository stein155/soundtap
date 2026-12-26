// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package raop

import (
	"bufio"
	"context"
	"encoding/binary"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/netip"
	"net/textproto"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"golang.org/x/crypto/chacha20poly1305"

	"github.com/stein155/soundtap/app/internal/bplist"
)

// receiver is a stand-in for an AirPlay speaker: it answers the RTSP dialogue, asks the
// sender for the time before it answers the setup, as the receivers of other makers do
// (a probe that did not answer got no answer to its setup, 2026-12-25), unpacks the audio
// and records what arrives on its control port.
type receiver struct {
	t       *testing.T
	listen  net.Listener
	audio   *net.UDPConn
	control *net.UDPConn
	// refuse maps a method to the status it is answered with instead of 200.
	refuse map[string]int
	// airplay2 makes it an AirPlay 2 receiver: transient pairing, an encrypted control
	// connection, property-list SETUPs and encrypted audio.
	airplay2 bool
	// refuseNTP is the status a first AirPlay 2 SETUP that asks for NTP timing is answered
	// with, as shairport-sync answers it with 501; 0 takes NTP.
	refuseNTP int
	// volume is the receiver's volume the session is opened with.
	volume int

	mu       sync.Mutex
	conn     net.Conn
	requests []string
	bodies   map[string]string
	headers  map[string]textproto.MIMEHeader
	// params and paramHeaders are the SET_PARAMETER bodies and headers, in order.
	params       []string
	paramHeaders []textproto.MIMEHeader
	// senderControl is the sender's control port, from its setup.
	senderControl netip.AddrPort
	packets       []heard
	syncs         [][]byte
	resent        [][]byte
	// What an AirPlay 2 session sets up: both SETUP bodies, the audio key, whether the
	// sender connected to the event port, and whether it closed that and its clock again.
	setups       []map[string]any
	shk          []byte
	events       bool
	eventsClosed bool
	clockClosed  bool
}

// heard is one audio packet as it arrived.
type heard struct {
	marker bool
	seq    uint16
	stamp  uint32
	pcm    []byte
	raw    []byte
}

func newReceiver(t *testing.T) *receiver {
	t.Helper()

	return newStandIn(t, false)
}

func newStandIn(t *testing.T, airplay2 bool) *receiver {
	t.Helper()

	var config net.ListenConfig

	listen, err := config.Listen(t.Context(), "tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}

	speaker := &receiver{
		t: t, listen: listen, audio: udp(t), control: udp(t), refuse: map[string]int{}, airplay2: airplay2,
		bodies: map[string]string{}, headers: map[string]textproto.MIMEHeader{},
	}

	t.Cleanup(func() { _ = listen.Close() })

	go speaker.serve()
	go speaker.hearAudio()
	go speaker.hearControl()

	return speaker
}

func udp(t *testing.T) *net.UDPConn {
	t.Helper()

	conn, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { _ = conn.Close() })

	return conn
}

// dial opens a session with the stand-in.
func (r *receiver) dial(t *testing.T, authSetup bool) (*Sender, error) {
	t.Helper()

	addr := netip.MustParseAddrPort(r.listen.Addr().String())

	sender, err := open(t.Context(), Receiver{Addr: addr, AuthSetup: authSetup, AirPlay2: r.airplay2, Volume: r.volume},
		slog.New(slog.DiscardHandler), r.clock)
	if err == nil {
		t.Cleanup(sender.Close)
	}

	return sender, err
}

// serve answers the requests of the one connection a test makes.
func (r *receiver) serve() {
	conn, err := r.listen.Accept()
	if err != nil {
		return
	}

	r.mu.Lock()
	r.conn = conn
	r.mu.Unlock()

	stream := io.ReadWriter(conn)

	if r.airplay2 {
		keys := controlKeys()

		stream, err = newSecureConn(conn, pairServer(r.t, conn, srpPIN),
			keyNames{salt: keys.salt, write: keys.read, read: keys.write})
		if err != nil {
			r.t.Error(err)

			return
		}
	}

	reader := bufio.NewReader(stream)

	for {
		text := textproto.NewReader(reader)

		line, err := text.ReadLine()
		if err != nil {
			return
		}

		header, _ := text.ReadMIMEHeader()
		size, _ := strconv.Atoi(header.Get("Content-Length"))
		body := make([]byte, size)
		_, _ = io.ReadFull(reader, body)
		method, target, _ := strings.Cut(line, " ")
		target, _, _ = strings.Cut(target, " ")

		r.mu.Lock()
		r.requests = append(r.requests, method)
		r.bodies[method], r.headers[method] = string(body), header

		if method == "SET_PARAMETER" {
			r.params = append(r.params, string(body))
			r.paramHeaders = append(r.paramHeaders, header)
		}
		r.mu.Unlock()

		extra, out := "", ""

		status := r.refuse[method]
		if status == 0 {
			status = statusOK
		}

		switch {
		case method == "SETUP" && status == statusOK && r.airplay2:
			status, out = r.setUp2(body)
		case method == "SETUP" && status == statusOK:
			extra = r.setUp(header.Get("Transport"))
		case method == "POST" && target == "/auth-setup":
			out = "body"
		default:
		}

		if out != "" {
			extra += "Content-Length: " + strconv.Itoa(len(out)) + "\r\n"
		}

		_, _ = fmt.Fprintf(stream, "RTSP/1.0 %d X\r\nCSeq: %s\r\n%s\r\n%s", status, header.Get("Cseq"), extra, out)
	}
}

// setUp asks the sender's timing port for the time and only then gives its own ports.
func (r *receiver) setUp(transport string) string {
	timingPort, _ := port(transport, "timing_port")
	controlPort, _ := port(transport, "control_port")

	r.mu.Lock()
	r.senderControl = netip.AddrPortFrom(netip.MustParseAddr("127.0.0.1"), controlPort)
	r.mu.Unlock()

	r.askTime(timingPort)

	return fmt.Sprintf("Session: 7;timeout=60\r\nTransport: RTP/AVP/UDP;unicast;mode=record;server_port=%d;"+
		"control_port=%d;timing_port=0\r\n", localPort(r.audio), localPort(r.control))
}

// askTime asks the sender's timing port for the time, and fails the test without an answer.
func (r *receiver) askTime(timingPort uint16) {
	loopback := netip.MustParseAddr("127.0.0.1")
	ask := make([]byte, timingBytes)
	ask[0], ask[1], ask[3] = rtpVersion, typeTimingAsk|rtpMarker, timingSeq
	binary.BigEndian.PutUint64(ask[timingSend:], 0x0102030405060708)

	timing := udp(r.t)
	_, _ = timing.WriteToUDPAddrPort(ask, netip.AddrPortFrom(loopback, timingPort))
	_ = timing.SetReadDeadline(time.Now().Add(2 * time.Second))

	got := make([]byte, 64)

	n, _, err := timing.ReadFromUDPAddrPort(got)
	if err != nil || n != timingBytes || got[1] != typeTiming|rtpMarker ||
		binary.BigEndian.Uint64(got[timingOrigin:]) != 0x0102030405060708 ||
		binary.BigEndian.Uint64(got[timingSend:]) == 0 {
		r.t.Errorf("timing answer inside setup: %d bytes % x, err %v", n, got[:max(n, 0)], err)
	}
}

// setUp2 answers an AirPlay 2 SETUP: the first sets up the session, asks the sender's timing
// port for the time if it is to be NTP and gives an event port, the second the audio stream,
// whose key and the sender's control port it keeps.
func (r *receiver) setUp2(body []byte) (int, string) {
	decoded, err := bplist.Decode(body)
	setup, isDict := decoded.(map[string]any)

	if err != nil || !isDict {
		r.t.Errorf("SETUP body: %v", err)

		return statusOK, ""
	}

	streams, isStream := setup["streams"].([]any)
	timingPort, _ := setup["timingPort"].(int64)

	r.mu.Lock()
	r.setups = append(r.setups, setup)
	r.mu.Unlock()

	if !isStream && setup["timingProtocol"] == "NTP" {
		if r.refuseNTP != 0 {
			return r.refuseNTP, ""
		}

		r.askTime(uint16(timingPort))
	}

	r.mu.Lock()
	defer r.mu.Unlock()

	if !isStream {
		var config net.ListenConfig

		events, err := config.Listen(r.t.Context(), "tcp4", "127.0.0.1:0")
		if err != nil {
			r.t.Error(err)

			return statusOK, ""
		}

		r.t.Cleanup(func() { _ = events.Close() })

		go func() {
			conn, err := events.Accept()
			if err == nil {
				r.mu.Lock()
				r.events = true
				r.mu.Unlock()

				_, _ = io.Copy(io.Discard, conn)

				r.mu.Lock()
				r.eventsClosed = true
				r.mu.Unlock()
			}
		}()

		eventPort := netip.MustParseAddrPort(events.Addr().String()).Port()

		return statusOK, mustPlist(r.t, map[string]any{"eventPort": int(eventPort), "timingPort": 0})
	}

	stream, _ := streams[0].(map[string]any)
	r.shk, _ = stream["shk"].([]byte)
	controlPort, _ := stream["controlPort"].(int64)
	r.senderControl = netip.AddrPortFrom(netip.MustParseAddr("127.0.0.1"), uint16(controlPort))

	return statusOK, mustPlist(r.t, map[string]any{"streams": []any{map[string]any{
		"type": 96, "dataPort": int(localPort(r.audio)), "controlPort": int(localPort(r.control)),
	}}})
}

func mustPlist(t *testing.T, value any) string {
	t.Helper()

	data, err := bplist.Encode(value)
	if err != nil {
		t.Fatal(err)
	}

	return string(data)
}

// clock stands in for PTP, which the tests cannot send without CAP_NET_RAW, and records
// that the session closes it.
func (r *receiver) clock(netip.Addr, netip.Addr, uint64, time.Time) (io.Closer, error) {
	return closer(func() error {
		r.mu.Lock()
		r.clockClosed = true
		r.mu.Unlock()

		return nil
	}), nil
}

// closer is a Close that runs a function.
type closer func() error

func (c closer) Close() error { return c() }

// open decrypts an AirPlay 2 audio packet in place and returns it as a classic one.
func (r *receiver) open(pkt []byte) ([]byte, bool) {
	r.mu.Lock()
	key := r.shk
	r.mu.Unlock()

	aead, err := chacha20poly1305.New(key)
	if err != nil || len(pkt) != sealedBytes {
		return nil, false
	}

	nonce := append(make([]byte, 4), pkt[len(pkt)-8:]...)

	text, err := aead.Open(nil, nonce, pkt[rtpHeader:len(pkt)-8], pkt[4:rtpHeader])
	if err != nil {
		return nil, false
	}

	return append(append([]byte(nil), pkt[:rtpHeader]...), text...), true
}

// hearAudio unpacks every audio packet.
func (r *receiver) hearAudio() {
	buf := make([]byte, 2048)

	for {
		size, err := r.audio.Read(buf)
		if err != nil {
			return
		}

		raw, plain := append([]byte(nil), buf[:size]...), buf[:size]

		if r.airplay2 {
			var opened bool

			plain, opened = r.open(raw)
			if !opened {
				r.t.Errorf("an audio packet of %d bytes that does not decrypt", size)

				continue
			}
		}

		if len(plain) != packetBytes || plain[0] != rtpVersion || plain[1]&typeMask != typeAudio {
			r.t.Errorf("audio packet of %d bytes: % x", size, plain[:min(len(plain), 12)])

			continue
		}

		r.mu.Lock()
		r.packets = append(r.packets, heard{
			marker: plain[1]&rtpMarker != 0, seq: binary.BigEndian.Uint16(plain[2:]),
			stamp: binary.BigEndian.Uint32(plain[4:]), pcm: unpackALAC(plain[rtpHeader:]), raw: raw,
		})
		r.mu.Unlock()
	}
}

// hearControl records the sync packets and the packets sent again.
func (r *receiver) hearControl() {
	buf := make([]byte, 2048)

	for {
		size, err := r.control.Read(buf)
		if err != nil {
			return
		}

		pkt := append([]byte(nil), buf[:size]...)

		r.mu.Lock()

		switch buf[1] & typeMask {
		case typeSync, typeSyncPTP:
			r.syncs = append(r.syncs, pkt)
		case typeResent:
			r.resent = append(r.resent, pkt)
		default:
			r.t.Errorf("control packet: % x", pkt)
		}

		r.mu.Unlock()
	}
}

// ask asks the sender to send count packets from seq again.
func (r *receiver) ask(seq, count uint16) {
	pkt := []byte{rtpVersion, typeResend | rtpMarker, 0, 1, 0, 0, 0, 0}
	binary.BigEndian.PutUint16(pkt[4:], seq)
	binary.BigEndian.PutUint16(pkt[6:], count)

	r.mu.Lock()
	defer r.mu.Unlock()

	_, _ = r.control.WriteToUDPAddrPort(pkt, r.senderControl)
}

// wait waits until seen is true of the receiver, or fails the test.
func (r *receiver) wait(what string, seen func() bool) {
	r.t.Helper()

	ctx, cancel := context.WithTimeout(r.t.Context(), 5*time.Second)
	defer cancel()

	for {
		r.mu.Lock()
		ok := seen()
		r.mu.Unlock()

		if ok {
			return
		}

		select {
		case <-ctx.Done():
			r.t.Fatalf("never saw %s", what)
		case <-time.After(5 * time.Millisecond):
		}
	}
}

// unpackALAC is packALAC backwards, by reading the frame bit by bit: an independent check.
func unpackALAC(frame []byte) []byte {
	bit := func(i int) byte { return frame[i/8] >> (7 - i%8) & 1 }
	bits := func(from, n int) uint32 {
		var v uint32
		for i := range n {
			v = v<<1 | uint32(bit(from+i))
		}

		return v
	}
	// 3 bits element (1: a stereo pair), 4 bits instance, 12 unused, 1 no size, 2 no
	// shift, 1 not compressed.
	if bits(0, 3) != 1 || bits(3, 16) != 0 || bits(19, 4) != 1 {
		return nil
	}

	pcm := make([]byte, packetPCM)
	for i := range packetPCM / 2 {
		binary.LittleEndian.PutUint16(pcm[2*i:], uint16(bits(23+16*i, 16)))
	}

	if bits(23+16*packetPCM/2, 3) != 7 { // the end tag
		return nil
	}

	return pcm
}
