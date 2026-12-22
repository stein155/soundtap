// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package main

import (
	"log/slog"
	"math/rand/v2"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stein155/soundtap/app/internal/multiroom"
)

func TestAlsaDelayReadsTheRing(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	write := func(name, text string) {
		err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o644)
		if err != nil {
			t.Fatal(err)
		}
	}
	write("status", "state: RUNNING\nhw_ptr      : 23912818\nappl_ptr    : 23925000\ndelay       : 14062\n")
	write("hw_params", "access: RW_INTERLEAVED\nrate: 46875 (46875/1)\nbuffer_size: 15000\n")

	if got := alsaDelay(dir); got != 299989333*time.Nanosecond {
		t.Fatalf("alsaDelay = %v, want 14062 frames at 46875 Hz", got)
	}

	write("status", "closed\n")

	if got := alsaDelay(dir); got != 0 {
		t.Fatalf("a closed card has no delay, got %v", got)
	}
}

// Numbers measured on the WLA leading the ST10 and ST20, 2026-10-09: 320 ms in aplay's
// pipe and 265 ms in the ring, 270 ms waiting for snapserver.
func TestLeaderDelayFillsUpToSnapcastsBuffer(t *testing.T) {
	t.Parallel()

	milli := time.Millisecond

	if got := leaderDelayBlocks(chainSample{sink: 585 * milli, upstream: 0, backlog: 270 * milli}); got != 34 {
		t.Fatalf("leader delay = %d blocks, want 34 (685 ms)", got)
	}

	if got := leaderDelayBlocks(chainSample{sink: 1100 * milli, upstream: 0, backlog: 0}); got != 0 {
		t.Fatalf("a chain longer than the buffer cannot be delayed further, got %d", got)
	}

	mean := meanSample([]chainSample{
		{sink: 100 * milli, upstream: 0, backlog: 0},
		{sink: 300 * milli, upstream: 40 * milli, backlog: 0},
	})
	if mean.sink != 200*milli || mean.upstream != 20*milli {
		t.Fatalf("mean = %+v", mean)
	}
}

// FadeOut waits for afterMixer: the delay blocks plus the DAC ring, nothing upstream.
func TestAfterMixerCountsDelayBlocksAndTheRing(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("AUDIO_CLOCK_STATUS", filepath.Join(dir, "status"))

	err := os.WriteFile(filepath.Join(dir, "status"), []byte("delay       : 46875\n"), 0o644)
	if err != nil {
		t.Fatal(err)
	}

	err = os.WriteFile(filepath.Join(dir, "hw_params"), []byte("rate: 46875 (46875/1)\n"), 0o644)
	if err != nil {
		t.Fatal(err)
	}

	if got, want := afterMixer(3), 3*blockDuration+time.Second; got != want {
		t.Fatalf("afterMixer(3) = %v, want %v", got, want)
	}
}

// A follower is heard once its chain settled and the leader read it, not before.
func TestFollowerHoldWaitsForSettledChainAndLeaderRead(t *testing.T) {
	t.Parallel()

	milli := time.Millisecond

	var hold followerHold

	hold.window(400*milli, 0)

	if hold.settled {
		t.Fatal("the first window with audio compares against the idle chain")
	}

	hold.window(405*milli, 400*milli)

	if !hold.settled {
		t.Fatal("5 ms of movement is settled")
	}

	hold.window(430*milli, 405*milli)

	if hold.settled {
		t.Fatal("25 ms of movement is not settled")
	}

	for range followerHoldMax - 4 {
		if hold.window(500*milli, 430*milli) {
			t.Fatal("gave up early")
		}
	}

	if !hold.window(600*milli, 500*milli) {
		t.Fatal("a chain that never settles is played after followerHoldMax windows")
	}

	var report chainReport
	report.publish(405 * milli)

	if report.applied(time.Now().Add(time.Hour)) {
		t.Fatal("never read")
	}

	report.Read()

	now := time.Now()
	if report.applied(now) {
		t.Fatal("read just now: the latency may not be set yet")
	}

	if !report.applied(now.Add(latencyApplied)) {
		t.Fatal("read latencyApplied ago")
	}

	report.publish(412 * milli)

	if !report.applied(now.Add(latencyApplied)) {
		t.Fatal("7 ms off what the leader read needs no new correction")
	}

	report.publish(440 * milli)

	if report.applied(now.Add(latencyApplied)) {
		t.Fatal("35 ms off what the leader read is not set yet")
	}
}

