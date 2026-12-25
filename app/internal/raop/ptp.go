// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package raop

import (
	"context"
	"encoding/binary"
	"fmt"
	"io"
	"net"
	"net/netip"
	"sync"
	"time"

	"github.com/stein155/soundtap/app/internal/safego"
)

// An AirPlay 2 receiver plays by a PTP clock (IEEE 1588-2008) that the sender is master of:
// its clock daemon takes Announce, Sync and Follow_Up from the sender's address and from
// nothing else, and only when they come from the port they go to, 319 or 320. Those ports
// are the receiver's own on this speaker too, so the messages go out through a raw socket
// with a UDP header of their own (soundtapd holds CAP_NET_RAW). The clock is the session's:
// its epoch on the monotonic clock, as the sync packets have it. See ADR 0159.
const (
	ptpEventPort   = 319
	ptpGeneralPort = 320
	udpHeaderBytes = 8

	ptpHeaderBytes   = 34
	ptpSyncBytes     = 44
	ptpFollowUpBytes = 76
	ptpAnnounceBytes = 64
	// The first byte: transportSpecific 1, as AirPlay's own masters send, and the type.
	ptpTransport = 0x10
	ptpSync      = 0x0
	ptpFollowUp  = 0x8
	ptpAnnounce  = 0xb
	ptpVersion   = 2
	// The flags: two-step on Sync, the PTP timescale on Announce.
	ptpTwoStep   = 0x02
	ptpTimescale = 0x08
	// controlField and logMessageInterval, the latter as log2 of seconds.
	ptpControlSync     = 0
	ptpControlFollowUp = 2
	ptpControlAnnounce = 5
	ptpLogEighth       = 0xfd // -3: every 125 ms
	ptpLogQuarter      = 0xfe // -2: every 250 ms

	// Announce's dataset: a UTC offset of 37 s, middle priorities, an unknown clock class
	// and accuracy, and an internal oscillator as the source.
	ptpUTCOffset  = 37
	ptpPriority   = 128
	ptpClass      = 248
	ptpAccuracy   = 0xfe
	ptpVariance   = 0xffff
	ptpOscillator = 0xa0

	// The Follow_Up information TLV of IEEE 802.1AS, all of whose values are zero: an
	// organisation extension (3) of 28 bytes from 00-80-C2, subtype 1.
	ptpTLVExtension = 3
	ptpTLVBytes     = 28
	ptpTLVOrg       = "\x00\x80\xc2"
	ptpTLVSubtype   = 1

	ptpSyncEvery = 125 * time.Millisecond
	// ptpAnnounceTicks is how many syncs go out for each Announce: four a second, as the
	// receiver drops Sync until an Announce came after the sender's address was named to it.
	ptpAnnounceTicks = 2
	// ptpDrainBytes is the largest packet the raw socket is read for, to throw it away.
	ptpDrainBytes = 2048
)

// ptpMaster sends one receiver the clock it plays by, until Close.
type ptpMaster struct {
	conn    *net.IPConn
	peer    *net.IPAddr
	id      uint64
	epoch   time.Time
	stop    chan struct{}
	closing sync.Once
}

// startPTP starts being the PTP master of peer, from local, as clock id, with the session's
// epoch.
func startPTP(local, peer netip.Addr, clockID uint64, epoch time.Time) (io.Closer, error) {
	var config net.ListenConfig

	conn, err := config.ListenPacket(context.Background(), "ip4:udp", local.String())
	if err != nil {
		return nil, fmt.Errorf("ptp: %w", err)
	}

	raw, _ := conn.(*net.IPConn)
	master := &ptpMaster{
		conn: raw, peer: &net.IPAddr{IP: peer.AsSlice()}, id: clockID, epoch: epoch, stop: make(chan struct{}),
	}

	safego.Go("raop ptp drain", master.drain)
	safego.Go("raop ptp", master.run)

	return master, nil
}

// Close stops the clock. It may be called more than once.
func (m *ptpMaster) Close() error {
	m.closing.Do(func() {
		close(m.stop)
		_ = m.conn.Close()
	})

	return nil
}

