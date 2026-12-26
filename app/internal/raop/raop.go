// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

// Package raop sends audio to an AirPlay speaker of another maker with the classic protocol
// (RAOP, "AirPlay 1"), so it can play along with a group (ADR 0152), or to one that only takes
// AirPlay 2 with that protocol's realtime audio (ADR 0159, airplay2.go).
//
// A session is an RTSP connection (announce, setup, record, the volume, teardown) and three
// UDP ports: audio as RTP packets of 352 frames, a timing port that answers the receiver's
// clock questions, and a control port that tells it once a second which frame sounds when
// and sends lost packets again. The audio goes as ALAC frames that are not compressed, with
// no encryption: what a receiver that announces encryption type 0 or 4 takes. A receiver
// that wants a password or pairing is refused with ErrRefused. Nothing here listens for
// anybody but the receiver: the UDP ports drop every packet from another address.
package raop

import (
	"context"
	"crypto/cipher"
	"crypto/rand"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/netip"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/stein155/soundtap/app/internal/safego"
)

// Latency is how long after it is sent the receiver is asked to play a frame. It has that
// long to ask for a lost packet, and the caller has to hand the audio over that much before
// it should sound (Write's lead).
const Latency = 750 * time.Millisecond

// userAgent is the header line every request of a classic session carries first; an
// AirPlay 2 session names itself as the open senders do (agent2).
const userAgent = "User-Agent: SoundTap/1.0\r\n"

const (
	// historySize is how many packets are kept to send again: a second of audio.
	historySize = 128
	// syncEvery is how often the receiver is told which frame sounds when.
	syncEvery = time.Second
	// keepAliveEvery is how often an idle control connection is used, so that a receiver
	// that went away without a word is noticed.
	keepAliveEvery = 25 * time.Second
	// clockSmoothing is the share of a sync's clock error that is taken at once. A single
	// read of the clock is off by the scheduling of that moment, some ms, and a receiver
	// follows every sync packet; the DAC's crystal drifts by far less in a second.
	clockSmoothing = 8
	// maxClockError is past what the caller did not just run late but stalled: the next
	// sync starts from the clock again.
	maxClockError = 100 * time.Millisecond
	// maxSendErrors audio packets in a row that the network refused end the session: the
	// receiver closed its port.
	maxSendErrors = 100
	// The receiver's volume, in dB: quietest, and the value that mutes.
	volumeFloor = -30.0
	volumeMute  = -144.0
	percentMax  = 100
)

// Receiver is where a session goes.
type Receiver struct {
	// Addr is the receiver's RTSP port, as its _raop._tcp announcement gives it.
	Addr netip.AddrPort
	// AuthSetup is set for a receiver that announces encryption type 4: it wants a key
	// exchange before the announce, whose result this sender has no use for.
	AuthSetup bool
	// AirPlay2 is set for a receiver that takes transient pairing and PTP: the session goes
	// by the AirPlay 2 dialogue (airplay2.go).
	AirPlay2 bool
	// Volume is the receiver's volume as SetVolume takes it, 0 to 100, 0 mutes: an AirPlay 2
	// receiver timed by NTP is given it before RECORD, as the open senders do.
	Volume int
}