// A follower asks for its chain less what snapclient's file player already covers: half
// of its 50 ms write, which the meter's mean counts but the write's first frame does not
// wait for, and the 10 ms it plays early by itself.
func TestFollowerLatencyLeavesOutSnapclientsOwnShare(t *testing.T) {
	t.Parallel()

	milli := time.Millisecond

	if got := followerLatency(chainSample{sink: 300 * milli, upstream: 100 * milli, backlog: 0}); got != 365*milli {
		t.Fatalf("followerLatency = %v, want 400 ms less 25 and 10", got)
	}

	if got := followerLatency(chainSample{sink: 0, upstream: 20 * milli, backlog: 0}); got != 0 {
		t.Fatalf("an idle chain asks for no latency, got %v", got)
	}
}

// The leader's residual is the exact target less the whole blocks it holds: positive when
// it plays early. With it, leader and follower sound at the same moment to the ms.
func TestLeaderTrimIsWhatTheBlocksMiss(t *testing.T) {
	t.Parallel()

	milli := time.Millisecond
	sample := chainSample{sink: 585 * milli, upstream: 0, backlog: 268 * milli} // target 683 ms

	have := leaderDelayBlocks(sample) // 34 blocks, 680 ms
	if got := leaderTrim(sample, have); got != 3*milli {
		t.Fatalf("leaderTrim = %v at %d blocks, want 3 ms", got, have)
	}
	// One block off is under leaderDelayStep, so a leader at 33 blocks does not move.
	if got := leaderTrim(sample, 33); got != 23*milli {
		t.Fatalf("leaderTrim = %v at 33 blocks, want 23 ms", got)
	}

	// A chunk snapserver reads at t sounds on the leader at t - backlog + delay + sink,
	// and on a follower at t + buffer - latency + chain, where latency = chain + trim.
	const chain = 400 * time.Millisecond

	leader := -sample.backlog + 33*blockDuration + sample.sink
	follower := snapcastBuffer - (chain + leaderTrim(sample, 33)) + chain

	if leader != follower {
		t.Fatalf("leader sounds at +%v, follower at +%v", leader, follower)
	}
}

// The filter keeps a window's noise out of what the leader sets: alternating windows 15 ms
// apart, as an ST10 follower measured, move the smoothed latency by less than a
// multiroom.LatencyStep, while a real jump is confirmed by a second window.
func TestChainFilterSmoothsNoiseAndTakesJumps(t *testing.T) {
	t.Parallel()

	milli := time.Millisecond

	var filter chainFilter

	base := chainSample{sink: 300 * milli, upstream: 60 * milli, backlog: 0}
	first := followerLatency(filter.take(base))

	for window := range 40 {
		noisy := base
		if window%2 == 0 {
			noisy.upstream += 15 * milli
		}

		if got := followerLatency(filter.take(noisy)); (got - first).Abs() >= 10*milli {
			t.Fatalf("window %d moved the latency %v from %v", window, got, first)
		}
	}

	jumped := base
	jumped.upstream += 60 * milli

	if got := filter.take(jumped); got == jumped {
		t.Fatalf("one noisy window was taken as a jump: %+v", got)
	}

	if got := filter.take(jumped); got != jumped {
		t.Fatalf("a sustained 60 ms jump was smoothed to %+v", got)
	}

	held := base
	held.upstream += 15 * milli

	filter.held = true
	if got := filter.take(held); got != held {
		t.Fatalf("a held follower acts on its raw window, got %+v", got)
	}

	filter.held = false
	if got := filter.take(base); got != base {
		t.Fatalf("after the hold the first window is taken as is, got %+v", got)
	}
}

// meterPair is a leader and one follower as runChainMeter runs them, with the latency the
// leader's SyncLatencies set on the follower.
type meterPair struct {
	leader, follower       chainState
	blocks                 atomic.Int64
	leaderOut, followerOut chainReport
	tapOn                  atomic.Bool
	delay                  *leaderDelay
	applied                int // ms, what the follower's snapclient was set to
	changes                int // jumps, each a hard sync
	steps                  int // walk steps
}

func newMeterPair(leaderWindow chainSample) *meterPair {
	pair := new(meterPair)
	pair.delay = newLeaderDelay(&pair.tapOn, &pair.blocks)
	pair.delay.on()
	_, gen := pair.delay.state()
	pair.leader.observe(chainSignals{held: false, tap: true, tapGen: gen, session: 1})
	pair.follower.observe(chainSignals{held: false, tap: false, tapGen: 0, session: 1})
	pair.blocks.Store(leaderDelayBlocks(leaderWindow))

	return pair
}

