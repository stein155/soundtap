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
// snapclient no longer connected.
type leavingMultiroom struct {
	*fakeMultiroom

	left atomic.Bool
}

func (l *leavingMultiroom) GetStatus(context.Context) (snapcast.Status, error) {
	client := func(id string, connected bool) snapcast.ClientInfo {
		var c snapcast.ClientInfo

		c.ID, c.Connected = id, connected

		return c
	}

	return snapcast.Status{Groups: []snapcast.Group{
		{ID: "g1", Clients: []snapcast.ClientInfo{
			client("soundtap-SELF", true), client("soundtap-SN-A", !l.left.Load()),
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