// drain throws away what the raw socket is given: a copy of every UDP packet this host
// gets, which nobody here reads.
// ponytail: a socket filter that drops it all in the kernel spares the copies, if the CPU
// they take ever shows.
func (m *ptpMaster) drain() {
	buf := make([]byte, ptpDrainBytes)

	for {
		_, _, err := m.conn.ReadFrom(buf)
		if err != nil {
			return
		}
	}
}

// run sends an Announce, then a Sync and its Follow_Up every 125 ms and an Announce every
// 250 ms.
func (m *ptpMaster) run() {
	ticker := time.NewTicker(ptpSyncEvery)
	defer ticker.Stop()

	var seq, announced uint16

	for tick := 0; ; tick++ {
		if tick%ptpAnnounceTicks == 0 {
			m.send(ptpGeneralPort, m.announce(announced))
			announced++
		}

		sent := m.epoch.Add(time.Since(m.epoch))
		m.send(ptpEventPort, m.header(ptpSync, ptpSyncBytes, seq, ptpControlSync, ptpTwoStep, 0))
		m.send(ptpGeneralPort, m.followUp(seq, sent))
		seq++

		select {
		case <-m.stop:
			return
		case <-ticker.C:
		}
	}
}

// header is a message of size bytes with its common header filled in; the rest is zero.
func (m *ptpMaster) header(kind byte, size int, seq uint16, control, flags, flags2 byte) []byte {
	msg := make([]byte, size)

	msg[0], msg[1], msg[6], msg[7] = ptpTransport|kind, ptpVersion, flags, flags2
	binary.BigEndian.PutUint16(msg[2:], uint16(size)) //nolint:gosec // G115: 76 at most
	binary.BigEndian.PutUint64(msg[20:], m.id)
	binary.BigEndian.PutUint16(msg[28:], 1) // the port number
	binary.BigEndian.PutUint16(msg[30:], seq)

	msg[32], msg[33] = control, ptpLogEighth

	return msg
}

// followUp gives the time sync seq went out.
func (m *ptpMaster) followUp(seq uint16, sent time.Time) []byte {
	msg := m.header(ptpFollowUp, ptpFollowUpBytes, seq, ptpControlFollowUp, 0, 0)
	tlv := msg[ptpSyncBytes:]
	seconds := uint64(sent.Unix()) //nolint:gosec // G115: a time after 1970

	// The seconds take 48 bits, the nanoseconds 32.
	var wide [8]byte

	binary.BigEndian.PutUint64(wide[:], seconds)
	copy(msg[ptpHeaderBytes:], wide[2:])
	binary.BigEndian.PutUint32(msg[ptpSyncBytes-4:], uint32(sent.Nanosecond())) //nolint:gosec // 0 to 999999999
	binary.BigEndian.PutUint16(tlv, ptpTLVExtension)
	binary.BigEndian.PutUint16(tlv[2:], ptpTLVBytes)
	copy(tlv[4:], ptpTLVOrg)
	tlv[9] = ptpTLVSubtype

	return msg
}

// announce names this clock the grandmaster.
func (m *ptpMaster) announce(seq uint16) []byte {
	msg := m.header(ptpAnnounce, ptpAnnounceBytes, seq, ptpControlAnnounce, 0, ptpTimescale)
	body := msg[ptpHeaderBytes:]

	msg[33] = ptpLogQuarter

	binary.BigEndian.PutUint16(body[10:], ptpUTCOffset)
	body[13], body[14], body[15] = ptpPriority, ptpClass, ptpAccuracy
	binary.BigEndian.PutUint16(body[16:], ptpVariance)
	body[18] = ptpPriority
	binary.BigEndian.PutUint64(body[19:], m.id)
	body[29] = ptpOscillator

	return msg
}

// send sends msg in a UDP datagram from port to the same port of the peer. A checksum of 0
// is "none" in IPv4.
func (m *ptpMaster) send(port uint16, msg []byte) {
	pkt := make([]byte, udpHeaderBytes, udpHeaderBytes+len(msg))

	binary.BigEndian.PutUint16(pkt[0:], port)
	binary.BigEndian.PutUint16(pkt[2:], port)
	binary.BigEndian.PutUint16(pkt[4:], uint16(udpHeaderBytes+len(msg))) //nolint:gosec // G115: 84 at most

	_, _ = m.conn.WriteTo(append(pkt, msg...), m.peer)
}
