// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package multiroom

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/stein155/soundtap/app/internal/atomicjson"
	"github.com/stein155/soundtap/app/internal/safego"
	"github.com/stein155/soundtap/app/internal/speaker"
)

// The two sources a follow moves between.
const (
	SourceMultiroom = "MULTIROOM"
	SourceStandby   = "STANDBY"
)

// Env is how a Group reaches the rest of the speaker, as it is wired at the moment of
// the call. A nil func is a part this speaker does not have.
type Env struct {
	Log *slog.Logger
	// Path is the follow file; "" means no settings directory.
	Path string
	// NowPlaying is nil without a speaker backend.
	NowPlaying        func(context.Context) (*speaker.NowPlaying, error)
	SelectSource      func(context.Context, string) error
	SourceChanging    func(string)
	RestartSnapclient func()
	LeaderLive        func(bool)
	LeaderNow         func(speaker.NowPlaying)
	// Nudge is nil without an event hub.
	Nudge    func()
	DeviceIP func(id string) string
	// AnswersAsAnother reports whether the speaker at host answers as another speaker than
	// id, or not at all; nil without a registry.
	AnswersAsAnother func(ctx context.Context, host, id string) bool
	// The calls to other speakers.
	PeerLeader      func(ctx context.Context, host string) string
	PeerNow         func(ctx context.Context, host string) (speaker.NowPlaying, bool)
	LeaderReachable func(ctx context.Context, host string) bool
	// Offline reports a speaker without a LAN address of its own, which reaches no other
	// speaker; nil where that is not known.
	Offline func(context.Context) bool
	// FollowerPeers is the API base URL of every speaker following this one.
	FollowerPeers func(context.Context) []string
	// StepPeerVolume sets one follower delta further than from (read first when not
	// known), clamped, and returns the unclamped level.
	StepPeerVolume func(ctx context.Context, base string, delta, from int, known bool) (int, error)
	// ReleasePeer tells one follower to stop following.
	ReleasePeer func(ctx context.Context, base string) error
	// JoinLeaderGroup asks the leader at host to take this speaker's snapclient into its
	// Snapcast group; nil without a snapclient.
	// ctx ends when the follow it was started for changes.
	JoinLeaderGroup  func(ctx context.Context, host string)
	LeaveLeaderGroup func(ctx context.Context, host string)
	// PeerTimeout bounds one call to a peer.
	PeerTimeout time.Duration
	// Snapcast is this speaker's snapserver, LocalID its own snapclient (members.go).
	Snapcast Backend
	LocalID  string
	// WantAnchor starts this speaker's own snapclient, the group anchor, and keeps it
	// running for AnchorHold (anchor.go); nil where it is not parked.
	WantAnchor func()
	// Active turns the multiroom tap on or off; nil when not wired. ActivePath is the
	// marker that keeps it on across a restart, "" for none.
	Active     func(bool)
	ActivePath string
	// Downstream asks the follower at ip how long its audio chain is, in ms (watch.go).
	Downstream func(ctx context.Context, ip string) (int, error)
	// LeaderTrim is how much earlier than its delay alone puts them the followers must
	// play to sound with this speaker: the part of the leader's delay its 20 ms blocks
	// cannot hold. nil counts as zero.
	LeaderTrim func() time.Duration
	// Serve says, on every watch tick, whether this speaker leads (HasListener) or keeps a
	// device the owner added (KeepsFindable): only then is it findable and reachable for
	// other Snapcast devices on the LAN (its _snapcast._tcp announcement and the stream
	// port). nil when not wired.
	Serve func(ctx context.Context, leads bool)
	// Paired says this speaker is half of a stereo pair, the same speaker as its leader:
	// it comes on with the leader's alarm too. nil counts as false.
	Paired func() bool
}