// window publishes one window on each speaker, lets the leader correct the follower as
// SyncLatencies does, and returns how far apart the two then sound.
func (p *meterPair) window(leaderWindow, followerWindow, leaderTrue, followerTrue chainSample) time.Duration {
	quiet := slog.New(slog.DiscardHandler)
	p.leader.publish(leaderWindow,
		chainOut{unhold: func() {}, delay: p.delay, downstream: &p.leaderOut, log: quiet})
	p.follower.publish(followerWindow,
		chainOut{unhold: func() {}, delay: new(leaderDelay), downstream: &p.followerOut, log: quiet})

	// One SyncLatencies tick per window, where a speaker has one or two (3 s ticks, 5 s
	// windows); only a jump is a hard sync, a walk step is counted apart.
	latency, _ := multiroom.NextLatency(p.applied,
		multiroom.FollowerLatency(int(p.followerOut.Read()/time.Millisecond), p.leaderOut.Trim()))
	if diff := latency - p.applied; diff <= -multiroom.LatencyStep || diff >= multiroom.LatencyStep {
		p.changes++
	} else if diff != 0 {
		p.steps++
	}

	p.applied = latency

	needed := followerLatency(followerTrue) + leaderTrim(leaderTrue, p.blocks.Load())

	return needed - time.Duration(p.applied)*time.Millisecond
}

// A single extreme window must not move the configured follower latency.
func TestChainMeterRejectsSingleExtremeWindow(t *testing.T) {
	t.Parallel()

	milli := time.Millisecond
	leader := chainSample{sink: 310 * milli, upstream: 0, backlog: 15 * milli}
	follower := chainSample{sink: 300 * milli, upstream: 60 * milli, backlog: 0}

	for _, magnitude := range []time.Duration{-160 * milli, -80 * milli, 80 * milli, 160 * milli} {
		for _, onLeader := range []bool{false, true} {
			pair := newMeterPair(leader)
			pair.window(leader, follower, leader, follower)
			changes := pair.changes

			seenLeader, seenFollower := leader, follower

			if onLeader {
				seenLeader.backlog += magnitude
			} else {
				seenFollower.upstream += magnitude
			}

			pair.window(seenLeader, seenFollower, leader, follower)
			pair.window(leader, follower, leader, follower)

			if pair.changes != changes {
				t.Errorf("outlier %v on leader=%t caused %d latency changes", magnitude, onLeader, pair.changes-changes)
			}

			var filter chainFilter

			base, changed := follower, seenFollower
			if onLeader {
				base, changed = leader, seenLeader
			}

			filter.take(base)
			filter.take(changed)

			if got := filter.take(changed); got != changed {
				t.Errorf("sustained change %v on leader=%t was smoothed to %+v", magnitude, onLeader, got)
			}
		}
	}
}

// Replays the follower latency that the 150-minute ST20/ST10 soak of 36f8dd3b sampled
// every 5 s as the follower's windows, one per sample, while the leader stays put. The
// soak did not log raw windows, so the published latency stands in for them; replayed
// through the 36f8dd3b filter it gives 84 changes, against 90 on the speakers. Its 10-19
// ms swings, each a snapclient hard resync, must reach the follower at most twice per 10
// minutes. The leader walks the rest off a millisecond at a time; it must not chase the
// windows' noise with many more steps than the soak's latency moves (walkStepsPer10).
func TestChainMeterReplaysSoakLatency(t *testing.T) {
	t.Parallel()

	text, err := os.ReadFile("../../testdata/multiroom-soak-36f8dd3b.txt")
	if err != nil {
		t.Fatal(err)
	}

	milli := time.Millisecond
	leader := chainSample{sink: 310 * milli, upstream: 0, backlog: 15 * milli}
	samples := strings.Fields(string(text))
	pair := newMeterPair(leader)

	for _, field := range samples {
		ms, err := strconv.Atoi(field)
		if err != nil {
			t.Fatal(err)
		}

		follower := chainSample{sink: 300 * milli, upstream: time.Duration(ms-265) * milli, backlog: 0}
		pair.window(leader, follower, leader, follower)
	}

	if per10 := float64(pair.changes) * 120 / float64(len(samples)); per10 > 2 {
		t.Errorf("%d latency changes over %d windows, %.1f per 10 min", pair.changes, len(samples), per10)
	}

	if per10 := float64(pair.steps) * 120 / float64(len(samples)); per10 > walkStepsPer10 {
		t.Errorf("%d walk steps over %d windows, %.1f per 10 min", pair.steps, len(samples), per10)
	}
}

