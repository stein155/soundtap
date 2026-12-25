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

	mu       sync.Mutex
	conn     net.Conn
	requests []string
	bodies   map[string]string
	headers  map[string]textproto.MIMEHeader
	// senderControl is the sender's control port, from its setup.
	senderControl netip.AddrPort
	packets       []heard
	syncs         [][]byte
	resent        [][]byte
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

	var config net.ListenConfig

	listen, err := config.Listen(t.Context(), "tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}

	speaker := &receiver{
		t: t, listen: listen, audio: udp(t), control: udp(t), refuse: map[string]int{},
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

	sender, err := Dial(t.Context(), Receiver{Addr: addr, AuthSetup: authSetup}, slog.New(slog.DiscardHandler))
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

	reader := bufio.NewReader(conn)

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
		r.mu.Unlock()

		extra := ""

		status := r.refuse[method]
		if status == 0 {
			status = statusOK
		}

		if method == "SETUP" && status == statusOK {
			extra = r.setUp(header.Get("Transport"))
		}

		if method == "POST" && target == "/auth-setup" {
			extra += "Content-Length: 4\r\n"
		}

		answer := fmt.Sprintf("RTSP/1.0 %d X\r\nCSeq: %s\r\n%s\r\n", status, header.Get("Cseq"), extra)
		if strings.Contains(extra, "Content-Length") {
			answer += "body"
		}

		_, _ = conn.Write([]byte(answer))
	}
}

// setUp asks the sender's timing port for the time and only then gives its own ports.
func (r *receiver) setUp(transport string) string {
	timingPort, _ := port(transport, "timing_port")
	controlPort, _ := port(transport, "control_port")
	loopback := netip.MustParseAddr("127.0.0.1")

	r.mu.Lock()
	r.senderControl = netip.AddrPortFrom(loopback, controlPort)
	r.mu.Unlock()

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

	return fmt.Sprintf("Session: 7;timeout=60\r\nTransport: RTP/AVP/UDP;unicast;mode=record;server_port=%d;"+
		"control_port=%d;timing_port=0\r\n", localPort(r.audio), localPort(r.control))
}

// hearAudio unpacks every audio packet.
func (r *receiver) hearAudio() {
	buf := make([]byte, 2048)

	for {
		size, err := r.audio.Read(buf)
		if err != nil {
			return
		}

		if size != packetBytes || buf[0] != rtpVersion || buf[1]&typeMask != typeAudio {
			r.t.Errorf("audio packet of %d bytes: % x", size, buf[:min(size, 12)])

			continue
		}

		r.mu.Lock()
		r.packets = append(r.packets, heard{
			marker: buf[1]&rtpMarker != 0, seq: binary.BigEndian.Uint16(buf[2:]),
			stamp: binary.BigEndian.Uint32(buf[4:]), pcm: unpackALAC(buf[rtpHeader:size]),
			raw: append([]byte(nil), buf[:size]...),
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
		case typeSync:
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