// Group is this speaker's place in a multiroom group: whom it follows, and the one lock
// every change of that takes. Its zero value is ready to use.
type Group struct {
	// mu makes a change of whom this speaker follows, with its snapclient restart and
	// source switch, one step: a slow WatchLeader check acts only if the follow it
	// checked is still the current one.
	mu sync.Mutex
	// intent invalidates a delayed follow when another change takes precedence.
	intent uint64
	// keep is the deadline (unix nanos) of the standby SyncLeaderPower is entering, 0
	// for none, see KeepFollow.
	keep atomic.Int64
	// leaderKey is the follow (host and id) CheckLeader counted its failures against.
	leaderKey string

	// volSync coalesces the follower volume steps (followers.go).
	volSync volumeSync
	// peerJobs tracks the best-effort calls to followers (followers.go), so a test can
	// wait for them instead of sleeping.
	peerJobs sync.WaitGroup
	// joinCancel ends the JoinLeaderGroup call of the follow before this one; mu guards it.
	joinCancel context.CancelFunc
	joinDone   <-chan struct{}
	// members makes SetMember's read-group/write-clients one step (members.go).
	members sync.Mutex
	// anchorWait replaces the package's anchorWait when set; a test shortens it.
	anchorWait time.Duration
}

// ReadFollow is whom this speaker follows: the leader's address and device id, "" when
// unknown. Both live in one file, address on the first line and id on the second, so one
// write changes them together: a power cut can never leave one leader's address with
// another's id.
func ReadFollow(path string) (string, string) {
	if path == "" {
		return "", ""
	}

	data, _ := os.ReadFile(path)
	host, deviceID, _ := strings.Cut(strings.TrimSpace(string(data)), "\n")

	return strings.TrimSpace(host), strings.TrimSpace(deviceID)
}

// WriteFollow writes the leader's address and id, or with an empty host removes the
// file. snapclient is pointed at the first line only; the id is for CheckLeader. Only
// Group calls it outside tests, under its lock.
func WriteFollow(path, host, deviceID string) error {
	if host == "" {
		err := atomicjson.Remove(path)
		if err != nil {
			return fmt.Errorf("remove follow: %w", err)
		}

		return nil
	}

	err := atomicjson.WriteFile(path, []byte(host+"\n"+deviceID+"\n"), stateFileMode)
	if err != nil {
		return fmt.Errorf("write follow: %w", err)
	}

	return nil
}

// stateFileMode is the mode of the follow file and the multiroom marker.
const stateFileMode = 0o600

// Bounds of the calls this package makes.
const (
	// localCallTimeout bounds one call to this speaker's own snapserver or source switch.
	localCallTimeout = 5 * time.Second
	// leaderNowTimeout bounds one ask of what the leader plays.
	leaderNowTimeout = 4 * time.Second
)

// The steps of Join that can fail, so the caller can tell them apart.
var (
	ErrWrite   = errors.New("follow speaker failed")
	ErrUndo    = errors.New("undo follow failed")
	ErrChained = errors.New("that speaker follows another; group with its leader")
	ErrSelect  = errors.New("select multiroom source failed")
)

// JoinError is a failed step of Join, SetVolume or SetMember: Step is one of the Err
// values above or in members.go, Err the cause, nil for a refusal such as ErrChained.
type JoinError struct {
	Step error
	Err  error
}

func (e *JoinError) Error() string {
	if e.Err == nil {
		return e.Step.Error()
	}

	return e.Step.Error() + ": " + e.Err.Error()
}

func (e *JoinError) Unwrap() []error { return []error{e.Step, e.Err} }

// BeginFollow orders an API follow against later follow and leave operations.
func (g *Group) BeginFollow() uint64 {
	g.mu.Lock()
	defer g.mu.Unlock()

	g.intent++

	return g.intent
}

// WithRoleLock serializes a listener's arrival with a change of this speaker's role.
func (g *Group) WithRoleLock(fn func()) {
	g.mu.Lock()
	defer g.mu.Unlock()

	fn()
}

var (
	ErrSuperseded = errors.New("follow superseded by a later operation")
	ErrLeading    = errors.New("this speaker leads a group; ungroup it first")
)

// JoinChecked rejects a delayed follow or one that became a leader while waiting. joined,
// when not nil, runs after a successful join under the same role lock, so what it clears
// cannot be a listener that arrived after a later leave.
//
//nolint:gocritic // exported; web passes Env by value
func (g *Group) JoinChecked(
	ctx context.Context, env Env, host, deviceID string, intent uint64, leads func() bool, joined func(),
) (string, error) {
	g.mu.Lock()
	defer g.mu.Unlock()

	err := ctx.Err()
	if err != nil {
		return "", fmt.Errorf("follow timed out: %w", err)
	}

	if g.intent != intent {
		return "", ErrSuperseded
	}

	if host != "" && leads() {
		return "", ErrLeading
	}

	prevHost, err := g.joinLocked(ctx, env, host, deviceID)
	if err == nil && joined != nil {
		joined()
	}

	return prevHost, err
}