// walkStepsPer10 bounds the leader's walk steps per 10 minutes of a replayed soak: twice
// what the soak of 36f8dd3b gives (16.5 per 10 min).
const walkStepsPer10 = 33.0

// replaySoak feeds a soak's sampled follower latency through a meter pair as the
// follower's windows, one per sample, with the leader steady, and returns the latency the
// leader set after each window.
func replaySoak(t *testing.T, name string) []int {
	t.Helper()

	text, err := os.ReadFile("../../testdata/" + name)
	if err != nil {
		t.Fatal(err)
	}

	milli := time.Millisecond
	leader := chainSample{sink: 310 * milli, upstream: 0, backlog: 15 * milli}
	pair := newMeterPair(leader)

	applied := make([]int, 0, strings.Count(string(text), "\n"))

	for field := range strings.FieldsSeq(string(text)) {
		ms, err := strconv.Atoi(field)
		if err != nil {
			t.Fatal(err)
		}

		follower := chainSample{sink: 300 * milli, upstream: time.Duration(ms-265) * milli, backlog: 0}
		pair.window(leader, follower, leader, follower)
		applied = append(applied, pair.applied)
	}

	return applied
}

// latencyChange is one jump of the latency the leader set: at which window, by how much.
type latencyChange struct{ window, by int }

// latencyChanges are the jumps in applied, each a hard sync; walk steps are left out.
func latencyChanges(applied []int) []latencyChange {
	var changes []latencyChange

	for i := 1; i < len(applied); i++ {
		if by := applied[i] - applied[i-1]; by >= multiroom.LatencyStep || by <= -multiroom.LatencyStep {
			changes = append(changes, latencyChange{i, by})
		}
	}

	return changes
}

// Replays the follower latency of the alpha.27 soak (2026-12-11), sampled every 5 s, as in
// TestChainMeterReplaysSoakLatency. With the WLA leading, the ST10's latency jumped by
// 23-28 ms three times and the next change, 15-16 s later, undid it; replayed through the
// filter of alpha.27 the same three pairs come out. No change of 20 ms or more may now be
// undone by the next one. With the ST10 leading, the WLA's latency rose 40 ms at once and
// stayed there; that must still be taken by the next window, as before.
func TestChainMeterReplaysAlpha27Soak(t *testing.T) {
	t.Parallel()

	changes := latencyChanges(replaySoak(t, "multiroom-soak-alpha27-wla-st10.txt"))
	for i := 1; i < len(changes); i++ {
		a, b := changes[i-1], changes[i]
		if max(a.by, -a.by) >= 20 && max(a.by+b.by, -a.by-b.by) < multiroom.LatencyStep && (a.by > 0) != (b.by > 0) {
			t.Errorf("a %+d ms change at window %d was undone by %+d ms at window %d", a.by, a.window, b.by, b.window)
		}
	}

	if len(changes) > 5 {
		t.Errorf("WLA leading: %d latency changes in 75 minutes, want at most 5: %v", len(changes), changes)
	}

	const stepAt = 436 // the first window of the WLA's 40 ms rise

	applied := replaySoak(t, "multiroom-soak-alpha27-st10-wla.txt")
	if got := applied[stepAt+1] - applied[stepAt-1]; got < 30 {
		t.Errorf("ST10 leading: the 40 ms rise moved the latency by %d ms after one window, want 30 or more", got)
	}
}

// A follower's chain that stands 25-28 ms off for three windows, as in the alpha.27 soak,
// and comes back moves the latency by less than a step; held for chainPersist windows it
// is taken in full.
func TestChainFilterWaitsOutAShortExcursion(t *testing.T) {
	t.Parallel()

	milli := time.Millisecond
	base := chainSample{sink: 300 * milli, upstream: 60 * milli, backlog: 0}

	for _, off := range []time.Duration{25 * milli, 28 * milli, -28 * milli} {
		var filter chainFilter

		for range 10 {
			filter.take(base)
		}

		away := base
		away.upstream += off

		for window := range 3 {
			if got := filter.take(away); (followerLatency(got) - followerLatency(base)).Abs() >= 10*milli {
				t.Fatalf("%v off for %d windows moved the latency to %v", off, window+1, followerLatency(got))
			}
		}

		for window := range 10 {
			if got := filter.take(base); (followerLatency(got) - followerLatency(base)).Abs() >= 10*milli {
				t.Fatalf("%v off and back: window %d after has the latency at %v", off, window+1, followerLatency(got))
			}
		}

		for range chainPersist {
			filter.take(away)
		}

		if got := filter.take(away); (followerLatency(got) - followerLatency(away)).Abs() >= 5*milli {
			t.Fatalf("%v off for %d windows was smoothed to %v, want %v",
				off, chainPersist+1, followerLatency(got), followerLatency(away))
		}
	}
}