// Sender is one session with a receiver. Dial makes one; Close ends it.
type Sender struct {
	log *slog.Logger
	ctl *rtsp
	url string
	// local and peer are the two ends of the control connection.
	local net.IP
	peer  netip.Addr
	// epoch is where the session's clock starts: NTP times are counted from it on the
	// monotonic clock, so setting the speaker's clock does not move them.
	epoch time.Time
	// now is the clock sync reads; a test replaces it.
	now     func() time.Time
	source  uint32
	timing  *net.UDPConn
	control *net.UDPConn
	// audio and controlTo are set by setup, before the first Write.
	audio     *net.UDPConn
	controlTo netip.AddrPort
	closing   sync.Once
	// What an AirPlay 2 session has besides (ADR 0159): the PTP clock's id and the clock, only
	// when it is timed by PTP, the event connection, and the key the audio is encrypted with;
	// all nil in a classic session.
	clockID uint64
	clock   io.Closer
	// latency is how long before it sounds the receiver is given a frame: Latency, or
	// latencyNTP for an AirPlay 2 receiver timed by NTP.
	latency time.Duration
	events  net.Conn
	key     cipher.AEAD
	// sessionZero is "Session: 0" for the requests the open senders name session 0 in, when
	// an AirPlay 2 receiver timed by NTP named no session of its own; empty otherwise.
	sessionZero string
	// What the receiver did in the session, logged when it ends: the times it asked the
	// time and for packets again, and the bytes it sent on the event connection.
	timeAsks, resendAsks, eventBytes atomic.Int64

	mu sync.Mutex
	// seq and stamp are those of the next audio packet.
	seq   uint16
	stamp uint32
	first bool
	// announced is set once the receiver was told before RECORD which frame sounds when:
	// the first sync of the audio is then no longer the stream's first.
	announced bool
	// taken counts the frames Write was given; synced is its value at the last sync, and
	// anchor the smoothed time of that moment.
	taken  int64
	synced int64
	anchor time.Time
	// pending holds the frames that do not fill a packet yet.
	pending [packetPCM]byte
	fill    int
	history [historySize]sent
	// resends is how many packets may still be sent again: one per packet sent, so nobody
	// gets more out of the control port than went out of the audio port.
	resends    int
	sendErrors int
	// sealed counts the packets encrypted: the next one's nonce.
	sealed uint64
}

// sent is one audio packet that can be sent again, as it went out.
type sent struct {
	used bool
	seq  uint16
	size int
	data [sealedBytes]byte
}

// Dial opens a session with to: it is ready for Write, at the volume the receiver has.
func Dial(ctx context.Context, receiver Receiver, log *slog.Logger) (*Sender, error) {
	return open(ctx, receiver, log, startPTP)
}

func open(ctx context.Context, receiver Receiver, log *slog.Logger, clock clockFunc) (*Sender, error) {
	dialer := net.Dialer{Timeout: callTimeout}

	conn, err := dialer.DialContext(ctx, "tcp4", receiver.Addr.String())
	if err != nil {
		return nil, fmt.Errorf("connect: %w", err)
	}

	control, agent := conn, userAgent

	if receiver.AirPlay2 {
		control, err = secure(ctx, conn)
		if err != nil {
			_ = conn.Close()

			return nil, err
		}

		agent = agent2
	}

	sender, err := newSender(control, receiver.Addr.Addr(), agent, log)
	if err != nil {
		_ = conn.Close()

		return nil, err
	}

	if receiver.AirPlay2 {
		sender.ctl.seq = pairSteps // pair-setup's requests went first
		err = sender.handshake2(ctx, receiver.Volume, clock)
	} else {
		err = sender.handshake(ctx, receiver)
	}

	if err != nil {
		sender.closing.Do(sender.release)

		return nil, err
	}

	safego.Go("raop keep-alive", sender.keepAlive)

	return sender, nil
}

// secure runs pair-setup on conn and returns it encrypted with the key it gave.
func secure(ctx context.Context, conn net.Conn) (net.Conn, error) {
	secret, err := pairSetup(ctx, conn, pairAgent)
	if err != nil {
		return nil, err
	}

	return newSecureConn(conn, secret, controlKeys())
}

// newSender opens the UDP ports next to conn and starts answering on them: a receiver may
// ask for the time before it answers the setup. agent is the User-Agent line the requests
// carry.
func newSender(conn net.Conn, peer netip.Addr, agent string, log *slog.Logger) (*Sender, error) {
	local, _ := conn.LocalAddr().(*net.TCPAddr)
	if local == nil {
		return nil, fmt.Errorf("%w: no local address", ErrClosed)
	}

	var ids [16]byte

	_, _ = rand.Read(ids[:])

	bind := &net.UDPAddr{IP: local.IP}

	timing, err := net.ListenUDP("udp4", bind)
	if err != nil {
		return nil, fmt.Errorf("timing port: %w", err)
	}

	control, err := net.ListenUDP("udp4", bind)
	if err != nil {
		_ = timing.Close()

		return nil, fmt.Errorf("control port: %w", err)
	}

	instance := binary.BigEndian.Uint64(ids[:])
	common := fmt.Sprintf("%sClient-Instance: %016X\r\nDACP-ID: %016X\r\n"+
		"Active-Remote: %d\r\n", agent, instance, instance, binary.BigEndian.Uint32(ids[8:]))
	sender := &Sender{
		log: log, ctl: newRTSP(conn, common), local: local.IP, peer: peer.Unmap(), epoch: time.Now(), latency: Latency,
		now:    time.Now,
		url:    fmt.Sprintf("rtsp://%s/%d", local.IP, binary.BigEndian.Uint32(ids[12:])),
		source: binary.BigEndian.Uint32(ids[12:]), timing: timing, control: control,
		seq: binary.BigEndian.Uint16(ids[8:]), stamp: binary.BigEndian.Uint32(ids[4:]), first: true,
	}

	safego.Go("raop timing", sender.serveTiming)
	safego.Go("raop control", sender.serveControl)

	return sender, nil
}