// Release is a leader's release of this speaker: it leaves the group, as Join with an empty
// host does, unless stays, asked under the lock with the follow as it is stored, says the
// speaker belongs elsewhere by now. It returns whom the speaker follows after it. Unlike
// any other leave it does not supersede a follow under way: one that commits replaces that
// leader anyway, and one that fails leaves the speaker released.
//
//nolint:gocritic // exported; web passes Env by value
func (g *Group) Release(ctx context.Context, env Env, stays func(host, deviceID string) bool) (string, error) {
	g.mu.Lock()
	defer g.mu.Unlock()

	host, deviceID := ReadFollow(env.Path)
	if stays(host, deviceID) {
		return host, nil
	}

	intent := g.intent
	_, err := g.joinLocked(ctx, env, "", "")
	g.intent = intent // joinLocked's endJoin would supersede a follow under way

	return "", err
}

// Join makes this speaker follow host (deviceID is the leader's, "" if unknown), or
// with an empty host puts it back on its own, and returns whom it followed before. The
// caller has already checked that host may be followed.
//
//nolint:gocritic // exported; web passes Env by value
func (g *Group) Join(ctx context.Context, env Env, host, deviceID string) (string, error) {
	g.mu.Lock()
	defer g.mu.Unlock()

	return g.joinLocked(ctx, env, host, deviceID)
}

//nolint:gocritic,funcorder // shared internal helper for Join and JoinChecked
func (g *Group) joinLocked(ctx context.Context, env Env, host, deviceID string) (string, error) {
	prevHost, prevID := ReadFollow(env.Path)

	g.endJoin()

	err := WriteFollow(env.Path, host, deviceID)
	if err != nil {
		return prevHost, &JoinError{ErrWrite, err}
	}
	// The peer check before Join and this write are not one step: two speakers grouping
	// with each other at once both read "follows nobody" and both commit. Asking again now
	// that ours is written means whichever commits last sees the other's follow and backs out.
	if host != "" && env.PeerLeader(ctx, host) != "" {
		err = WriteFollow(env.Path, prevHost, prevID)
		if err != nil {
			return prevHost, &JoinError{ErrUndo, err}
		}

		return prevHost, &JoinError{ErrChained, nil}
	}

	if prevHost != host {
		//nolint:contextcheck // cleanup must outlive the request that initiated the leave
		g.leaveLeader(&env, prevHost, 0)
	}

	// The source switch comes first, as on a local start: the old source stops and the
	// follower's hold closes before the leader's stream can reach the bus.
	err = selectFollowSource(ctx, &env, host)
	// The supervisor restarts the wrapper, which reads the file again. Killing the client
	// is the whole handover; nothing here waits for it, because the speaker answering this
	// request is the one whose audio is about to change.
	if env.RestartSnapclient != nil {
		env.RestartSnapclient()
	}

	if err != nil {
		return prevHost, &JoinError{ErrSelect, err}
	}
	// snapserver remembers each client's group and mute: a speaker once taken out of the
	// leader's group comes back to it muted and plays silence. Every follow, an
	// invite's too, comes through here; the call to the leader is best effort.
	if host != "" && env.JoinLeaderGroup != nil {
		var joinCtx context.Context

		joinCtx, g.joinCancel = context.WithCancel(context.WithoutCancel(ctx))

		g.queueLeader(func() { env.JoinLeaderGroup(joinCtx, host) })
	}

	return prevHost, nil
}

// selectFollowSource: following means this speaker plays what arrives on the bus, so it
// needs a source the arbiter will grant the card to; leaving means it stops.
func selectFollowSource(ctx context.Context, env *Env, host string) error {
	source := SourceMultiroom
	if host == "" {
		source = SourceStandby
	}
	// What setUserSource does before a switch: stop the previous source and drop its
	// queued audio, so it ends in the Mixer's underrun fade.
	if env.SourceChanging != nil {
		env.SourceChanging(source)
	}

	if env.SelectSource == nil {
		return nil
	}

	ctx, cancel := context.WithTimeout(ctx, localCallTimeout)
	defer cancel()

	return env.SelectSource(ctx, source)
}