// chainStep is a change of the chain TestChainMeterKeepsLeaderAndFollowerClose runs.
type chainStep struct {
	name              string
	follower, backlog time.Duration // sustained change of the follower's chain, the leader's tap
	ramp              bool          // reached over 20 windows instead of at once
	noise             chainNoise
	apart             int     // windows more than 20 ms apart allowed in a row
	changes           int     // latency changes allowed in a run of 120 windows
	average           float64 // latency changes allowed per run on average, 0 for any
}

// chainNoise is the noise on each speaker's windows in a run.
type chainNoise int

const (
	noiseUniform6 chainNoise = iota // uniform in ±6 ms: 3.7 ms sd
	noiseNone
	noiseHeavy  // gaussian with occasional large outliers
	noiseGauss6 // gaussian, 6 ms sd: what a window wandered by on an ST10 following an ST20
)

// chainSeeds is how many runs of window noise TestChainMeterKeepsLeaderAndFollowerClose
// tries per change.
const chainSeeds = 1000

// Across 1000 seeds, heavy-tailed noise alone changed latency 11.2 times per 120
// windows on average (maximum 29) with one-window jumps, 4.3 (maximum 13) with
// confirmation over 10 ms, and 2.3 (maximum 7) with confirmation over 20 ms. A change
// of 60 ms in one part is still taken within one window. Since a change under chainJump
// must hold for chainPersist windows, one of 30-38 ms takes up to 4 windows with uniform
// noise (1 before) and up to 6 with 6 ms sd noise; smaller ones and ramps go through the
// mean as before and take up to 12 windows, 23 for a ramp on both speakers.
func TestChainMeterKeepsLeaderAndFollowerClose(t *testing.T) {
	t.Parallel()

	milli := time.Millisecond
	steps := []chainStep{
		{"follower +38 ms", 38 * milli, 0, false, noiseUniform6, 4, 10, 0},
		{"follower +19 ms", 19 * milli, 0, false, noiseUniform6, 7, 10, 0},
		{"leader -25 ms", 0, -25 * milli, false, noiseUniform6, 7, 10, 0},
		{"follower +60 ms", 60 * milli, 0, false, noiseUniform6, 1, 10, 0},
		{"leader -30 ms", 0, -30 * milli, false, noiseUniform6, 4, 10, 0},
		{"both +19 ms", 19 * milli, 19 * milli, false, noiseUniform6, 12, 10, 0},
		{"both +11 ms, no noise", 11 * milli, 11 * milli, false, noiseNone, 4, 10, 0},
		{"both +11 ms", 11 * milli, 11 * milli, false, noiseUniform6, 8, 10, 0},
		{"both +15 ms", 15 * milli, 15 * milli, false, noiseUniform6, 10, 10, 0},
		{"opposite 18 ms", 18 * milli, -18 * milli, false, noiseUniform6, 8, 10, 0},
		{"both ramp 40 ms", 40 * milli, 40 * milli, true, noiseUniform6, 23, 10, 0},
		{"no change", 0, 0, false, noiseUniform6, 0, 10, 0},
		{"no change, heavy tails", 0, 0, false, noiseHeavy, 6, 7, 2.5},
		{"no change, 6 ms sd", 0, 0, false, noiseGauss6, 0, 6, 2},
		{"follower +38 ms, 6 ms sd", 38 * milli, 0, false, noiseGauss6, 5, 7, 0},
		{"follower -30 ms, 6 ms sd", -30 * milli, 0, false, noiseGauss6, 9, 6, 0},
		{"both +15 ms, 6 ms sd", 15 * milli, 15 * milli, false, noiseGauss6, 11, 8, 0},
		{"both ramp 40 ms, 6 ms sd", 40 * milli, 40 * milli, true, noiseGauss6, 23, 13, 0},
	}

	for _, step := range steps {
		worst, worstSeed, changes, total := 0, uint64(0), 0, 0

		for seed := range uint64(chainSeeds) {
			apart, run := runChainPair(seed, step)
			if apart > worst {
				worst, worstSeed = apart, seed
			}

			changes, total = max(changes, run), total+run
		}

		if worst > step.apart {
			t.Errorf("%s: more than 20 ms apart for %d windows after a publish (seed %d), allowed %d",
				step.name, worst, worstSeed, step.apart)
		}

		if changes > step.changes {
			t.Errorf("%s: the follower's latency changed %d times in 120 windows, allowed %d",
				step.name, changes, step.changes)
		}

		if mean := float64(total) / chainSeeds; step.average != 0 && mean > step.average {
			t.Errorf("%s: the follower's latency changed %.1f times in 120 windows on average, allowed %.1f",
				step.name, mean, step.average)
		}
	}
}

