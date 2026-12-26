// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package raop

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"
)

// TestAirPlay2SessionPlays runs a session with the AirPlay 2 stand-in: it pairs, sets the
// session and the stream up in property lists over the encrypted connection, and what it
// decrypts of the audio is what was written. The session asks for NTP timing, as the open
// senders do: a receiver with Apple's own PTP renders nothing from a sender that is master of
// the clock (2026-12-26). Under NTP the session goes as those senders have it: their sender
// fields and no group, the stream named by the session's id, the volume, a sync, the progress
// and empty metadata before RECORD, a feedback and a FLUSH that names the first packet after,
// the first packet at timestamp 66150 and each frame 1.5 s ahead. One that refuses NTP, as
// shairport-sync does, is asked again for PTP in a group and keeps Latency, without any of
// that.
func TestAirPlay2SessionPlays(t *testing.T) {
	t.Parallel()

	for _, test := range []struct {
		name      string
		refuseNTP int
		timing    string
		latency   time.Duration
		syncs     int
		requests  []string
	}{
		{
			"NTP", 0, "NTP", latencyNTP, 2,
			[]string{
				"SETUP", "SETUP", "SET_PARAMETER", "SET_PARAMETER", "SET_PARAMETER", "RECORD", "POST", "FLUSH",
				"SET_PARAMETER",
			},
		},
		{
			"PTP where NTP is refused", 501, "PTP", Latency, 1,
			[]string{"SETUP", "SETUP", "SETUP", "RECORD", "SET_PARAMETER"},
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			speaker := newStandIn(t, true)
			speaker.refuseNTP = test.refuseNTP
			speaker.volume = 30

			sender, err := speaker.dial(t, false)
			if err != nil {
				t.Fatal(err)
			}

			pcm := ramp(8 * packetFrames)

			sender.Write(pcm, Latency)
			speaker.wait("the audio", func() bool {
				return len(speaker.packets) == 8 && len(speaker.syncs) == test.syncs
			})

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

			if !slices.Equal(speaker.requests, test.requests) {
				t.Errorf("requests %v, want %v", speaker.requests, test.requests)
			}

			if got := speaker.params[len(speaker.params)-1]; got != "volume: -15.000000\r\n" ||
				(test.timing == "NTP") != (speaker.params[0] == "volume: -21.000000\r\n") {
				t.Errorf("volume bodies %q", speaker.params)
			}

			checkSetups(t, speaker, sender, test.timing)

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

			if sender.Latency() != test.latency {
				t.Errorf("latency %v, want %v", sender.Latency(), test.latency)
			}

			if test.timing == "NTP" {
				info := fmt.Sprintf("seq=%d;rtptime=%d", first.seq, first.stamp)
				if got := speaker.headers["FLUSH"]; got.Get("Range") != "npt=0-" || got.Get("RTP-Info") != info ||
					got.Get("Session") != "0" || first.stamp != 66150 {
					t.Errorf("flush %v, first packet seq %d stamp %d", got, first.seq, first.stamp)
				}

				progress := fmt.Sprintf("progress: 66150/66150/%d", 66150+12*60*60*44100)
				if len(speaker.params) < 3 || speaker.params[1] != progress ||
					speaker.params[2] != "mlit\x00\x00\x00\x00" || speaker.paramHeaders[2].Get("RTP-Info") != info ||
					speaker.paramHeaders[2].Get("Session") != "0" {
					t.Errorf("parameters before RECORD %q, %v", speaker.params, speaker.paramHeaders[2])
				}

				// The sync before RECORD is the stream's first; the one with the audio is not.
				checkSyncNTP(t, sender, speaker.syncs[0], first.stamp, syncFirst)
				checkSyncNTP(t, sender, speaker.syncs[1], first.stamp, 0)
			} else {
				checkSyncPTP(t, sender, speaker.syncs[0], first.stamp)
			}

			if got := speaker.resent[0]; !bytes.Equal(got[:2], []byte{0x80, 0xd6}) ||
				!bytes.Equal(got[resentHeader:], lost.raw) {
				t.Errorf("sent again % x", got[:16])
			}
		})
	}
}

