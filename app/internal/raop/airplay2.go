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
	"maps"
	"net"
	"net/netip"
	"slices"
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
	// eventBuffer is how much of the event connection is read at once.
	eventBuffer = 1024
	// latencyNTP is how long before it sounds an AirPlay 2 receiver timed by NTP is given a
	// frame, as the open senders give it (66150 frames): one that renders nothing from a
	// sender with 0.98 s to spare played from one with this (2026-12-26).
	latencyNTP = 1500 * time.Millisecond
	// progressEnd is where the progress the open senders give before RECORD ends, in frames
	// after the first packet: 12 hours, as a stream has no end.
	progressEnd = 12 * 60 * 60 * SampleRate
	// agent2 and pairAgent are the User-Agent lines of an AirPlay 2 session and of its
	// pair-setup: those of the open senders, which such a receiver plays from.
	agent2    = "User-Agent: AirPlay/550.10\r\n"
	pairAgent = "User-Agent: AirPlay/320.20\r\n"
)

// senderFields are what the open senders say of themselves in an AirPlay 2 session timed by
// NTP, besides their name and model.
//
//nolint:gochecknoglobals // a constant table
var senderFields = map[string]any{
	"osBuildVersion": "20F66", "osName": "iPhone OS", "osVersion": "16.5", "senderSupportsRelay": false,
	"sourceVersion": "690.7.1", "statsCollectionEnabled": false,
}

// clockFunc starts the PTP clock a receiver follows; the tests replace it, as they may not
// open a raw socket.
type clockFunc func(local, peer netip.Addr, id uint64, epoch time.Time) (io.Closer, error)

// handshake2 is the AirPlay 2 dialogue up to a receiver that waits for audio, on a control
// connection that pair-setup has encrypted. volume is the receiver's, as SetVolume takes it.
func (s *Sender) handshake2(ctx context.Context, volume int, clock clockFunc) error {
	var ids struct {
		Clock          uint64
		Session, Group [16]byte
		Device         [6]byte
	}

	_ = binary.Read(rand.Reader, binary.BigEndian, &ids)

	device, local := deviceID(ids.Device), s.local.String()

	// The fields the open senders give, with this sender's own name and model, and no group:
	// a receiver with Apple's own PTP renders nothing from a session set up otherwise
	// (2026-12-26).
	session := map[string]any{
		"deviceID": device, "macAddress": device, "sessionUUID": uuid(ids.Session),
		"groupContainsGroupLeader": false, "isMultiSelectAirPlay": true, "name": "SoundTap", "model": "SoundTap1,1",
		"timingProtocol": "NTP", "timingPort": int(localPort(s.timing)),
	}
	maps.Copy(session, senderFields)

	// NTP first, as the open senders ask. One that refuses NTP, as shairport-sync does with
	// 501, is asked again for PTP on the same connection, with the fields as before.
	got, err := s.setupPlist(ctx, session)
	ptp := errors.Is(err, errStatus)

	if ptp {
		s.log.Info("raop receiver refused NTP timing; asking for PTP", "err", err)

		for key := range senderFields {
			delete(session, key)
		}

		delete(session, "timingPort")
		session["groupUUID"] = uuid(ids.Group)
		session["timingProtocol"] = "PTP"
		session["timingPeerInfo"] = map[string]any{"Addresses": []any{local}, "ID": local}
		got, err = s.setupPlist(ctx, session)
	}

	if err != nil {
		return err
	}

	s.log.Info("raop receiver set the session up", "timing", session["timingProtocol"], "answer", describe(got))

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
	}

	err = s.setupStream(ctx)
	if err != nil {
		return err
	}

	if !ptp {
		s.ntpStart()

		err = s.beforeRecord(ctx, volume)
		if err != nil {
			return err
		}
	}

	record, err := s.ctl.call(ctx, "RECORD", s.url, "", nil)
	s.log.Info("raop receiver answered RECORD", "status", record.status,
		"audioLatency", record.header.Get("Audio-Latency"))

	if err != nil || ptp {
		return err
	}

	return s.afterRecord(ctx)
}

// ntpStart readies a session timed by NTP as the open senders start one: the latency is
// latencyNTP, the first packet's timestamp is that many frames, so the frame named as
// sounding first is 0, and a receiver that names no session is named session 0.
func (s *Sender) ntpStart() {
	s.mu.Lock()
	s.latency, s.stamp = latencyNTP, uint32(frames(latencyNTP)) //nolint:gosec // G115: 66150
	s.mu.Unlock()

	s.ctl.mu.Lock()
	if s.ctl.session == "" {
		s.sessionZero = "Session: 0\r\n"
	}
	s.ctl.mu.Unlock()
}

