// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package raop

import (
	"context"
	"crypto/rand"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"net/netip"
	"strings"
	"time"

	"golang.org/x/crypto/chacha20poly1305"

	"github.com/stein155/soundtap/app/internal/bplist"
	"github.com/stein155/soundtap/app/internal/safego"
)

// An AirPlay 2 receiver, one that announces transient pairing and PTP in its features, takes
// the same audio as a classic one but by another dialogue (ADR 0159): after pair-setup every
// request goes encrypted; a first SETUP sets the session up with its clock, a second the
// realtime audio stream with the key its packets are encrypted with. The clock is NTP, as for
// a classic receiver: the receiver asks this sender's timing port and the sync packets give
// NTP times. A receiver that refuses NTP follows a PTP clock this sender is master of
// instead, and the sync packets give times on that clock.
const (
	plistHeader = "Content-Type: application/x-apple-binary-plist\r\n"
	// The realtime stream: type 96, ALAC (compression type 2, audio format 0x40000: ALAC at
	// 44100 Hz, 16 bits, stereo), and the latency bounds a sender offers, in frames.
	streamRealtime = 96
	streamALAC     = 2
	formatALAC     = 0x40000
	latencyMin     = SampleRate / 4
	latencyMax     = 2 * SampleRate
	shkBytes       = chacha20poly1305.KeySize
	// feedbackEvery is how often an AirPlay 2 session says it is still there.
	feedbackEvery = 2 * time.Second
	// latencyNTP is how long before it sounds an AirPlay 2 receiver timed by NTP is given a
	// frame, as the open senders give it (66150 frames): one that renders nothing from a
	// sender with 0.98 s to spare played from one with this (2026-12-26).
	latencyNTP = 1500 * time.Millisecond
)

// clockFunc starts the PTP clock a receiver follows; the tests replace it, as they may not
// open a raw socket.
type clockFunc func(local, peer netip.Addr, id uint64, epoch time.Time) (io.Closer, error)

// handshake2 is the AirPlay 2 dialogue up to a receiver that waits for audio, on a control
// connection that pair-setup has encrypted.
func (s *Sender) handshake2(ctx context.Context, clock clockFunc) error {
	var ids struct {
		Clock, Connection uint64
		Session, Group    [16]byte
		Device            [6]byte
	}

	_ = binary.Read(rand.Reader, binary.BigEndian, &ids)

	device := fmt.Sprintf("%02X:%02X:%02X:%02X:%02X:%02X", ids.Device[0], ids.Device[1], ids.Device[2],
		ids.Device[3], ids.Device[4], ids.Device[5])
	local := s.local.String()

	session := map[string]any{
		"deviceID": device, "macAddress": device, "sessionUUID": uuid(ids.Session), "groupUUID": uuid(ids.Group),
		"groupContainsGroupLeader": false, "isMultiSelectAirPlay": true, "name": "SoundTap", "model": "SoundTap1,1",
		"timingProtocol": "NTP", "timingPort": int(localPort(s.timing)),
	}

	// NTP first, as the open senders ask: a receiver with Apple's own PTP renders nothing
	// from a sender that is master of the clock (2026-12-26). One that refuses NTP, as
	// shairport-sync does with 501, is asked again for PTP on the same connection.
	got, err := s.setupPlist(ctx, session)
	ptp := errors.Is(err, errStatus)

	if ptp {
		s.log.Info("raop receiver refused NTP timing; asking for PTP", "err", err)

		delete(session, "timingPort")
		session["timingProtocol"] = "PTP"
		session["timingPeerInfo"] = map[string]any{"Addresses": []any{local}, "ID": local}
		got, err = s.setupPlist(ctx, session)
	}

	if err != nil {
		return err
	}

	if port, ok := got["eventPort"].(int64); ok && port > 0 && port <= 0xffff {
		s.openEvents(ctx, uint16(port))
	}

	if ptp {
		localAddr, _ := netip.AddrFromSlice(s.local.To4())

		s.clockID = ids.Clock | 1 // never 0, which is no clock

		s.clock, err = clock(localAddr, s.peer, s.clockID, s.epoch)
		if err != nil {
			return err
		}
	} else {
		s.latency = latencyNTP
	}

	err = s.setupStream(ctx, ids.Connection>>1)
	if err != nil {
		return err
	}

	_, err = s.ctl.call(ctx, "RECORD", s.url, "", nil)
	if err != nil || ptp {
		return err
	}

	// Under NTP, as the open senders do: a FLUSH that names the first packet. A receiver
	// that answers it with an error plays without it.
	_, err = s.ctl.call(ctx, "FLUSH", s.url, fmt.Sprintf("Range: npt=0-\r\nRTP-Info: seq=%d;rtptime=%d\r\n",
		s.seq, s.stamp), nil)
	if errors.Is(err, errStatus) {
		s.log.Info("raop receiver refused the flush", "err", err)

		return nil
	}

	return err
}