// Write takes PCM, whole frames at SampleRate, whose first frame is to sound lead from now,
// and sends what fills packets. It does not wait for the network. lead has to stay near
// s.Latency(): the receiver is told that, and the difference goes into the time it is
// given. Under latencyNTP a shorter lead has the receiver play late by the rest.
func (s *Sender) Write(pcm []byte, lead time.Duration) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.audio == nil {
		return
	}

	if s.first || s.taken-s.synced >= frames(syncEvery) {
		s.sync(lead)
	}

	s.taken += int64(len(pcm) / FrameBytes)

	for len(pcm) > 0 {
		n := copy(s.pending[s.fill:], pcm)
		pcm, s.fill = pcm[n:], s.fill+n

		if s.fill == packetPCM {
			s.send()
			s.fill = 0
		}
	}
}

// Latency is how long before it sounds the receiver wants a frame: Latency, or longer for
// an AirPlay 2 receiver timed by NTP. Write's lead should be at least that.
func (s *Sender) Latency() time.Duration { return s.latency }

// SetVolume sets the receiver's own volume, 1 to 100; 0 mutes it.
func (s *Sender) SetVolume(ctx context.Context, percent int) error {
	level := volumeMute
	if percent > 0 {
		level = volumeFloor - volumeFloor*float64(min(percent, percentMax))/percentMax
	}

	_, err := s.ctl.call(ctx, "SET_PARAMETER", s.url, "Content-Type: text/parameters\r\n",
		fmt.Appendf(nil, "volume: %.6f\r\n", level))

	return err
}

// Done is closed when the session has ended: by Close, or by the receiver, which hangs up
// when another sender takes it.
func (s *Sender) Done() <-chan struct{} { return s.ctl.done }

// HungUp reports whether the session ended because the receiver closed the connection, as
// it does when another sender takes it, and not on a network error or Close.
func (s *Sender) HungUp() bool {
	select {
	case <-s.ctl.done:
		return errors.Is(s.ctl.err, io.EOF)
	default:
		return false
	}
}

// Err is, after Done, what ended the session: io.EOF when the receiver hung up.
func (s *Sender) Err() error {
	select {
	case <-s.ctl.done:
		return s.ctl.err
	default:
		return nil
	}
}

// Close ends the session and frees the receiver. It may be called more than once.
func (s *Sender) Close() {
	s.closing.Do(func() {
		select {
		case <-s.ctl.done:
		default:
			_, _ = s.ctl.call(context.Background(), "TEARDOWN", s.url, s.sessionZero, nil)
		}

		s.release()
	})
}