// beforeRecord is what the open senders give a receiver timed by NTP before RECORD, in their
// order: the volume, a sync that has the first packet sound the latency from now, which the
// first Write sets right, the progress and an empty item of metadata, both naming the first
// packet. A receiver that answers one of the parameters with an error plays without it.
func (s *Sender) beforeRecord(ctx context.Context, volume int) error {
	err := s.SetVolume(ctx, volume)
	if s.refusedBeforeRecord(err) {
		return err
	}

	s.mu.Lock()
	pkt := packSync(syncFirst, s.stamp-uint32(frames(s.latency)), //nolint:gosec // G115: 66150
		ntp(s.epoch.Add(s.now().Sub(s.epoch))), s.stamp)
	s.announced = true
	_, _ = s.control.WriteToUDPAddrPort(pkt[:], s.controlTo)
	s.mu.Unlock()

	for _, param := range []struct{ header, body string }{
		{"Content-Type: text/parameters\r\n", fmt.Sprintf("progress: %d/%d/%d", s.stamp, s.stamp, s.stamp+progressEnd)},
		{fmt.Sprintf("Content-Type: application/x-dmap-tagged\r\n%sRTP-Info: seq=%d;rtptime=%d\r\n",
			s.sessionZero, s.seq, s.stamp), "mlit\x00\x00\x00\x00"},
	} {
		_, err = s.ctl.call(ctx, "SET_PARAMETER", s.url, param.header, []byte(param.body))
		if s.refusedBeforeRecord(err) {
			return err
		}
	}

	return nil
}

// refusedBeforeRecord reports whether err, the answer to a parameter before RECORD, ends the
// session: an error status does not, and is logged.
func (s *Sender) refusedBeforeRecord(err error) bool {
	if errors.Is(err, errStatus) {
		s.log.Info("raop receiver refused a parameter before RECORD", "err", err)

		return false
	}

	return err != nil
}

// afterRecord is what the open senders give a receiver timed by NTP after RECORD: a first
// feedback and a FLUSH that names the first packet. A receiver that answers the FLUSH with
// an error plays without it.
func (s *Sender) afterRecord(ctx context.Context) error {
	_, err := s.ctl.call(ctx, "POST", "/feedback", "", nil)
	if err != nil {
		return err
	}

	_, err = s.ctl.call(ctx, "FLUSH", s.url, fmt.Sprintf("Range: npt=0-\r\n%sRTP-Info: seq=%d;rtptime=%d\r\n",
		s.sessionZero, s.seq, s.stamp), nil)
	if errors.Is(err, errStatus) {
		s.log.Info("raop receiver refused the flush", "err", err)

		return nil
	}

	return err
}

// setupStream sets the realtime audio stream up and learns the receiver's audio and control
// ports. The stream is named by the session's id in its URL, as the open senders name it.
func (s *Sender) setupStream(ctx context.Context) error {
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
		"streamConnectionID": uint64(s.source),
	}}})
	if err != nil {
		return err
	}

	streams, _ := got["streams"].([]any)

	var stream map[string]any
	if len(streams) > 0 {
		stream, _ = streams[0].(map[string]any)
	}

	s.log.Info("raop receiver set the stream up", "answer", describe(stream))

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

	safego.Go("raop events", func() {
		buf := make([]byte, eventBuffer)

		for {
			n, err := conn.Read(buf)
			if n > 0 && s.eventBytes.Add(int64(n)) == int64(n) {
				s.log.Info("raop receiver wrote on the event connection", "bytes", n)
			}

			if err != nil {
				return
			}
		}
	})
}

// deviceID formats random bytes as the address of a single device, not of a group: locally
// administered and unicast.
func deviceID(random [6]byte) string {
	const group, local = 0x01, 0x02

	random[0] = random[0]&^group | local

	return fmt.Sprintf("%02X:%02X:%02X:%02X:%02X:%02X", random[0], random[1], random[2], random[3], random[4],
		random[5])
}

// describe is a property list answer for the log: its keys in order, with the value of each
// that is a number, a string or a flag.
func describe(answer map[string]any) string {
	keys := slices.Sorted(maps.Keys(answer))
	parts := make([]string, 0, len(keys))

	for _, key := range keys {
		switch value := answer[key].(type) {
		case int64, string, bool:
			parts = append(parts, fmt.Sprintf("%s=%v", key, value))
		default:
			parts = append(parts, key)
		}
	}

	return strings.Join(parts, " ")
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
