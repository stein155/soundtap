// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package raop

import (
	"bytes"
	"encoding/binary"
	"slices"
	"testing"
	"time"
)

// TestAirPlay2SessionPlays runs a session with the AirPlay 2 stand-in: it pairs, sets the
// session and the stream up in property lists over the encrypted connection, and what it
// decrypts of the audio is what was written, timed by PTP-style syncs.
func TestAirPlay2SessionPlays(t *testing.T) {
	t.Parallel()

	speaker := newStandIn(t, true)

	sender, err := speaker.dial(t, false)
	if err != nil {
		t.Fatal(err)
	}

	pcm := ramp(8 * packetFrames)

	sender.Write(pcm, Latency)
	speaker.wait("the audio", func() bool { return len(speaker.packets) == 8 && len(speaker.syncs) == 1 })

	err = sender.SetVolume(t.Context(), 50)
	if err != nil {
		t.Fatal(err)
	}

	speaker.mu.Lock()
	lost := speaker.packets[3]
	speaker.mu.Unlock()

	speaker.ask(lost.seq, 1)
	speaker.wait("the packet again", func() bool { return len(speaker.resent) > 0 })
	speaker.wait("the event connection", func() bool { return speaker.events })

	speaker.mu.Lock()
	defer speaker.mu.Unlock()

	if want := []string{"SETUP", "SETUP", "RECORD", "SET_PARAMETER"}; !slices.Equal(speaker.requests, want) {
		t.Errorf("requests %v, want %v", speaker.requests, want)
	}

	if got := speaker.bodies["SET_PARAMETER"]; got != "volume: -15.000000\r\n" {
		t.Errorf("volume body %q", got)
	}

	session, stream := speaker.setups[0], speaker.setups[1]["streams"].([]any)[0].(map[string]any)
	if session["timingProtocol"] != "PTP" || session["groupUUID"] == nil {
		t.Errorf("session setup %v", session)
	}

	if stream["type"] != int64(96) || stream["ct"] != int64(2) || stream["spf"] != int64(packetFrames) ||
		stream["sr"] != int64(SampleRate) || len(speaker.shk) != 32 {
		t.Errorf("stream setup %v", stream)
	}

	slices.SortFunc(speaker.packets, func(a, b heard) int { return int(int16(a.seq - b.seq)) })

	first := speaker.packets[0]
	nonces := map[string]bool{}

	for index, pkt := range speaker.packets {
		at := index * packetPCM
		if pkt.stamp != first.stamp+uint32(index*packetFrames) || !bytes.Equal(pkt.pcm, pcm[at:at+packetPCM]) {
			t.Fatalf("packet %d: stamp %d, or its audio is not what was written", index, pkt.stamp)
		}

		// One key seals the whole stream, so no two packets may share a nonce.
		nonce := string(pkt.raw[len(pkt.raw)-audioNonce:])
		if nonces[nonce] {
			t.Fatalf("packet %d reuses nonce % x", index, nonce)
		}

		nonces[nonce] = true
	}

	// The sync: 28 bytes, the first of the stream, the time in PTP nanoseconds from the clock
	// the receiver follows, and the frame a quarter second ahead of the one sounding then.
	sync := speaker.syncs[0]
	if len(sync) != syncPTPBytes || sync[0] != rtpVersion|syncFirst || sync[1] != typeSyncPTP|rtpMarker {
		t.Fatalf("sync packet % x", sync)
	}

	named, next := binary.BigEndian.Uint32(sync[4:]), binary.BigEndian.Uint32(sync[16:])
	if named != first.stamp-uint32(frames(Latency))+ptpAnchorAhead || next-named != uint32(frames(Latency)) {
		t.Errorf("sync names %d and %d, first packet %d", named, next, first.stamp)
	}

	when := time.Unix(0, int64(binary.BigEndian.Uint64(sync[8:])))
	if off := when.Sub(sender.epoch); off < 0 || off > time.Second {
		t.Errorf("sync time %v after the session started", off)
	}

	if binary.BigEndian.Uint64(sync[20:]) != sender.clockID || sender.clockID == 0 {
		t.Errorf("sync clock %x, the session's %x", sync[20:], sender.clockID)
	}

	if got := speaker.resent[0]; !bytes.Equal(got[:2], []byte{0x80, 0xd6}) ||
		!bytes.Equal(got[resentHeader:], lost.raw) {
		t.Errorf("sent again % x", got[:16])
	}
}

// TestAirPlay2CloseReleases: closing the session closes its PTP clock and its event
// connection too, so neither outlives it.
func TestAirPlay2CloseReleases(t *testing.T) {
	t.Parallel()

	speaker := newStandIn(t, true)

	sender, err := speaker.dial(t, false)
	if err != nil {
		t.Fatal(err)
	}

	speaker.wait("the event connection", func() bool { return speaker.events })
	sender.Close()
	speaker.wait("the clock and the events closed", func() bool { return speaker.clockClosed && speaker.eventsClosed })
}
