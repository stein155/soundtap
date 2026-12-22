// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package multiroom

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stein155/soundtap/app/internal/snapcast"
)

// volumeFake is a snapserver that records the last SetVolume.
type volumeFake struct {
	Backend

	id     string
	volume snapcast.Volume
}

func (f *volumeFake) SetVolume(_ context.Context, id string, volume snapcast.Volume) error {
	f.id, f.volume = id, volume

	return nil
}

// The anchor -- this speaker's own client -- is muted so snapserver stops streaming the
// mix to it, and the other clients are left alone.
func TestMuteAnchorMutesOnlyTheLocalClient(t *testing.T) {
	t.Parallel()

	client := func(id string, percent int, muted bool) snapcast.ClientInfo {
		info := snapClient(id, true)
		info.Config.Volume = snapcast.Volume{Percent: percent, Muted: muted}

		return info
	}
	status := func(anchorMuted bool) snapcast.Status {
		return snapcast.Status{Groups: []snapcast.Group{{ID: "g", Clients: []snapcast.ClientInfo{
			client("local", 20, anchorMuted), client("peer", 30, false),
		}}}}
	}
	fake := &volumeFake{Backend: nil, id: "", volume: snapcast.Volume{Percent: 0, Muted: false}}
	env := testEnv()
	env.Snapcast, env.LocalID = fake, "local"
	MuteAnchor(context.Background(), &env, status(false))

	if fake.id != "local" || !fake.volume.Muted || fake.volume.Percent != 20 {
		t.Fatalf("SetVolume(%q, %+v), want local muted at 20", fake.id, fake.volume)
	}

	fake.id = ""

	MuteAnchor(context.Background(), &env, status(true))

	if fake.id != "" {
		t.Fatalf("an already muted anchor was set again: %q", fake.id)
	}
}

// A follower whose snapclient is streaming from the leader must not dial the leader to
// check on it: each dial is an error line in the leader's snapserver log.
func TestStreamingFromReadsTheConnectionTable(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()

	table := "  sl  local_address rem_address   st tx_queue rx_queue tr tm->when retrnsmt   uid  timeout inode\n" +
		"   0: 00000000:0050 00000000:0000 0A 00000000:00000000 00:00000000 00000000     0        0 1 1\n" +
		"   1: 870200C0:B2C4 7E0200C0:06A8 01 00000000:00000000 00:00000000 00000000     0        0 2 1\n" +
		"   2: 870200C0:B2C6 810200C0:06A8 06 00000000:00000000 00:00000000 00000000     0        0 3 1\n"
	// 2001:db8::7 and, from an IPv6 socket, the IPv4 peer 192.0.2.140 as ::ffff:192.0.2.140.
	table6 := "  sl  local_address                         remote_address                        st\n" +
		"   0: 00000000000000000000000000000000:0050 00000000000000000000000000000000:0000 0A\n" +
		"   1: B80D0120000000000000000001000000:B2C4 B80D0120000000000000000007000000:06A8 01\n" +
		"   2: 0000000000000000FFFF0000870200C0:B2C6 0000000000000000FFFF00008C0200C0:06A8 01\n"

	for name, body := range map[string]string{"tcp": table, "tcp6": table6} {
		err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644)
		if err != nil {
			t.Fatal(err)
		}
	}

	for host, want := range map[string]bool{
		"192.0.2.126":  true,  // established to :1704
		"192.0.2.129":  false, // TIME_WAIT only
		"192.0.2.135":  false, // no connection
		"192.0.2.140":  true,  // established from an IPv6 socket
		"2001:db8::7":  true,  // established over IPv6
		"2001:db8::8":  false, // no connection
		"keuken.local": false, // not an address: dial instead
	} {
		if got := streamingFrom(dir, host); got != want {
			t.Errorf("streamingFrom(%s) = %v, want %v", host, got, want)
		}
	}
}

// The leader's residual goes on the follower's chain, rounded to the ms, and a latency
// never goes below zero.
func TestFollowerLatencyAddsTheLeadersTrim(t *testing.T) {
	t.Parallel()

	for _, step := range []struct {
		downstream int
		trim       time.Duration
		want       int
	}{
		{downstream: 300, trim: 0, want: 300},
		{downstream: 300, trim: 18400 * time.Microsecond, want: 318},
		{downstream: 300, trim: 18600 * time.Microsecond, want: 319},
		{downstream: 300, trim: -25 * time.Millisecond, want: 275},
		{downstream: 10, trim: -40 * time.Millisecond, want: 0},
	} {
		if got := FollowerLatency(step.downstream, step.trim); got != step.want {
			t.Errorf("FollowerLatency(%d, %v) = %d, want %d", step.downstream, step.trim, got, step.want)
		}
	}
}

// An offset of LatencyStep or more is taken at once; a smaller one of latencyWalk or more
// is walked off a millisecond per tick, which snapclient takes without a hard sync; less
// is left alone.
func TestNextLatencyWalksSmallOffsets(t *testing.T) {
	t.Parallel()

	for _, step := range []struct {
		current, want, next int
		change              bool
	}{
		{current: 380, want: 380, next: 380, change: false},
		{current: 380, want: 382, next: 380, change: false},
		{current: 380, want: 378, next: 380, change: false},
		{current: 380, want: 383, next: 381, change: true},
		{current: 380, want: 389, next: 381, change: true},
		{current: 380, want: 371, next: 379, change: true},
		{current: 380, want: 390, next: 390, change: true},
		{current: 380, want: 370, next: 370, change: true},
		{current: 0, want: 377, next: 377, change: true},
	} {
		next, change := NextLatency(step.current, step.want)
		if next != step.next || change != step.change {
			t.Errorf("NextLatency(%d, %d) = %d, %t, want %d, %t",
				step.current, step.want, next, change, step.next, step.change)
		}
	}

	// A drift of 3 ms a minute, at the 3 s tick, never reaches a jump.
	current, want := 380, 380.0
	for tick := range 20 * 60 / 3 {
		want -= 3.0 / 20
		next, _ := NextLatency(current, int(want))

		if next-current >= LatencyStep || current-next >= LatencyStep {
			t.Fatalf("tick %d: drift jumped the latency from %d to %d", tick, current, next)
		}

		current = next
	}

	if current > int(want)+latencyWalk {
		t.Fatalf("after 20 minutes of drift the latency is %d, want within %d of %d", current, latencyWalk, int(want))
	}
}