// checkSetups: the session is set up as the open senders set it up, with User-Agent and the
// fields they give and no group. The first SETUP asks for NTP with the timing port; asked
// again, PTP names this sender as the timing peer instead, in a group and without those
// fields, as before. The stream is named by
// the session's id. The caller holds speaker.mu.
func checkSetups(t *testing.T, speaker *receiver, sender *Sender, timing string) {
	t.Helper()

	if agent := speaker.headers["SETUP"].Get("User-Agent"); agent != "AirPlay/550.10" {
		t.Errorf("User-Agent %q", agent)
	}

	last := len(speaker.setups) - 1
	asked, session := speaker.setups[0], speaker.setups[last-1]
	stream := speaker.setups[last]["streams"].([]any)[0].(map[string]any)

	if device, _ := asked["deviceID"].(string); len(device) != 17 || !strings.ContainsAny(device[1:2], "26AE") {
		t.Errorf("device id %q is not a local unicast address", device)
	}

	if port, _ := asked["timingPort"].(int64); asked["timingProtocol"] != "NTP" || port == 0 ||
		asked["groupUUID"] != nil || asked["sourceVersion"] != "690.7.1" || asked["osName"] != "iPhone OS" ||
		asked["name"] != "SoundTap" {
		t.Errorf("first session setup %v", asked)
	}

	_, hasPort := session["timingPort"]
	if session["timingProtocol"] != timing || (timing == "PTP") != (session["groupUUID"] != nil) ||
		(timing == "PTP") != (session["sourceVersion"] == nil) ||
		(timing == "PTP") != (session["timingPeerInfo"] != nil && !hasPort) {
		t.Errorf("session setup %v, want %s timing", session, timing)
	}

	if stream["type"] != int64(96) || stream["ct"] != int64(2) || stream["spf"] != int64(packetFrames) ||
		stream["sr"] != int64(SampleRate) || len(speaker.shk) != 32 ||
		stream["streamConnectionID"] != int64(sender.source) {
		t.Errorf("stream setup %v, session %d", stream, sender.source)
	}
}

// TestAirPlay2NTPLead: under NTP the frame being written sounds the lead from now when that
// is 1.5 s or more, and 1.5 s from now when the lead is shorter: the receiver then plays
// late, but each frame still reaches it 1.5 s before it sounds.
func TestAirPlay2NTPLead(t *testing.T) {
	t.Parallel()

	for _, test := range []struct {
		lead, sounds time.Duration
	}{
		{2 * time.Second, 2 * time.Second},
		{time.Second, latencyNTP},
	} {
		t.Run(test.lead.String(), func(t *testing.T) {
			t.Parallel()

			speaker := newStandIn(t, true)

			sender, err := speaker.dial(t, false)
			if err != nil {
				t.Fatal(err)
			}

			now := time.Now()

			sender.mu.Lock()
			sender.now = func() time.Time { return now }
			sender.mu.Unlock()

			sender.Write(ramp(packetFrames), test.lead)
			speaker.wait("the sync", func() bool { return len(speaker.syncs) == 2 })

			speaker.mu.Lock()
			defer speaker.mu.Unlock()

			// The sync with the audio, after the one before RECORD, names the frame latencyNTP
			// before the first packet, which sounds then: within a millisecond, as the sender
			// takes the wall clock through its epoch.
			want := ntp(now.Add(test.sounds - latencyNTP))
			if at := binary.BigEndian.Uint64(speaker.syncs[1][8:]); max(at, want)-min(at, want) > 1<<32/1000 {
				t.Errorf("sync time %x, want %x", at, want)
			}
		})
	}
}