// runChainPair runs a leader and a follower for 120 windows with noise from seed, the change
// coming at window 60. It returns the most windows in a row the two were more than 20 ms
// apart after a publish and how often the follower's latency changed.
func runChainPair(seed uint64, step chainStep) (int, int) {
	milli := time.Millisecond
	noise := rand.New(rand.NewPCG(seed, 2))
	jitter := func() time.Duration {
		if step.noise == noiseNone {
			return 0
		}

		if step.noise == noiseHeavy {
			scale := 5.0
			if noise.IntN(20) == 0 {
				scale = 25
			}

			return time.Duration(noise.NormFloat64() * scale * float64(milli))
		}

		if step.noise == noiseGauss6 {
			return time.Duration(noise.NormFloat64() * float64(6*milli))
		}

		return time.Duration(noise.IntN(13)-6) * milli
	}

	leaderBase := chainSample{sink: 310 * milli, upstream: 0, backlog: 15 * milli}
	followerBase := chainSample{sink: 300 * milli, upstream: 60 * milli, backlog: 0}
	pair := newMeterPair(leaderBase)
	apart, worst := 0, 0

	for window := range 120 {
		leaderTrue, followerTrue := leaderBase, followerBase

		if window >= 60 {
			reached, over := int64(1), int64(1)
			if step.ramp {
				reached, over = int64(min(window-59, 20)), 20
			}

			followerTrue.upstream += time.Duration(int64(step.follower) * reached / over)
			leaderTrue.backlog += time.Duration(int64(step.backlog) * reached / over)
		}

		leaderSeen, followerSeen := leaderTrue, followerTrue
		leaderSeen.backlog += jitter()
		followerSeen.upstream += jitter()

		offset := pair.window(leaderSeen, followerSeen, leaderTrue, followerTrue)
		if window < 10 {
			continue // the first windows only seed the latency
		}

		if offset.Abs() > 20*milli {
			apart++
			worst = max(worst, apart)
		} else {
			apart = 0
		}
	}

	return worst, pair.changes
}

// What runChainMeter publishes is the smoothed chain, not the raw window, and a hold, a
// new follow session (a handover to another leader, a leave and rejoin) or a leader's tap
// opening or closing starts the mean over from the next window.
func TestChainMeterPublishesTheSmoothedChainPerSession(t *testing.T) {
	t.Parallel()

	milli := time.Millisecond
	quiet := slog.New(slog.DiscardHandler)

	var (
		state  chainState
		report chainReport
		tapOn  atomic.Bool
		blocks atomic.Int64
	)

	out := chainOut{unhold: func() {}, delay: newLeaderDelay(&tapOn, &blocks), downstream: &report, log: quiet}
	base := chainSample{sink: 300 * milli, upstream: 60 * milli, backlog: 0}
	noisy := base
	noisy.upstream += 15 * milli

	state.observe(chainSignals{held: false, tap: false, tapGen: 0, session: 1})
	state.publish(base, out)

	first := report.Read()

	state.publish(noisy, out)

	if got := report.Read(); got == followerLatency(noisy) || (got-first).Abs() >= 5*milli {
		t.Fatalf("published %v for a 15 ms noisy window after %v: not smoothed", got, first)
	}

	// Another chain, 15 ms off: neither a jump nor a drift, yet it is taken at once. Each
	// row changes one signal only.
	other := base
	other.upstream += 15 * milli

	for _, change := range []struct {
		name     string
		from, to chainSignals
	}{
		{"handover to another leader", chainSignals{false, false, 0, 1}, chainSignals{false, false, 0, 2}},
		{"leave and rejoin", chainSignals{false, false, 0, 2}, chainSignals{false, false, 0, 4}},
		{"hold", chainSignals{false, false, 0, 4}, chainSignals{true, false, 0, 4}},
		{"tap opens", chainSignals{false, false, 0, 4}, chainSignals{false, true, 1, 4}},
		{"tap closes", chainSignals{false, true, 1, 4}, chainSignals{false, false, 2, 4}},
		{"last member leaves, next joins", chainSignals{false, true, 1, 4}, chainSignals{false, true, 3, 4}},
	} {
		state.observe(change.from)
		tapOn.Store(change.from.tap)
		state.publish(base, out)
		state.publish(base, out)

		if !state.observe(change.to) {
			t.Fatalf("%s: the samples so far were kept", change.name)
		}

		tapOn.Store(change.to.tap)
		state.publish(other, out)

		if got := report.Read(); got != followerLatency(other) {
			t.Fatalf("%s: published %v, want the new chain's %v", change.name, got, followerLatency(other))
		}
	}

	if state.observe(chainSignals{held: false, tap: true, tapGen: 3, session: 4}) {
		t.Fatal("an unchanged session dropped its samples")
	}
}

