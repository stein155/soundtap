// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package multiroom

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/stein155/soundtap/app/internal/speaker"
)

// nowPlaying is what a speaker playing source reports.
func nowPlaying(source string) *speaker.NowPlaying {
	var np speaker.NowPlaying

	np.Source = source

	return &np
}

// The standby mark is for the group's standby only: a leave to another source, or a mark
// nobody consumed in time, must not swallow a real leave.
func TestKeepFollowIsNotLeftStale(t *testing.T) {
	t.Parallel()

	var group Group

	source := "TUNEIN" // the source changed under the mark: a real leave
	env := testEnv()
	env.NowPlaying = func(context.Context) (*speaker.NowPlaying, error) { return nowPlaying(source), nil }
	fresh := time.Now().Add(keepFollowFor).UnixNano()
	group.keep.Store(fresh)

	if group.KeepFollow(env) {
		t.Fatal("a leave to another source used the standby mark")
	}

	if group.keep.Load() != 0 {
		t.Fatal("the mark was left behind")
	}

	source = SourceStandby

	group.keep.Store(time.Now().Add(-time.Second).UnixNano())

	if group.KeepFollow(env) {
		t.Fatal("an expired mark swallowed a leave")
	}

	group.keep.Store(fresh)

	if !group.KeepFollow(env) {
		t.Fatal("the group's own standby was not kept")
	}
}

// A follower that follows its leader into standby must not stay on the leader's silent
// stream: snapclient goes back to the anchor after the switch to STANDBY, and follows the
// leader again after the switch back to MULTIROOM, in that order.
func TestLeaderStandbyRestartsSnapclientAfterTheSwitch(t *testing.T) {
	t.Parallel()

	path := t.TempDir() + "/multiroom-server"

	err := WriteFollow(path, "192.168.1.20", "lead")
	if err != nil {
		t.Fatal(err)
	}

	source, leader := SourceMultiroom, SourceStandby

	var calls []string

	env := testEnv()
	env.Path = path
	env.NowPlaying = func(context.Context) (*speaker.NowPlaying, error) { return nowPlaying(source), nil }
	env.SelectSource = func(_ context.Context, to string) error {
		source = to
		calls = append(calls, to)

		return nil
	}
	env.RestartSnapclient = func() { calls = append(calls, "restart") }
	env.PeerNow = func(context.Context, string) (speaker.NowPlaying, bool) { return *nowPlaying(leader), true }

	var group Group
	group.SyncLeaderPower(t.Context(), env)

	leader = "TUNEIN"

	group.SyncLeaderPower(t.Context(), env)

	want := []string{SourceStandby, "restart", SourceMultiroom, "restart"}
	if !slices.Equal(calls, want) {
		t.Fatalf("calls = %v, want %v", calls, want)
	}
}

// A follower in standby does not come on for a leader that follows another speaker itself
// (on MULTIROOM): a follower that was off while its leader joined another group came on
// at power-up and played nothing, or the far group a buffer late, until CheckLeader let it
// go.
func TestStandbyFollowerDoesNotJoinALeaderThatFollows(t *testing.T) {
	t.Parallel()

	path := t.TempDir() + "/multiroom-server"

	err := WriteFollow(path, "192.168.1.20", "lead")
	if err != nil {
		t.Fatal(err)
	}

	var selected []string

	env := testEnv()
	env.Path = path
	env.NowPlaying = func(context.Context) (*speaker.NowPlaying, error) { return nowPlaying(SourceStandby), nil }
	env.SelectSource = func(_ context.Context, to string) error {
		selected = append(selected, to)

		return nil
	}
	env.PeerNow = func(context.Context, string) (speaker.NowPlaying, bool) { return *nowPlaying(SourceMultiroom), true }

	var group Group
	group.SyncLeaderPower(t.Context(), env)

	if len(selected) != 0 {
		t.Fatalf("follower in standby switched to %v for a leader on MULTIROOM", selected)
	}
}