// keepFollowFor is how long a standby marked by SyncLeaderPower may take to show up as
// a source change. A mark nobody consumed (the source changed under it) dies after this,
// instead of swallowing a later real leave.
const keepFollowFor = 2 * time.Second

// KeepFollow reports, once, whether the leave from MULTIROOM now happening is the standby
// the group asked for (SyncLeaderPower), so it must not end the follow. A leave to any
// other source, or a mark gone stale, is a real leave; the mark is used up either way.
//
//nolint:gocritic // exported; web passes Env by value
func (g *Group) KeepFollow(env Env) bool {
	until := g.keep.Swap(0)
	if until <= time.Now().UnixNano() || env.NowPlaying == nil {
		return false
	}

	np, err := env.NowPlaying(context.Background())

	return err == nil && np != nil && np.Source == SourceStandby
}

// LeaveFollow ends the follow of host and deviceID after the source left MULTIROOM. It writes
// under the lock like every other change of the follow, and only ends that one follow: a
// late leave never removes a follow written since, nor one the speaker went back to
// MULTIROOM with.
//
//nolint:gocritic // exported; web passes Env by value
func (g *Group) LeaveFollow(env Env, host, deviceID string) {
	if g.KeepFollow(env) || host == "" {
		return // the leader went to standby: so does this follower, still in the group
	}

	g.mu.Lock()
	defer g.mu.Unlock()

	if h, i := ReadFollow(env.Path); h != host || i != deviceID {
		return
	}

	if env.NowPlaying != nil {
		np, err := env.NowPlaying(context.Background())
		if err == nil && np != nil && np.Source == SourceMultiroom {
			return
		}
	}

	g.endJoin()

	err := WriteFollow(env.Path, "", "")
	if err != nil {
		env.Log.Warn("multiroom: could not leave the group", "err", err)

		return
	}

	g.leaveLeader(&env, host, 0)

	if env.RestartSnapclient != nil {
		env.RestartSnapclient()
	}
}

// SyncLeaderPower runs one WatchLeaderPower tick. Like CheckLeader, it asks the leader
// without the lock and acts under it only if the follow is still the one asked, so a late
// answer never overrules leaving the group or picking another leader.
//
//nolint:gocritic // exported; web passes Env by value
func (g *Group) SyncLeaderPower(ctx context.Context, env Env) {
	host, deviceID := ReadFollow(env.Path)
	if host == "" || env.SelectSource == nil || env.NowPlaying == nil {
		return
	}

	ctx, cancel := context.WithTimeout(ctx, leaderNowTimeout)
	defer cancel()

	leader, ok := env.PeerNow(ctx, host)
	if env.LeaderLive != nil {
		env.LeaderLive(ok)
	}

	if !ok {
		return // leaving the group is CheckLeader's business
	}

	g.mu.Lock()
	defer g.mu.Unlock()

	if h, i := ReadFollow(env.Path); h != host || i != deviceID {
		return
	}

	np, err := env.NowPlaying(ctx)
	if err != nil || np == nil {
		return
	}

	if g.matchLeader(ctx, &env, np.Source, &leader, host) && env.Nudge != nil {
		env.Nudge()
	}
}

// LeaderGiveUp is how many failed checks in a row (one per WatchLeader tick) a follower
// waits before it stops following: at 30 s a tick, five minutes. A check whose leader
// still answers its API does not count.
const LeaderGiveUp = 10