// setupStream sets the realtime audio stream up and learns the receiver's audio and control
// ports.
func (s *Sender) setupStream(ctx context.Context, connection uint64) error {
	shk := make([]byte, shkBytes)
	_, _ = rand.Read(shk)

	key, err := chacha20poly1305.New(shk)
	if err != nil {
		return fmt.Errorf("audio key: %w", err)
	}

	got, err := s.setupPlist(ctx, map[string]any{"streams": []any{map[string]any{
		"type": streamRealtime, "ct": streamALAC, "audioFormat": formatALAC, "audioMode": "default",
		"controlPort": int(localPort(s.control)), "latencyMin": latencyMin, "latencyMax": latencyMax,
		"shk": shk, "spf": packetFrames, "sr": SampleRate, "isMedia": true, "supportsDynamicStreamID": false,
		"streamConnectionID": connection,
	}}})
	if err != nil {
		return err
	}

	streams, _ := got["streams"].([]any)

	var stream map[string]any
	if len(streams) > 0 {
		stream, _ = streams[0].(map[string]any)
	}

	audioPort, hasAudio := stream["dataPort"].(int64)
	controlPort, hasControl := stream["controlPort"].(int64)

	if !hasAudio || !hasControl || audioPort <= 0 || audioPort > 0xffff || controlPort <= 0 || controlPort > 0xffff {
		return fmt.Errorf("%w: stream setup without ports (%d keys)", ErrAnswer, len(stream))
	}

	audio, err := net.DialUDP("udp4", &net.UDPAddr{IP: s.local},
		net.UDPAddrFromAddrPort(netip.AddrPortFrom(s.peer, uint16(audioPort))))
	if err != nil {
		return fmt.Errorf("audio port: %w", err)
	}

	s.mu.Lock()
	s.audio, s.key = audio, key
	s.controlTo = netip.AddrPortFrom(s.peer, uint16(controlPort))
	s.mu.Unlock()

	return nil
}

// setupPlist sends a SETUP with a property list and returns the one it is answered with.
func (s *Sender) setupPlist(ctx context.Context, body map[string]any) (map[string]any, error) {
	data, err := bplist.Encode(body)
	if err != nil {
		return nil, fmt.Errorf("SETUP: %w", err)
	}

	got, err := s.ctl.call(ctx, "SETUP", s.url, plistHeader, data)
	if err != nil {
		return nil, err
	}

	s.ctl.mu.Lock()
	if s.ctl.session == "" {
		s.ctl.session, _, _ = strings.Cut(got.header.Get("Session"), ";")
	}
	s.ctl.mu.Unlock()

	answer, err := bplist.Decode(got.body)
	dict, isDict := answer.(map[string]any)

	if err != nil || !isDict {
		return nil, fmt.Errorf("%w: SETUP answer: %w", ErrAnswer, err)
	}

	return dict, nil
}

// openEvents connects to the receiver's event port, which it may expect a sender to hold,
// and throws away what comes on it. A receiver that does not take the connection is no
// reason to give up the session.
func (s *Sender) openEvents(ctx context.Context, port uint16) {
	dialer := net.Dialer{Timeout: callTimeout}

	conn, err := dialer.DialContext(ctx, "tcp4", netip.AddrPortFrom(s.peer, port).String())
	if err != nil {
		s.log.Info("raop event port", "err", err)

		return
	}

	s.events = conn

	safego.Go("raop events", func() { _, _ = io.Copy(io.Discard, conn) })
}

// seal encrypts the audio packet in pkt in place, with the RTP timestamp and source as its
// additional data, and appends the nonce's last 8 bytes. It returns the packet's size.
func (s *Sender) seal(pkt []byte) int {
	iv := nonce(s.sealed)
	s.sealed++

	sealed := s.key.Seal(pkt[rtpHeader:rtpHeader], iv, pkt[rtpHeader:packetBytes], pkt[4:rtpHeader])
	copy(pkt[rtpHeader+len(sealed):], iv[nonceCounter:])

	return sealedBytes
}

// uuid formats 16 random bytes as a version 4 UUID.
func uuid(random [16]byte) string {
	const (
		versionAt, versionMask, version4 = 6, 0x0f, 0x40
		variantAt, variantMask, variant  = 8, 0x3f, 0x80
	)

	random[versionAt] = random[versionAt]&versionMask | version4
	random[variantAt] = random[variantAt]&variantMask | variant

	return fmt.Sprintf("%X-%X-%X-%X-%X", random[0:4], random[4:6], random[6:8], random[8:10], random[10:16])
}