// An alarm wakes its own room only (owner, 2026-12-26). A follower parked in standby with
// its kept group does not come on for a leader that plays what its alarm started; once
// the leader plays something else, it joins as before. Half of a stereo pair is the same
// speaker as its leader and comes on with the alarm.
func TestStandbyFollowerLetsTheLeadersAlarmRingAlone(t *testing.T) {
	t.Parallel()

	for _, paired := range []bool{false, true} {
		path := t.TempDir() + "/multiroom-server"

		err := WriteFollow(path, "192.168.1.20", "lead")
		if err != nil {
			t.Fatal(err)
		}

		var selected []string

		leader := *nowPlaying("TUNEIN")
		leader.Alarm = true

		env := testEnv()
		env.Path = path
		env.NowPlaying = func(context.Context) (*speaker.NowPlaying, error) { return nowPlaying(SourceStandby), nil }
		env.SelectSource = func(_ context.Context, to string) error {
			selected = append(selected, to)

			return nil
		}
		env.PeerNow = func(context.Context, string) (speaker.NowPlaying, bool) { return leader, true }
		env.Paired = func() bool { return paired }

		var group Group
		group.SyncLeaderPower(t.Context(), env)

		if joined := len(selected) > 0; joined != paired {
			t.Fatalf("paired %v: joined the leader's alarm = %v (%v)", paired, joined, selected)
		}

		if paired {
			continue
		}

		leader.Alarm = false

		group.SyncLeaderPower(t.Context(), env)

		if len(selected) == 0 || selected[len(selected)-1] != SourceMultiroom {
			t.Fatalf("did not join the leader once its alarm was over: %v", selected)
		}
	}
}

// A speaker that moved on while its join of the first leader's group was still retrying
// must not be put into that group afterwards: the next follow, and a leave, end the
// retries of the one before.
func TestNewFollowEndsTheLeaderGroupJoinBefore(t *testing.T) {
	t.Parallel()

	var group Group

	joined := make(chan context.Context, 2)
	env := testEnv()
	env.Path = t.TempDir() + "/multiroom-server"
	env.PeerLeader = func(context.Context, string) string { return "" }
	env.JoinLeaderGroup = func(ctx context.Context, _ string) { joined <- ctx }

	for _, next := range []string{"192.168.1.21", ""} {
		_, err := group.Join(context.Background(), env, "192.168.1.20", "lead")
		if err != nil {
			t.Fatal(err)
		}

		first := <-joined
		if first.Err() != nil {
			t.Fatal("the join of the current follow was ended")
		}

		_, err = group.Join(context.Background(), env, next, "")
		if err != nil {
			t.Fatal(err)
		}

		if first.Err() == nil {
			t.Fatalf("a follow of %q left the join of the follow before it running", next)
		}

		if next != "" {
			<-joined
		}
	}

	group.WaitPeers()
}

// A leave waits for an in-flight join before removing membership.
func TestFastLeaveClearsLeaderMembership(t *testing.T) {
	t.Parallel()

	var group Group

	env := testEnv()
	env.Path = t.TempDir() + "/multiroom-server"
	env.PeerLeader = func(context.Context, string) string { return "" }
	started := make(chan struct{})
	finish := make(chan struct{})
	member := false
	env.JoinLeaderGroup = func(context.Context, string) { close(started); <-finish; member = true }
	env.LeaveLeaderGroup = func(context.Context, string) { member = false }

	_, err := group.Join(t.Context(), env, "leader", "id")
	if err != nil {
		t.Fatal(err)
	}

	<-started

	_, err = group.Join(t.Context(), env, "", "")
	if err != nil {
		t.Fatal(err)
	}

	close(finish)
	group.WaitPeers()

	if member {
		t.Fatal("leader still lists the follower")
	}
}

func TestFollowSameLeaderDoesNotRemoveMembership(t *testing.T) {
	t.Parallel()

	var group Group

	env := testEnv()
	env.Path = t.TempDir() + "/follow"
	env.PeerLeader = func(context.Context, string) string { return "" }
	leaves := make(chan string, 2)
	env.LeaveLeaderGroup = func(_ context.Context, host string) { leaves <- host }

	for range 2 {
		_, err := group.Join(t.Context(), env, "leader", "id")
		if err != nil {
			t.Fatal(err)
		}
	}

	group.WaitPeers()

	if len(leaves) != 0 {
		t.Fatal("refollow removed leader membership")
	}
}

