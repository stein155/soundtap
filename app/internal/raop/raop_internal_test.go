// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package raop

import (
	"bytes"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"net"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

// ramp is n frames of PCM in which no two packets are alike.
func ramp(n int) []byte {
	pcm := make([]byte, n*FrameBytes)
	for i := range n * 2 {
		binary.LittleEndian.PutUint16(pcm[2*i:], uint16(i*7919))
	}

	return pcm
}

func TestPackALACGolden(t *testing.T) {
	t.Parallel()

	pcm := make([]byte, packetPCM)
	copy(pcm, []byte{0x34, 0x12, 0xcd, 0xab}) // left 0x1234, right 0xabcd
	copy(pcm[packetPCM-2:], []byte{0xff, 0xff})

	frame := make([]byte, alacBytes)
	packALAC((*[alacBytes]byte)(frame), (*[packetPCM]byte)(pcm))

	if got := hex.EncodeToString(frame[:8]); got != "2000022469579a00" {
		t.Errorf("frame starts %s", got)
	}

	if got := hex.EncodeToString(frame[alacBytes-4:]); got != "01ffffc0" {
		t.Errorf("frame ends %s", got)
	}

	if !bytes.Equal(unpackALAC(frame), pcm) {
		t.Error("the frame does not unpack to its PCM")
	}
}

func TestPacketsGolden(t *testing.T) {
	t.Parallel()

	half := time.Unix(0, int64(500*time.Millisecond))
	if got := ntp(half); got != 0x83aa7e80_80000000 {
		t.Errorf("ntp of 1970 and a half second = %#x", got)
	}

	sync := packSync(syncFirst, 0x01020304, 0x1112131415161718, 0x21222324)
	if got := hex.EncodeToString(sync[:]); got != "90d40007"+"01020304"+"1112131415161718"+"21222324" {
		t.Errorf("sync packet %s", got)
	}

	ask := make([]byte, timingBytes)
	binary.BigEndian.PutUint64(ask[timingSend:], 0xa1a2a3a4a5a6a7a8)

	timing := packTiming(ask, 0xb1b2b3b4b5b6b7b8, 0xc1c2c3c4c5c6c7c8)
	if got := hex.EncodeToString(timing[:]); got != "80d30007"+"00000000"+"a1a2a3a4a5a6a7a8"+
		"b1b2b3b4b5b6b7b8"+"c1c2c3c4c5c6c7c8" {
		t.Errorf("timing packet %s", got)
	}

	audio := make([]byte, rtpHeader)
	packAudio(audio, rtpMarker, 0x0102, 0x03040506, 0x0708090a)

	if got := hex.EncodeToString(audio); got != "80e00102"+"03040506"+"0708090a" {
		t.Errorf("audio header %s", got)
	}
}

// A whole session: the dialogue in order, the audio as it was given, the volume, and what
// the receiver is told about time.
func TestSessionPlays(t *testing.T) {
	t.Parallel()

	speaker := newReceiver(t)

	sender, err := speaker.dial(t, true)
	if err != nil {
		t.Fatal(err)
	}

	// A clock that runs with the audio, 20 ms a block, but reads 8 ms late at the second
	// sync.
	clock := sender.epoch
	sender.now = func() time.Time { return clock }

	const (
		block = SampleRate / 50
		lead  = Latency + 12*time.Millisecond
	)

	pcm := ramp(75 * block) // 1.5 s

	for i := range 75 {
		if i == 50 {
			clock = clock.Add(8 * time.Millisecond)
		}

		sender.Write(pcm[i*block*FrameBytes:(i+1)*block*FrameBytes], lead)

		clock = clock.Add(20 * time.Millisecond)

		time.Sleep(time.Millisecond) // 266 kB at once is more than the stand-in's socket holds
	}

	whole := 75 * block / packetFrames

	speaker.wait("the audio", func() bool { return len(speaker.packets) == whole && len(speaker.syncs) == 2 })

	err = sender.SetVolume(t.Context(), 50)
	if err != nil {
		t.Fatal(err)
	}

	speaker.mu.Lock()
	defer speaker.mu.Unlock()

	if want := []string{"OPTIONS", "POST", "ANNOUNCE", "SETUP", "RECORD", "SET_PARAMETER"}; !slices.Equal(
		speaker.requests, want) {
		t.Errorf("requests %v, want %v", speaker.requests, want)
	}

	if body := speaker.bodies["POST"]; len(body) != 33 || body[0] != 1 {
		t.Errorf("auth-setup body % x", body)
	}

	if sdp := speaker.bodies["ANNOUNCE"]; !strings.Contains(sdp, "a=rtpmap:96 AppleLossless\r\n"+
		"a=fmtp:96 352 0 16 40 10 14 2 255 0 0 44100\r\n") || strings.Contains(sdp, "aeskey") {
		t.Errorf("announce %q", sdp)
	}

	if got := speaker.bodies["SET_PARAMETER"]; got != "volume: -15.000000\r\n" {
		t.Errorf("volume body %q", got)
	}

	if got := speaker.headers["SET_PARAMETER"].Get("Session"); got != "7" {
		t.Errorf("session header %q", got)
	}

	slices.SortFunc(speaker.packets, func(a, b heard) int { return int(int16(a.seq - b.seq)) })

	first := speaker.packets[0]
	if want := "seq=" + itoa(uint32(first.seq)) + ";rtptime=" + itoa(first.stamp); speaker.headers["RECORD"].Get(
		"Rtp-Info") != want {
		t.Errorf("record says %q, first packet is %s", speaker.headers["RECORD"].Get("Rtp-Info"), want)
	}

	for i, pkt := range speaker.packets {
		at := i * packetPCM
		if pkt.marker != (i == 0) || pkt.stamp != first.stamp+uint32(i*packetFrames) ||
			!bytes.Equal(pkt.pcm, pcm[at:at+packetPCM]) {
			t.Fatalf("packet %d: marker %v, stamp %d, or its audio is not what was written", i, pkt.marker, pkt.stamp)
		}
	}

	// The first sync: the first frame sounds lead after the first Write.
	checkSync(t, speaker.syncs[0], syncFirst, first.stamp, sender.epoch.Add(12*time.Millisecond))
	// The second, after 50 blocks: 125 packets are out and 100 frames wait, and of the
	// 8 ms the clock read late only an eighth is taken.
	checkSync(t, speaker.syncs[1], 0, first.stamp+125*packetFrames,
		sender.epoch.Add(time.Second+time.Millisecond+12*time.Millisecond-span(100)))
}

func itoa(n uint32) string { return strconv.FormatUint(uint64(n), 10) }

// checkSync checks one sync packet: the stamp of the next packet, the frame Latency before
// it named as the one sounding, and the time that frame sounds.
func checkSync(t *testing.T, pkt []byte, flags byte, next uint32, when time.Time) {
	t.Helper()

	if len(pkt) != syncBytes || pkt[0] != rtpVersion|flags {
		t.Fatalf("sync packet % x", pkt)
	}

	if got := binary.BigEndian.Uint32(pkt[16:]); got != next {
		t.Errorf("sync names next packet %d, want %d", got, next)
	}

	if got := binary.BigEndian.Uint32(pkt[16:]) - binary.BigEndian.Uint32(pkt[4:]); got != 33075 {
		t.Errorf("latency told %d frames, want 33075", got)
	}

	if got, want := binary.BigEndian.Uint64(pkt[8:]), ntp(when); got != want {
		t.Errorf("sync time %#x, want %#x", got, want)
	}
}

func TestSendsLostPacketsAgain(t *testing.T) {
	t.Parallel()

	speaker := newReceiver(t)

	sender, err := speaker.dial(t, false)
	if err != nil {
		t.Fatal(err)
	}

	sender.Write(ramp(4*packetFrames), Latency)
	speaker.wait("four packets", func() bool { return len(speaker.packets) == 4 })

	speaker.mu.Lock()
	lost := speaker.packets[1]
	speaker.mu.Unlock()

	speaker.ask(lost.seq+100, 3) // never sent
	speaker.ask(lost.seq, 1)
	speaker.wait("the packet again", func() bool { return len(speaker.resent) > 0 })

	speaker.mu.Lock()
	defer speaker.mu.Unlock()

	if got := speaker.resent[0]; len(speaker.resent) != 1 || !bytes.Equal(got[:2], []byte{0x80, 0xd6}) ||
		!bytes.Equal(got[resentHeader:], lost.raw) {
		t.Errorf("%d packets sent again, the first % x", len(speaker.resent), got[:16])
	}

	if slices.Contains(speaker.requests, "POST") {
		t.Error("auth-setup sent to a receiver that does not ask for it")
	}
}

// No more goes out of the control port than went out of the audio port.
func TestResendsAreBounded(t *testing.T) {
	t.Parallel()

	speaker := newReceiver(t)

	sender, err := speaker.dial(t, false)
	if err != nil {
		t.Fatal(err)
	}

	sender.Write(ramp(2*packetFrames), Latency)
	speaker.wait("two packets", func() bool { return len(speaker.packets) == 2 })

	speaker.mu.Lock()
	seq := speaker.packets[0].seq
	speaker.mu.Unlock()

	for range 5 {
		speaker.ask(seq, 2)
	}

	speaker.ask(seq, 1) // the same socket, so this is read after the five
	time.Sleep(200 * time.Millisecond)

	speaker.mu.Lock()
	defer speaker.mu.Unlock()

	if len(speaker.resent) != 2 {
		t.Errorf("%d packets sent again for 2 sent, want 2", len(speaker.resent))
	}
}

func TestRefusals(t *testing.T) {
	t.Parallel()

	refusals := map[int]error{403: ErrRefused, 401: ErrRefused, 470: ErrRefused, 453: ErrBusy, 500: ErrAnswer}
	for status, want := range refusals {
		t.Run(itoa(uint32(status)), func(t *testing.T) {
			t.Parallel()

			speaker := newReceiver(t)
			speaker.refuse["SETUP"] = status

			_, err := speaker.dial(t, false)
			if !errors.Is(err, want) {
				t.Errorf("setup answered %d: %v, want %v", status, err, want)
			}
		})
	}
}

// A receiver that another sender takes hangs up; the session says so at once.
func TestReceiverHangsUp(t *testing.T) {
	t.Parallel()

	speaker := newReceiver(t)

	sender, err := speaker.dial(t, false)
	if err != nil {
		t.Fatal(err)
	}

	speaker.mu.Lock()
	_ = speaker.conn.Close()
	speaker.mu.Unlock()

	select {
	case <-sender.Done():
	case <-time.After(2 * time.Second):
		t.Fatal("the session did not end")
	}

	if !sender.HungUp() {
		t.Error("a receiver that closed the connection did not hang up")
	}

	err = sender.SetVolume(t.Context(), 10)
	if !errors.Is(err, ErrClosed) && !errors.Is(err, net.ErrClosed) {
		t.Errorf("volume after the end: %v", err)
	}

	sender.Write(ramp(packetFrames), Latency) // must not block or panic
	sender.Close()
	sender.Close()
}

func TestClosingIsNoHangUp(t *testing.T) {
	t.Parallel()

	speaker := newReceiver(t)

	sender, err := speaker.dial(t, false)
	if err != nil {
		t.Fatal(err)
	}

	if sender.HungUp() {
		t.Error("hung up while the session runs")
	}

	sender.Close()
	<-sender.Done()

	if sender.HungUp() {
		t.Error("this sender's own close counted as the receiver hanging up")
	}
}

// The UDP ports answer the receiver only.
func TestOtherAddressesGetNoAnswer(t *testing.T) {
	t.Parallel()

	speaker := newReceiver(t)

	sender, err := speaker.dial(t, false)
	if err != nil {
		t.Fatal(err)
	}

	stranger, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 2)})
	if err != nil {
		t.Skip("no second loopback address:", err)
	}
	defer stranger.Close()

	ask := make([]byte, timingBytes)
	ask[0], ask[1] = rtpVersion, typeTimingAsk|rtpMarker

	_, err = stranger.WriteToUDP(ask, &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: int(localPort(sender.timing))})
	if err != nil {
		t.Skip("cannot send from the second loopback address:", err)
	}

	_ = stranger.SetReadDeadline(time.Now().Add(300 * time.Millisecond))

	n, _, err := stranger.ReadFromUDP(make([]byte, 64))
	if err == nil {
		t.Errorf("a stranger got %d bytes from the timing port", n)
	}
}