// A leader's tap that closes after the window's last look keeps the delay closing it took
// away: the pump plays every block through it, with nobody left to wait for.
func TestChainMeterLeavesAClosedTapWithoutDelay(t *testing.T) {
	t.Parallel()

	var (
		state  chainState
		report chainReport
		tapOn  atomic.Bool
		blocks atomic.Int64
	)

	delay := newLeaderDelay(&tapOn, &blocks)
	out := chainOut{unhold: func() {}, delay: delay, downstream: &report, log: slog.New(slog.DiscardHandler)}
	window := chainSample{sink: 310 * time.Millisecond, upstream: 0, backlog: 15 * time.Millisecond}

	delay.on()

	tap, gen := delay.state()
	state.observe(chainSignals{held: false, tap: tap, tapGen: gen, session: 1})
	state.publish(window, out)

	if blocks.Load() == 0 || report.Trim() == 0 {
		t.Fatalf("a leading speaker has no delay (%d blocks) or trim (%v)", blocks.Load(), report.Trim())
	}

	delay.off() // after the window's last look: the meter still sees the tap on
	state.publish(window, out)

	if blocks.Load() != 0 || report.Trim() != 0 {
		t.Fatalf("a closed tap got back %d blocks of delay, trim %v", blocks.Load(), report.Trim())
	}

	// The last member leaves and a new one joins between two looks: the tap is on at both,
	// but the window belongs to the last group and must not move the next one's first guess.
	delay.on()

	guess := blocks.Load()

	state.publish(window, out)

	if blocks.Load() != guess || report.Trim() != 0 {
		t.Fatalf("the last group's window moved the next one's delay from %d to %d blocks, trim %v",
			guess, blocks.Load(), report.Trim())
	}

	tap, gen = delay.state()
	if !state.observe(chainSignals{held: false, tap: tap, tapGen: gen, session: 1}) {
		t.Fatal("a tap closed and opened again between two looks counts as the same tap")
	}
}

// Each look falls at a point in its own interval, the intervals follow on without
// drifting, and a stall starts them over instead of looking several times at once.
func TestSampleClockLooksOncePerInterval(t *testing.T) {
	t.Parallel()

	start := time.Unix(1000, 0)
	offsets := []time.Duration{100 * time.Millisecond, 450 * time.Millisecond, 0}
	i := 0
	clock := newSampleClock(start, 500*time.Millisecond, func(time.Duration) time.Duration {
		d := offsets[i%len(offsets)]
		i++

		return d
	})

	now := start
	for _, want := range []time.Duration{100 * time.Millisecond, 850 * time.Millisecond, 50 * time.Millisecond} {
		got := clock.next(now)
		if got != want {
			t.Fatalf("wait = %v, want %v", got, want)
		}

		now = now.Add(got)
	}

	// Two seconds late: the next look is in a fresh interval from now.
	now = now.Add(2 * time.Second)
	if got := clock.next(now); got != 100*time.Millisecond {
		t.Fatalf("after a stall wait = %v, want 100 ms", got)
	}

	// A new pace starts its intervals at once.
	clock.reset(now, chainHeldEvery)
	clock.jitter = func(d time.Duration) time.Duration { return d / 2 }

	if got := clock.next(now); got != chainHeldEvery/2 {
		t.Fatalf("after reset wait = %v, want half of %v", got, chainHeldEvery)
	}
}