func TestLostLeaderRemovesMembership(t *testing.T) {
	t.Parallel()

	var group Group

	env := testEnv()
	env.Path = t.TempDir() + "/follow"
	env.PeerLeader = func(context.Context, string) string { return "" }
	leaves := make(chan string, 1)
	env.LeaveLeaderGroup = func(_ context.Context, host string) { leaves <- host }

	_, err := group.Join(t.Context(), env, "leader", "id")
	if err != nil {
		t.Fatal(err)
	}

	group.leaveLostLeader(t.Context(), &env, "leader", "id", "leader gone")
	group.WaitPeers()

	select {
	case host := <-leaves:
		if host != "leader" {
			t.Fatalf("removed from %q, want leader", host)
		}
	default:
		t.Fatal("lost leader membership was not removed")
	}
}

// Only the leave to a lost leader is cut short; a normal leave waits for a slow leader.
func TestLeaveTimeoutOnlyForALostLeader(t *testing.T) {
	t.Parallel()

	var group Group

	env := testEnv()
	env.Path = t.TempDir() + "/follow"
	env.PeerLeader = func(context.Context, string) string { return "" }
	deadlines := make(chan time.Duration, 2)
	member := true
	env.LeaveLeaderGroup = func(ctx context.Context, _ string) {
		deadline, ok := ctx.Deadline()
		if !ok {
			deadlines <- 0

			time.Sleep(50 * time.Millisecond) // a slow leader

			if ctx.Err() == nil {
				member = false
			}

			return
		}

		deadlines <- time.Until(deadline)
	}

	_, err := group.Join(t.Context(), env, "leader", "id")
	if err != nil {
		t.Fatal(err)
	}

	_, err = group.Join(t.Context(), env, "", "")
	if err != nil {
		t.Fatal(err)
	}

	group.WaitPeers()

	if got := <-deadlines; got != 0 || member {
		t.Fatalf("normal leave: deadline in %v, member %v; want no deadline and dropped", got, member)
	}

	_, err = group.Join(t.Context(), env, "leader", "id")
	if err != nil {
		t.Fatal(err)
	}

	group.leaveLostLeader(t.Context(), &env, "leader", "id", "leader gone")
	group.WaitPeers()

	select {
	case got := <-deadlines:
		if got <= 0 || got > lostLeaveTimeout {
			t.Fatalf("lost-leader leave deadline in %v, want within %v", got, lostLeaveTimeout)
		}
	default:
		t.Fatal("lost-leader leave did not run")
	}
}

// A leader's late release does not supersede a follow under way: the follow begun before it
// still commits, and the release left the old leader whether or not that follow does.
func TestReleaseDoesNotSupersedeAFollowUnderWay(t *testing.T) {
	t.Parallel()

	var group Group

	env := testEnv()
	env.Path = t.TempDir() + "/multiroom-server"
	env.PeerLeader = func(context.Context, string) string { return "" }

	_, err := group.Join(context.Background(), env, "192.168.1.20", "OLD")
	if err != nil {
		t.Fatal(err)
	}

	intent := group.BeginFollow()

	following, err := group.Release(context.Background(), env, func(_, id string) bool { return id != "OLD" })
	if err != nil || following != "" {
		t.Fatalf("release = %q, %v", following, err)
	}

	_, err = group.JoinChecked(context.Background(), env, "192.168.1.21", "NEW", intent,
		func() bool { return false }, nil)
	if err != nil {
		t.Fatalf("the follow under way = %v", err)
	}

	if host, id := ReadFollow(env.Path); host != "192.168.1.21" || id != "NEW" {
		t.Fatalf("follow = %q %q", host, id)
	}

	// Once that follow has committed, the old leader's release is not for this group.
	following, err = group.Release(context.Background(), env, func(_, id string) bool { return id != "OLD" })
	if err != nil || following != "192.168.1.21" {
		t.Fatalf("a late release = %q, %v", following, err)
	}

	group.WaitPeers()
}