// TestAirPlay2NTPTeardown: a session timed by NTP with a receiver that named no session ends
// with a TEARDOWN of session 0, as the open senders end it.
func TestAirPlay2NTPTeardown(t *testing.T) {
	t.Parallel()

	speaker := newStandIn(t, true)

	sender, err := speaker.dial(t, false)
	if err != nil {
		t.Fatal(err)
	}

	sender.Close()
	speaker.wait("the teardown", func() bool { return speaker.headers["TEARDOWN"].Get("Session") == "0" })
}

// TestAirPlay2FlushRefused: a receiver timed by NTP that answers the FLUSH with an error
// still gets the music.
func TestAirPlay2FlushRefused(t *testing.T) {
	t.Parallel()

	speaker := newStandIn(t, true)
	speaker.refuse["FLUSH"] = 501

	sender, err := speaker.dial(t, false)
	if err != nil {
		t.Fatal(err)
	}

	sender.Write(ramp(2*packetFrames), latencyNTP)
	speaker.wait("the audio", func() bool { return len(speaker.packets) == 2 })
}

// checkSyncNTP: the classic sync, 20 bytes, with flags, the time in NTP from the session's
// clock and the frame sounding then, latencyNTP before the first packet.
func checkSyncNTP(t *testing.T, sender *Sender, sync []byte, stamp uint32, flags byte) {
	t.Helper()

	if len(sync) != syncBytes || sync[0] != rtpVersion|flags || sync[1] != typeSync|rtpMarker {
		t.Fatalf("sync packet % x", sync)
	}

	if named := binary.BigEndian.Uint32(sync[4:]); named != stamp-uint32(frames(latencyNTP)) ||
		binary.BigEndian.Uint32(sync[16:]) != stamp {
		t.Errorf("sync names %d, first packet %d", named, stamp)
	}

	when := ntp(sender.epoch)
	if at := binary.BigEndian.Uint64(sync[8:]); at < when || at > when+1<<32 {
		t.Errorf("sync time %x, the session started at %x", at, when)
	}

	if sender.clockID != 0 || sender.clock != nil {
		t.Errorf("a PTP clock %x runs beside NTP", sender.clockID)
	}
}

// checkSyncPTP: 28 bytes, the first of the stream, the time in PTP nanoseconds from the clock
// the receiver follows, and the frame a quarter second ahead of the one sounding then.
func checkSyncPTP(t *testing.T, sender *Sender, sync []byte, stamp uint32) {
	t.Helper()

	if len(sync) != syncPTPBytes || sync[0] != rtpVersion|syncFirst || sync[1] != typeSyncPTP|rtpMarker {
		t.Fatalf("sync packet % x", sync)
	}

	named, next := binary.BigEndian.Uint32(sync[4:]), binary.BigEndian.Uint32(sync[16:])
	if named != stamp-uint32(frames(Latency))+ptpAnchorAhead || next-named != uint32(frames(Latency)) {
		t.Errorf("sync names %d and %d, first packet %d", named, next, stamp)
	}

	when := time.Unix(0, int64(binary.BigEndian.Uint64(sync[8:])))
	if off := when.Sub(sender.epoch); off < 0 || off > time.Second {
		t.Errorf("sync time %v after the session started", off)
	}

	if binary.BigEndian.Uint64(sync[20:]) != sender.clockID || sender.clockID == 0 {
		t.Errorf("sync clock %x, the session's %x", sync[20:], sender.clockID)
	}
}

// TestAirPlay2CloseReleases: closing a PTP session closes its clock and its event connection
// too, so neither outlives it.
func TestAirPlay2CloseReleases(t *testing.T) {
	t.Parallel()

	speaker := newStandIn(t, true)
	speaker.refuseNTP = 501

	sender, err := speaker.dial(t, false)
	if err != nil {
		t.Fatal(err)
	}

	speaker.wait("the event connection", func() bool { return speaker.events })
	sender.Close()
	speaker.wait("the clock and the events closed", func() bool { return speaker.clockClosed && speaker.eventsClosed })
}