// The beats runChainMeter measures (snapclient's 50 ms writes, the 20 ms blocks, the
// DAC's 80 ms periods) fill a buffer at once and drain it evenly. Looked at on a fixed
// 500 ms ticker, the mean depends on where in the beat the ticker happens to fall; with
// sampleClock it is the true mean, half the beat.
func TestSampleClockMeasuresTheTrueMeanOfABeat(t *testing.T) {
	t.Parallel()

	sawtooth := func(at, beat time.Duration) time.Duration { return beat - at%beat }

	for _, every := range []time.Duration{chainEvery, chainHeldEvery} {
		for _, beat := range []time.Duration{20 * time.Millisecond, 50 * time.Millisecond, 80 * time.Millisecond} {
			rng := rand.New(rand.NewPCG(1, uint64(beat)))
			clock := newSampleClock(time.Unix(0, 0), every, func(d time.Duration) time.Duration {
				return time.Duration(rng.Int64N(int64(d)))
			})

			const samples = 4000

			now, sum := time.Unix(0, 0), time.Duration(0)
			for range samples {
				now = now.Add(clock.next(now))
				sum += sawtooth(time.Duration(now.UnixNano()), beat)
			}

			if mean := sum / samples; (mean - beat/2).Abs() > 2*time.Millisecond {
				t.Errorf("every %v, beat %v: mean %v, want %v", every, beat, mean, beat/2)
			}
		}
	}

	// The fixed ticker it replaces: every look at the same point of a 50 ms beat.
	var sum time.Duration
	for k := range 10 {
		sum += sawtooth(time.Duration(k)*chainEvery+7*time.Millisecond, 50*time.Millisecond)
	}

	if mean := sum / 10; mean != 43*time.Millisecond {
		t.Fatalf("fixed ticker mean = %v, want 43 ms: 18 ms off the true 25", mean)
	}
}

// A leader's window on the ST20 leading the ST300, 2026-12-11: the tap holds 30 ms right
// after each read, and snapserver stalls for about a second in the middle of the window,
// so three of the ten looks see the pipe filling up before it catches up. The median
// keeps the leader's delay where it was; the mean moved it by 9 blocks (180 ms).
func TestWindowBacklogIgnoresAReaderStall(t *testing.T) {
	t.Parallel()

	milli := time.Millisecond
	backlogs := []int{30, 35, 28, 420, 830, 610, 32, 30, 36, 29}
	samples := make([]chainSample, 0, len(backlogs))

	for i, b := range backlogs {
		sink := time.Duration(290+i) * milli
		samples = append(samples, chainSample{sink: sink, upstream: 0, backlog: time.Duration(b) * time.Millisecond})
	}

	window := windowSample(samples)
	if window.backlog != 33500*time.Microsecond {
		t.Fatalf("backlog = %v, want the median 33.5 ms", window.backlog)
	}

	if mean := meanSample(samples); window.sink != mean.sink || window.upstream != mean.upstream {
		t.Fatalf("sink and upstream are still the mean: %+v, mean %+v", window, mean)
	}

	steady := windowSample(samples[6:])
	if got, want := leaderDelayBlocks(window), leaderDelayBlocks(steady); got != want {
		t.Fatalf("a stall moved the leader's delay: %d blocks, %d without it", got, want)
	}

	if got, quiet := leaderDelayBlocks(meanSample(samples)), leaderDelayBlocks(steady); got-quiet < leaderDelayStep {
		t.Fatalf("the mean should have moved it (%d vs %d blocks): the test no longer shows the stall", got, quiet)
	}

	if got := windowSample(nil); got != (chainSample{sink: 0, upstream: 0, backlog: 0}) {
		t.Fatalf("no looks: %+v", got)
	}
}

// The ST300's processor plays 55 ms after the DAC; a closed sink stays closed.
func TestSoundAfterAddsTheOutputLatency(t *testing.T) {
	t.Parallel()

	milli := time.Millisecond

	if got := soundAfter(300*milli, 55*milli); got != 355*milli {
		t.Fatalf("soundAfter = %v, want 355 ms", got)
	}

	if got := soundAfter(0, 55*milli); got != 0 {
		t.Fatalf("a closed sink became %v", got)
	}
}
