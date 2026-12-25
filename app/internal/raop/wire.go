// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package raop

import (
	"encoding/binary"
	"time"

	"golang.org/x/crypto/chacha20poly1305"
)

// The audio a receiver is told to expect (the fmtp line of announce): 16-bit stereo at
// SampleRate, 352 frames a packet.
const (
	// SampleRate is the rate Write takes.
	SampleRate = 44100
	// FrameBytes is one stereo frame of signed 16-bit little-endian PCM.
	FrameBytes = 4

	packetFrames = 352
	packetPCM    = packetFrames * FrameBytes
)

// An audio packet: a 12-byte RTP header and one ALAC frame.
const (
	rtpHeader   = 12
	alacHeader  = 3
	alacBytes   = alacHeader + packetPCM + 1
	packetBytes = rtpHeader + alacBytes

	rtpVersion    = 0x80
	rtpMarker     = 0x80
	typeAudio     = 0x60
	typeSync      = 0x54
	typeResend    = 0x55
	typeResent    = 0x56
	typeTimingAsk = 0x52
	typeTiming    = 0x53
	typeSyncPTP   = 0x57
	typeMask      = 0x7f
	// syncFirst marks the first sync packet of a stream in its first byte.
	syncFirst = 0x10
)

// Sizes and fields of the control and timing packets.
const (
	syncBytes     = 20
	timingBytes   = 32
	resendAsk     = 8
	resentHeader  = 4
	timingSeq     = 7
	timingOrigin  = 8
	timingReceive = 16
	timingSend    = 24
	syncPTPBytes  = 28
)

// An AirPlay 2 audio packet: the RTP header, the ALAC frame encrypted with ChaCha20-Poly1305
// and its tag, then the nonce's last 8 bytes.
const (
	audioNonce  = 8
	sealedBytes = packetBytes + chacha20poly1305.Overhead + audioNonce
	// ptpAnchorAhead is how far ahead of the frame sounding at a sync's time the sync names one:
	// an AirPlay 2 receiver plays the frame named a quarter second after that time, as it
	// does for Apple's own senders.
	ptpAnchorAhead = SampleRate / 4
)

// packALAC writes pcm, one packet of little-endian frames, into dst as an ALAC frame that is
// not compressed: a 23-bit header (a stereo element, the escape flag set), every sample
// big-endian behind it, and the end tag. That is shifting, not encoding: the samples start
// at bit 7 of the third byte, so each byte of PCM lands across two bytes of the frame.
func packALAC(dst *[alacBytes]byte, pcm *[packetPCM]byte) {
	const (
		stereoElement = 0x20
		escape        = 0x02
		endTagLow     = 0x01
		endTagHigh    = 0xc0
		topBit        = 7
	)

	dst[0], dst[1], dst[2] = stereoElement, 0, escape

	for i := 0; i < packetPCM; i += 2 {
		high, low := pcm[i+1], pcm[i]
		dst[2+i] |= high >> topBit
		dst[3+i] = high<<1 | low>>topBit
		dst[4+i] = low << 1
	}

	dst[alacBytes-2] |= endTagLow
	dst[alacBytes-1] = endTagHigh
}

// packAudio writes the RTP header of an audio packet into dst; marker is rtpMarker on the
// first packet of a stream and 0 after it.
func packAudio(dst []byte, marker byte, seq uint16, stamp, source uint32) {
	dst[0], dst[1] = rtpVersion, typeAudio|marker

	binary.BigEndian.PutUint16(dst[2:], seq)
	binary.BigEndian.PutUint32(dst[4:], stamp)
	binary.BigEndian.PutUint32(dst[8:], source)
}

// packSync builds a sync packet: the frame playing sounds at the NTP time when, and next is the
// stamp of the next audio packet. The receiver takes next less playing as the latency. flags
// is syncFirst on the first one of a stream and 0 after it.
func packSync(flags byte, playing uint32, when uint64, next uint32) [syncBytes]byte {
	var pkt [syncBytes]byte

	pkt[0], pkt[1], pkt[3] = rtpVersion|flags, typeSync|rtpMarker, timingSeq

	binary.BigEndian.PutUint32(pkt[4:], playing)
	binary.BigEndian.PutUint64(pkt[8:], when)
	binary.BigEndian.PutUint32(pkt[16:], next)

	return pkt
}

// packSyncPTP builds the sync packet of an AirPlay 2 receiver: the frame it names sounds
// ptpAnchorAhead after the time when, in nanoseconds of the PTP clock id, and next less named is
// the latency.
func packSyncPTP(flags byte, named uint32, when uint64, next uint32, clock uint64) [syncPTPBytes]byte {
	var pkt [syncPTPBytes]byte

	pkt[0], pkt[1], pkt[3] = rtpVersion|flags, typeSyncPTP|rtpMarker, timingSeq

	binary.BigEndian.PutUint32(pkt[4:], named)
	binary.BigEndian.PutUint64(pkt[8:], when)
	binary.BigEndian.PutUint32(pkt[16:], next)
	binary.BigEndian.PutUint64(pkt[20:], clock)

	return pkt
}

// packTiming answers the timing request ask, received at received and answered at sent (NTP
// times): the receiver's own send time goes back as the origin.
func packTiming(ask []byte, received, sent uint64) [timingBytes]byte {
	var pkt [timingBytes]byte

	pkt[0], pkt[1], pkt[3] = rtpVersion, typeTiming|rtpMarker, timingSeq
	copy(pkt[timingOrigin:], ask[timingSend:timingBytes])
	binary.BigEndian.PutUint64(pkt[timingReceive:], received)
	binary.BigEndian.PutUint64(pkt[timingSend:], sent)

	return pkt
}

// ntpEpoch is 1970 counted from 1900, where NTP time starts.
const ntpEpoch = 2208988800

// ntp is t as NTP time: seconds since 1900 in the high half, the fraction in the low half.
func ntp(t time.Time) uint64 {
	const fraction = 32

	sec := uint64(t.Unix()) + ntpEpoch                               //nolint:gosec // G115: a time after 1970
	frac := uint64(t.Nanosecond()) << fraction / uint64(time.Second) //nolint:gosec // G115: 0 to 999999999

	return sec<<fraction | frac
}

// frames is how many frames d holds at SampleRate.
func frames(d time.Duration) int64 { return int64(d) * SampleRate / int64(time.Second) }

// span is how long n frames last at SampleRate.
func span(n int64) time.Duration { return time.Duration(n * int64(time.Second) / SampleRate) }