// CheckLeader runs one WatchLeader tick and returns the failure count for the next. The
// count belongs to the follow it was made against and starts over when the user picks
// another leader. Reachability is checked without the lock, since it can take seconds;
// anything it leads to is done under the lock and only if the follow is still the one
// that was checked, so a follow chosen meanwhile is never undone by a stale verdict.
//
//nolint:gocritic // exported; web passes Env by value
func (g *Group) CheckLeader(ctx context.Context, env Env, fails int) int {
	host, deviceID := ReadFollow(env.Path)
	if key := host + "\x00" + deviceID; key != g.leaderKey {
		g.leaderKey, fails = key, 0
	}

	if host == "" {
		return 0
	}

	// Without a network of its own (a router restarting, Wi-Fi gone) this speaker reaches no
	// one, and that says nothing of the leader: the count waits until the network is back.
	if env.Offline != nil && env.Offline(ctx) {
		return fails
	}

	moved := movedTo(&env, host, deviceID)

	if env.LeaderReachable(ctx, host) {
		// After a renumbering another speaker can hold the leader's old address, and it
		// answers there. Only when it answers as another speaker is the registry's address
		// followed: a registry that has not caught up yet must not take the follower from
		// a leader that answers at host.
		if moved != "" && env.AnswersAsAnother != nil && env.AnswersAsAnother(ctx, host, deviceID) &&
			env.LeaderReachable(ctx, moved) {
			return g.followMovedLeader(&env, host, deviceID, moved, fails)
		}

		return g.unlessLeaderFollows(ctx, &env, host, deviceID, 0)
	}

	if moved != "" && env.LeaderReachable(ctx, moved) {
		return g.followMovedLeader(&env, host, deviceID, moved, fails)
	}

	// The leader is up and only its snapserver is not: its supervisor brings that back,
	// waiting up to a minute between crashes. Counting those minutes broke the group of a
	// leader whose snapserver kept crashing for five (2026-12-03), with the leader there
	// all along. A leader the registry places elsewhere is not the speaker answering here.
	if moved == "" && leaderAnswers(ctx, &env, host) {
		return g.unlessLeaderFollows(ctx, &env, host, deviceID, fails)
	}

	if fails+1 < LeaderGiveUp {
		return fails + 1
	}

	g.leaveLostLeader(ctx, &env, host, deviceID, "leader gone")

	return 0
}

// unlessLeaderFollows returns fails while the leader follows nobody. A leader that follows
// another speaker now leads no group, and this speaker leaves it: a follower that was off for
// longer than the leader holds its ask (listenHold) does not count as one, so the leader could
// join another group meanwhile. Back on, the follower kept a leader whose own stream it no
// longer gets, silent on MULTIROOM for good. A leader that does not say counts as following
// nobody.
func (g *Group) unlessLeaderFollows(ctx context.Context, env *Env, host, deviceID string, fails int) int {
	if env.PeerLeader == nil {
		return fails
	}

	leader := env.PeerLeader(ctx, host)
	if leader == "" {
		return fails
	}

	g.leaveLostLeader(ctx, env, host, deviceID, "leader follows "+leader)

	return 0
}

// movedTo is the address the registry places the leader with deviceID at, "" when it
// knows none or places it at host.
func movedTo(env *Env, host, deviceID string) string {
	if deviceID == "" || env.DeviceIP == nil {
		return ""
	}

	if ip := env.DeviceIP(deviceID); ip != host {
		return ip
	}

	return ""
}

// leaderAnswers reports whether the speaker at host answers what it plays.
func leaderAnswers(ctx context.Context, env *Env, host string) bool {
	if env.PeerNow == nil {
		return false
	}

	ctx, cancel := context.WithTimeout(ctx, leaderNowTimeout)
	defer cancel()

	_, ok := env.PeerNow(ctx, host)

	return ok
}

// matchLeader brings a follower on source in line with what the leader is doing, and says
// whether that changed anything.
func (g *Group) matchLeader(
	ctx context.Context, env *Env, source string, leader *speaker.NowPlaying, host string,
) bool {
	leaderOn := leader.Source != SourceStandby
	switch {
	case source == SourceMultiroom && !leaderOn:
		// Standby makes the arbiter drop the follow (a follower that picks another
		// source leaves the group); this standby is the group's, so it stays.
		g.keep.Store(time.Now().Add(keepFollowFor).UnixNano())

		err := env.SelectSource(ctx, SourceStandby)
		if err != nil {
			g.keep.Store(0)
			env.Log.Warn("multiroom: standby with the leader failed", "err", err)

			return false
		}

		env.Log.Info("multiroom: leader in standby; following it there", "leader", host)
		// Off MULTIROOM snapclient goes back to the silent anchor: left on the leader, it
		// kept the whole chain writing the leader's silence into the bus.
		restartSnapclient(env)

		return true
	case source == SourceMultiroom:
		if env.LeaderNow != nil {
			env.LeaderNow(*leader)
		}
	case source == SourceStandby && leaderOn && leader.Source != SourceMultiroom &&
		(!leader.Alarm || env.Paired != nil && env.Paired()):
		// A leader on MULTIROOM follows another speaker itself: joining it played nothing,
		// or that group a buffer late, until CheckLeader let it go. A leader's alarm wakes
		// its own room only (ADR 0147): half of a stereo pair is that room too.
		err := env.SelectSource(ctx, SourceMultiroom)
		if err != nil {
			env.Log.Warn("multiroom: joining the playing leader failed", "err", err)

			return false
		}

		env.Log.Info("multiroom: leader playing; joined", "leader", host)
		// After the source switch, as in Join: back on MULTIROOM, snapclient follows
		// the leader again.
		restartSnapclient(env)

		return true
	default:
		// Already in line with the leader.
	}

	return false
}

