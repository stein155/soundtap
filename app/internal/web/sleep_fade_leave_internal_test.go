// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package web

import (
	"context"
	"net/http"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stein155/soundtap/app/internal/settings"
	"github.com/stein155/soundtap/app/internal/snapcast"
)

// leavingMultiroom is the group fixture's snapserver, whose follower A can leave: its
// snapclient no longer connected. With blip, A is shown not connected for one read only.
type leavingMultiroom struct {
	*fakeMultiroom

	left, blip atomic.Bool
}

func (l *leavingMultiroom) GetStatus(context.Context) (snapcast.Status, error) {
	client := func(id string, connected bool) snapcast.ClientInfo {
		var c snapcast.ClientInfo

		c.ID, c.Connected = id, connected

		return c
	}

	connectedA := !l.left.Load() && !l.blip.CompareAndSwap(true, false)

	return snapcast.Status{Groups: []snapcast.Group{
		{ID: "g1", Clients: []snapcast.ClientInfo{
			client("soundtap-SELF", true), client("soundtap-SN-A", connectedA),
		}},
		{ID: "g2", Clients: []snapcast.ClientInfo{client("soundtap-SN-B", true)}},
	}}, nil
}

// A follower that leaves the group during the fade plays on by itself: it is no longer
// turned down, and it gets its level back at once, not after the leader's standby. The
// followers that stay fade on.
func TestSleepTimerFadeLetsALeavingFollowerGo(t *testing.T) {
	t.Parallel()

	fixture := groupServer(t, settings.Multiroom{DissolveGroups: false, SyncVolume: false})
	srv, spk, followerA, followerB := fixture.srv, fixture.spk, fixture.followerA, fixture.followerB
	srv.sleepUnit, srv.sleepFadeLen = 4*time.Second, 3*time.Second

	snap := &leavingMultiroom{fakeMultiroom: new(fakeMultiroom)}

	srv.ReconfigureForTest(func(o *Options) { o.Multiroom.Backend = snap })

	playStation(t, spk)
	radioDo(t, srv.Handler(), http.MethodPost, "/api/sleep", `{"minutes":1}`)

	eventually(t, "follower A fading", func() bool {
		v, _, _ := followerA.snapshot()

		return v < 50
	})
	snap.left.Store(true)

	eventually(t, "follower A given its level back while the leader still plays", func() bool {
		v, _, _ := followerA.snapshot()

		return v == 50 && !spk.IsStandby()
	})
	eventually(t, "follower B still fading", func() bool {
		v, _, _ := followerB.snapshot()

		return v < 80
	})
	eventually(t, "standby", spk.IsStandby)
	srv.group.WaitPeers()

	if v, _, _ := followerA.snapshot(); v != 50 {
		t.Fatalf("follower A at %d after the timer, want its own 50", v)
	}
}

// A follower that snapserver shows as not connected for one step only, a snapclient
// reconnecting after a network hiccup, stays in the fade: it is not turned back up.
func TestSleepTimerFadeKeepsAFollowerThatReconnects(t *testing.T) {
	t.Parallel()

	fixture := groupServer(t, settings.Multiroom{DissolveGroups: false, SyncVolume: false})
	srv, spk, followerA := fixture.srv, fixture.spk, fixture.followerA
	srv.sleepUnit, srv.sleepFadeLen = 4*time.Second, 3*time.Second

	snap := &leavingMultiroom{fakeMultiroom: new(fakeMultiroom)}

	srv.ReconfigureForTest(func(o *Options) { o.Multiroom.Backend = snap })

	playStation(t, spk)
	radioDo(t, srv.Handler(), http.MethodPost, "/api/sleep", `{"minutes":1}`)

	eventually(t, "follower A fading", func() bool {
		v, _, _ := followerA.snapshot()

		return v < 45
	})

	low, _, _ := followerA.snapshot()

	snap.blip.Store(true)
	eventually(t, "a step that saw A not connected", func() bool { return !snap.blip.Load() })

	for !spk.IsStandby() {
		v, _, _ := followerA.snapshot()
		if v > low && !spk.IsStandby() { // the level given back after standby is no step
			t.Fatalf("follower A went back up from %d to %d during the fade", low, v)
		}

		low = v

		time.Sleep(5 * time.Millisecond)
	}
}