// release closes every socket of the session.
func (s *Sender) release() {
	s.log.Info("raop session ended", "timeAsks", s.timeAsks.Load(), "resendAsks", s.resendAsks.Load(),
		"eventBytes", s.eventBytes.Load())

	_ = s.ctl.conn.Close()
	_ = s.timing.Close()
	_ = s.control.Close()

	if s.events != nil {
		_ = s.events.Close()
	}

	if s.clock != nil {
		_ = s.clock.Close()
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	if s.audio != nil {
		_ = s.audio.Close()
		s.audio = nil
	}
}

// localPort is the port conn is bound to.
func localPort(conn *net.UDPConn) uint16 {
	addr, _ := netip.ParseAddrPort(conn.LocalAddr().String())

	return addr.Port()
}

// handshake is the RTSP dialogue up to a receiver that waits for audio.
func (s *Sender) handshake(ctx context.Context, receiver Receiver) error {
	_, err := s.ctl.call(ctx, "OPTIONS", "*", "", nil)
	if err != nil {
		return err
	}

	if receiver.AuthSetup {
		// One byte that says "not encrypted" and a Curve25519 public key. The receiver
		// answers with its own key and a signature; nothing later depends on either, so
		// any 32 bytes do.
		const keyBytes = 32

		body := make([]byte, 1+keyBytes)
		body[0] = 1
		_, _ = rand.Read(body[1:])

		_, err = s.ctl.call(ctx, "POST", "/auth-setup", "Content-Type: application/octet-stream\r\n", body)
		if err != nil {
			return err
		}
	}

	sdp := fmt.Sprintf("v=0\r\no=iTunes %d 0 IN IP4 %s\r\ns=iTunes\r\nc=IN IP4 %s\r\nt=0 0\r\n"+
		"m=audio 0 RTP/AVP 96\r\na=rtpmap:96 AppleLossless\r\n"+
		"a=fmtp:96 %d 0 16 40 10 14 2 255 0 0 %d\r\n", s.source, s.local, s.peer, packetFrames, SampleRate)

	_, err = s.ctl.call(ctx, "ANNOUNCE", s.url, "Content-Type: application/sdp\r\n", []byte(sdp))
	if err != nil {
		return err
	}

	err = s.setup(ctx)
	if err != nil {
		return err
	}

	s.mu.Lock()
	record := fmt.Sprintf("Range: npt=0-\r\nRTP-Info: seq=%d;rtptime=%d\r\n", s.seq, s.stamp)
	s.mu.Unlock()

	_, err = s.ctl.call(ctx, "RECORD", s.url, record, nil)

	return err
}

// setup tells the receiver this sender's control and timing ports and learns its audio and
// control ports.
func (s *Sender) setup(ctx context.Context) error {
	got, err := s.ctl.call(ctx, "SETUP", s.url, fmt.Sprintf(
		"Transport: RTP/AVP/UDP;unicast;interleaved=0-1;mode=record;control_port=%d;timing_port=%d\r\n",
		localPort(s.control), localPort(s.timing),
	), nil)
	if err != nil {
		return err
	}

	transport := got.header.Get("Transport")
	audioPort, hasAudio := port(transport, "server_port")
	controlPort, hasControl := port(transport, "control_port")

	if !hasAudio || !hasControl {
		return fmt.Errorf("%w: setup without ports: %.80q", ErrAnswer, transport)
	}

	s.ctl.mu.Lock()
	s.ctl.session, _, _ = strings.Cut(got.header.Get("Session"), ";")
	s.ctl.mu.Unlock()

	audio, err := net.DialUDP("udp4", &net.UDPAddr{IP: s.local},
		net.UDPAddrFromAddrPort(netip.AddrPortFrom(s.peer, audioPort)))
	if err != nil {
		return fmt.Errorf("audio port: %w", err)
	}

	s.mu.Lock()
	s.audio, s.controlTo = audio, netip.AddrPortFrom(s.peer, controlPort)
	s.mu.Unlock()

	return nil
}

// sync tells the receiver which frame sounds when. The clock is read here, once a second,
// and smoothed: the frames in between are counted, not timed, so the receiver follows the
// crystal the caller is paced by.
func (s *Sender) sync(lead time.Duration) {
	now := s.now()
	when := s.anchor.Add(span(s.taken - s.synced))

	if off := now.Sub(when); s.anchor.IsZero() || off > maxClockError || off < -maxClockError {
		when = now
	} else {
		when = when.Add(off / clockSmoothing)
	}

	s.anchor, s.synced = when, s.taken
	// The frame Write is about to take sounds lead after when; the next packet starts
	// fill frames before it, and the frame the latency before that packet is the one
	// named. A receiver that wants more than Latency gets it, and sounds late when lead is
	// shorter.
	ahead := lead
	if s.latency > Latency {
		ahead = max(lead, s.latency)
	}

	playing := when.Add(ahead - s.latency - span(int64(s.fill/FrameBytes)))
	latency := uint32(frames(s.latency)) //nolint:gosec // G115: 33075 or 66150
	flags := byte(0)

	if s.first && !s.announced {
		flags = syncFirst
	}

	if s.clockID != 0 {
		named := s.stamp - latency + ptpAnchorAhead
		at := uint64(s.epoch.Add(playing.Sub(s.epoch)).UnixNano())
		pkt := packSyncPTP(flags, named, at, named+latency, s.clockID)

		_, _ = s.control.WriteToUDPAddrPort(pkt[:], s.controlTo)

		return
	}

	pkt := packSync(flags, s.stamp-latency, ntp(s.epoch.Add(playing.Sub(s.epoch))), s.stamp)

	_, _ = s.control.WriteToUDPAddrPort(pkt[:], s.controlTo)
}

// send sends the pending packet and keeps it to send again.
func (s *Sender) send() {
	slot := &s.history[s.seq%historySize]
	slot.used, slot.seq = true, s.seq
	marker := byte(0)

	if s.first {
		marker = rtpMarker
	}

	packAudio(slot.data[:], marker, s.seq, s.stamp, s.source)
	clear(slot.data[rtpHeader:])
	packALAC((*[alacBytes]byte)(slot.data[rtpHeader:]), &s.pending)

	slot.size = packetBytes
	if s.key != nil {
		slot.size = s.seal(slot.data[:])
	}

	s.first = false
	s.seq++
	s.stamp += packetFrames
	s.resends = min(s.resends+1, historySize)

	_, err := s.audio.Write(slot.data[:slot.size])
	if err == nil {
		s.sendErrors = 0

		return
	}

	s.sendErrors++
	if s.sendErrors == maxSendErrors {
		s.log.Info("raop audio port refused", "err", err)

		_ = s.ctl.conn.Close() // ends the session: Done closes
	}
}

// serveTiming answers the receiver's clock questions.
func (s *Sender) serveTiming() {
	buf := make([]byte, timingBytes)

	for {
		n, from, err := s.timing.ReadFromUDPAddrPort(buf)
		if err != nil {
			return
		}

		if from.Addr().Unmap() != s.peer || n < timingBytes || buf[1]&typeMask != typeTimingAsk {
			continue
		}

		now := ntp(s.epoch.Add(time.Since(s.epoch)))
		pkt := packTiming(buf, now, now)

		_, _ = s.timing.WriteToUDPAddrPort(pkt[:], from)

		if s.timeAsks.Add(1) == 1 {
			s.log.Info("raop receiver asked the time")
		}
	}
}

// serveControl sends again the packets the receiver says it missed.
func (s *Sender) serveControl() {
	buf := make([]byte, timingBytes)

	for {
		n, from, err := s.control.ReadFromUDPAddrPort(buf)
		if err != nil {
			return
		}

		if from.Addr().Unmap() != s.peer || n < resendAsk || buf[1]&typeMask != typeResend {
			continue
		}

		s.resendAsks.Add(1)

		first := binary.BigEndian.Uint16(buf[4:])
		for i := range min(binary.BigEndian.Uint16(buf[6:]), historySize) {
			s.resend(first+i, from)
		}
	}
}

// resend sends packet seq again, if it is still kept.
func (s *Sender) resend(seq uint16, asker netip.AddrPort) {
	var pkt [resentHeader + sealedBytes]byte

	s.mu.Lock()
	slot := &s.history[seq%historySize]
	kept := slot.used && slot.seq == seq && s.resends > 0
	size := resentHeader + slot.size

	if kept {
		s.resends--

		copy(pkt[resentHeader:], slot.data[:slot.size])
	}

	s.mu.Unlock()

	if !kept {
		return
	}

	pkt[0], pkt[1], pkt[3] = rtpVersion, typeResent|rtpMarker, 1

	_, _ = s.control.WriteToUDPAddrPort(pkt[:size], asker)
}

// keepAlive uses the control connection now and then, and ends the session when the
// receiver no longer answers. An AirPlay 2 receiver is given feedback every two seconds, as
// its own senders do.
func (s *Sender) keepAlive() {
	method, target, every := "OPTIONS", "*", keepAliveEvery

	s.mu.Lock()
	if s.key != nil {
		method, target, every = "POST", "/feedback", feedbackEvery
	}
	s.mu.Unlock()

	ticker := time.NewTicker(every)
	defer ticker.Stop()

	for {
		select {
		case <-s.ctl.done:
			return
		case <-ticker.C:
		}

		_, err := s.ctl.call(context.Background(), method, target, "", nil)
		if err != nil {
			s.log.Info("raop receiver stopped answering", "err", err)

			_ = s.ctl.conn.Close()

			return
		}
	}
}