// followMovedLeader points the follow of host at the leader's new address newIP and returns the
// failure count for the next tick.
func (g *Group) followMovedLeader(env *Env, host, deviceID, newIP string, fails int) int {
	g.mu.Lock()
	defer g.mu.Unlock()

	if h, i := ReadFollow(env.Path); h != host || i != deviceID {
		return 0
	}

	g.endJoin()

	err := WriteFollow(env.Path, newIP, deviceID)
	if err != nil {
		env.Log.Warn("multiroom: could not follow the leader's new address", "err", err)

		return fails + 1
	}

	g.leaderKey = newIP + "\x00" + deviceID
	env.Log.Info("multiroom: leader moved", "from", host, "to", newIP)

	if env.RestartSnapclient != nil {
		env.RestartSnapclient()
	}

	return 0
}

// leaveLostLeader leaves the group of a leader that stopped answering, or that follows
// another speaker now (why says which), and goes to standby.
func (g *Group) leaveLostLeader(ctx context.Context, env *Env, host, id, why string) {
	g.mu.Lock()
	defer g.mu.Unlock()

	if h, i := ReadFollow(env.Path); h != host || i != id {
		return
	}

	env.Log.Warn("multiroom: leaving the group", "leader", host, "why", why)

	g.endJoin()

	err := WriteFollow(env.Path, "", "")
	if err != nil {
		env.Log.Warn("multiroom: could not leave the group", "err", err)

		return
	}

	//nolint:contextcheck // cleanup must outlive the watchdog request
	g.leaveLeader(env, host, lostLeaveTimeout)

	if env.RestartSnapclient != nil {
		env.RestartSnapclient()
	}

	if env.SelectSource != nil {
		sctx, cancel := context.WithTimeout(ctx, localCallTimeout)
		defer cancel()

		err := env.SelectSource(sctx, SourceStandby)
		if err != nil {
			env.Log.Warn("multiroom: standby after leaving failed", "err", err)
		}
	}

	if env.Nudge != nil {
		env.Nudge()
	}
}

func restartSnapclient(env *Env) {
	if env.RestartSnapclient != nil {
		env.RestartSnapclient()
	}
}

// endJoin stops the retries of the last follow's call to its leader: a speaker that moved
// on must not be put into the group it left. The caller holds g.mu.
func (g *Group) endJoin() {
	g.intent++
	if g.joinCancel != nil {
		g.joinCancel()
		g.joinCancel = nil
	}
}

// queueLeader orders membership changes across rapid follow and leave operations.
// Caller holds g.mu.
func (g *Group) queueLeader(job func()) {
	previous := g.joinDone
	done := make(chan struct{})
	g.joinDone = done
	g.peerJobs.Add(1)
	safego.Go("multiroom.leaderMembership", func() {
		defer g.peerJobs.Done()
		defer close(done)

		if previous != nil {
			<-previous
		}

		job()
	})
}

// lostLeaveTimeout bounds the leave to a leader that stopped answering, so it does not
// hold up the follow queue for a full peer timeout. A leave to a leader that answers keeps
// the peer timeout: the leader may need longer to update its group.
const lostLeaveTimeout = 3 * time.Second

// leaveLeader queues the leave from host; a timeout above zero bounds it.
func (g *Group) leaveLeader(env *Env, host string, timeout time.Duration) {
	if host != "" && env.LeaveLeaderGroup != nil {
		g.queueLeader(func() {
			ctx, cancel := context.Background(), context.CancelFunc(func() {})
			if timeout > 0 {
				ctx, cancel = context.WithTimeout(ctx, timeout)
			}
			defer cancel()

			env.LeaveLeaderGroup(ctx, host)
		})
	}
}
