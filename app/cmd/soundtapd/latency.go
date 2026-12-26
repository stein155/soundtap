// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package main

import (
	"context"
	"log/slog"
	"math/rand/v2"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/stein155/soundtap/app/internal/audio"
	"github.com/stein155/soundtap/app/internal/multiroom"
)

// snapcastBuffer is snapserver.conf's [stream] buffer: a chunk the server reads at t is
// due at t+1000 ms on every client. The FLAC encoder (ADR 0013) holds up to one 1152-frame
// block (24 ms) before it sends, but snapserver stamps audio by when it was read, not when
// it was encoded, so the delay stays the same; the wait comes out of the followers' network
// headroom instead.
const snapcastBuffer = 1000 * time.Millisecond

// blockDuration is one Mixer block, the unit the leader's delay is set in.
const blockDuration = time.Duration(audio.BlockBytes) * time.Second / time.Duration(audio.BytesPerSecond)

// pipeMeter reads how much audio waits in one pipe.
type pipeMeter struct {
	fd             uintptr
	bytesPerSecond int
}

func (p *pipeMeter) delay() time.Duration {
	if p == nil || p.bytesPerSecond <= 0 {
		return 0
	}

	n, err := pipeQueued(p.fd)
	if err != nil {
		return 0
	}

	return time.Duration(n) * time.Second / time.Duration(p.bytesPerSecond)
}

// sinkPipe is aplay's stdin while the sink is open.
//
//nolint:gochecknoglobals // process-wide state: the sink sets it, the chain meter reads it
var sinkPipe atomic.Pointer[pipeMeter]

// openPipeMeter opens a FIFO's read end without blocking and without ever reading it, so
// FIONREAD has a descriptor. soundtapd already holds both FIFOs open, so this changes nothing
// for their writers.
func openPipeMeter(path string, bytesPerSecond int) *pipeMeter {
	if path == "" {
		return nil
	}

	fd, err := syscall.Open(path, syscall.O_RDONLY|syscall.O_NONBLOCK|syscall.O_CLOEXEC, 0)
	if err != nil {
		return nil
	}

	return &pipeMeter{fd: uintptr(fd), bytesPerSecond: bytesPerSecond}
}

// alsaDelay is the PCM in the DAC ring: "delay" frames in the substream status, at the
// rate hw_params reports. Zero when the card is not running.
func alsaDelay(dir string) time.Duration {
	status, err := os.ReadFile(filepath.Join(dir, "status"))
	if err != nil {
		return 0
	}

	params, err := os.ReadFile(filepath.Join(dir, "hw_params"))
	if err != nil {
		return 0
	}

	frames, rate := procField(string(status), "delay"), procField(string(params), "rate")
	if frames <= 0 || rate <= 0 {
		return 0
	}

	return time.Duration(frames) * time.Second / time.Duration(rate)
}

// procField reads "key : 123 ..." from an ALSA proc file.
func procField(text, key string) int {
	for line := range strings.SplitSeq(text, "\n") {
		k, rest, ok := strings.Cut(line, ":")
		if !ok || strings.TrimSpace(k) != key {
			continue
		}

		if f := strings.Fields(rest); len(f) > 0 {
			n, _ := strconv.Atoi(f[0])

			return n
		}
	}

	return 0
}

// chainSample is one look at where the audio is.
type chainSample struct {
	sink     time.Duration // aplay's pipe and the DAC ring: Mixer output to the speaker
	upstream time.Duration // source bus FIFO and jitter buffer: bus to Mixer output
	backlog  time.Duration // the snapserver tap's pipe: Mixer output to snapserver's read
}

// snapclient's file player, which writes a follower's stream into the source bus, keeps
// two fixed numbers of its own (Snapcast 0.35, client/player/file_player.cpp, the version
// os/package/soundtap-snapcast builds). Both come from that code, not from a speaker.
//
// snapclientFileChunk: it writes 50 ms at once, every 50 ms. The first frame of each write
// enters the bus when the bus is at its lowest, but the chain meter averages the bus over
// the whole write, which is half a write fuller. snapclientFileDelay: it asks Snapcast for
// the PCM due 10 ms after the write, as if 10 ms of output lay ahead of it, so it already
// plays 10 ms early on its own. Reported as is, the chain made every follower play 35 ms
// before its leader.
const (
	snapclientFileChunk = 50 * time.Millisecond
	snapclientFileDelay = 10 * time.Millisecond
)

// followerLatency is the Snapcast latency a follower asks its leader for: its measured
// chain from the source bus to the DAC, less what snapclient's file player already
// accounts for. Never negative: snapclient takes a negative latency as a longer buffer.
func followerLatency(mean chainSample) time.Duration {
	return max(mean.upstream+mean.sink-snapclientFileChunk/2-snapclientFileDelay, 0)
}

// leaderTrim is how much earlier the followers must play to sound with the leader: the
// exact delay the measured chain asks for less the whole blocks the leader holds. The
// leader moves its own delay only in 20 ms blocks and only at two blocks' error, so up to
// 30 ms remained between it and its followers; their latency, set in 1 ms units, takes
// that residual instead. Positive: the leader plays early, so the followers play earlier.
func leaderTrim(s chainSample, haveBlocks int64) time.Duration {
	return snapcastBuffer + s.backlog - s.sink - time.Duration(haveBlocks)*blockDuration
}

// leaderDelayBlocks is how long the leader holds its own output so it sounds when the
// followers do: they play a chunk snapcastBuffer after snapserver read it, and snapserver
// reads it backlog after the Mixer wrote it, while the leader's own copy still has sink
// ahead of it.
func leaderDelayBlocks(s chainSample) int64 {
	d := snapcastBuffer + s.backlog - s.sink
	if d <= 0 {
		return 0
	}

	return int64((d + blockDuration/2) / blockDuration)
}

// followerSettled is how little a follower's chain may move between two windows to
// count as settled: the leader's multiroom.LatencyStep, so it would send no further jump (a
// walk of a few ms may follow).
const followerSettled = 10 * time.Millisecond

// followerFirstTrusted is the first window with audio that is compared: the one before it
// compares against the idle chain.
const followerFirstTrusted = 2

// followerHoldMax is how many windows (2 s each while held) a follower waits at most.
const followerHoldMax = 15

// latencyApplied is how long after the leader read a follower's downstream its latency
// counts as set: the leader sends it to snapserver right after the read.
const latencyApplied = 500 * time.Millisecond

// chainReport is the downstream a follower publishes for its leader, and the value and
// time of the leader's last read of it. On a leader, trim is what its own delay misses
// the measured target by (leaderTrim), and sound is how long after the Mixer wrote a block
// the speaker sounds it.
type chainReport struct{ value, read, readAt, trim, sound atomic.Int64 }

// SoundDelay is how long after the Mixer hands a block over this speaker sounds it while
// the leader's delay is on: the blocks it holds and the measured sink behind them. An
// output of another kind plays the block at that moment (outputs.Deps.SoundDelay). Until
// the chain is measured it is what the first guess of the delay aims at, snapcastBuffer.
func (r *chainReport) SoundDelay() time.Duration {
	if d := r.sound.Load(); d != 0 {
		return time.Duration(d)
	}

	return snapcastBuffer
}

// Trim is the leader's delay residual (leaderTrim): how much earlier its followers must
// play to sound with it. multiroom.SyncLatencies adds it to every follower's latency.
func (r *chainReport) Trim() time.Duration { return time.Duration(r.trim.Load()) }

// Read is what GET /api/multiroom/downstream serves; only the leader asks for it.
func (r *chainReport) Read() time.Duration {
	d := r.value.Load()
	r.read.Store(d)
	r.readAt.Store(time.Now().UnixNano())

	return time.Duration(d)
}

// publish sets the downstream and returns the one it replaces.
func (r *chainReport) publish(d time.Duration) time.Duration {
	return time.Duration(r.value.Swap(int64(d)))
}

// applied reports whether the leader has read, latencyApplied ago or longer, a value
// close enough to the published one that it sends no further correction.
func (r *chainReport) applied(now time.Time) bool {
	at := r.readAt.Load()
	off := time.Duration(r.read.Load() - r.value.Load())

	return at != 0 && off.Abs() < followerSettled && now.Sub(time.Unix(0, at)) >= latencyApplied
}

// followerHold decides when a held follower may be heard: once its chain has settled
// and its leader has set the latency for it. Waiting out fixed 5 s windows instead kept
// it silent for ~15 s after joining (2026-10-30).
type followerHold struct {
	windows int  // windows with audio while held
	settled bool // the last window's chain moved less than followerSettled
}

// window takes a window's chain against the one before; true means stop waiting. The
// first window with audio is never trusted: it compares against the idle chain.
func (h *followerHold) window(chain, prev time.Duration) bool {
	h.windows++
	h.settled = h.windows >= followerFirstTrusted && (chain-prev).Abs() < followerSettled

	return h.windows >= followerHoldMax
}

// windowSample is one window's chain: the mean of the sink and upstream, and the median of
// the backlog. snapserver stamps each chunk by its read schedule, not by when the read
// happened (snapcast's PcmStream::chunkEncoded), and catches a late read up (patch 0001 of
// soundtap-snapcast), so a stall of its reader fills the pipe for a moment without moving
// what the followers play. A mean counted every such stall: on an ST20 leading an ST300
// through Spotify and volume changes, the window's backlog swung by hundreds of ms and the
// leader moved its own delay 25 times in 13 minutes, each a skip or a gap in its sound
// (2026-12-11). A stall that takes less than half the window leaves the median alone.
func windowSample(samples []chainSample) chainSample {
	window := meanSample(samples)
	if len(samples) == 0 {
		return window
	}

	backlog := make([]time.Duration, len(samples))
	for i, s := range samples {
		backlog[i] = s.backlog
	}

	slices.Sort(backlog)

	// the middle one or two, and their mean
	lo, hi := backlog[(len(backlog)-1)/2], backlog[len(backlog)/2]
	window.backlog = (lo + hi) / 2 //nolint:mnd // their mean

	return window
}

// meanSample averages: the DAC ring alone swings by a whole period (80 ms) between looks.
func meanSample(samples []chainSample) chainSample {
	var sum chainSample
	for _, s := range samples {
		sum.sink += s.sink
		sum.upstream += s.upstream
		sum.backlog += s.backlog
	}

	n := time.Duration(max(len(samples), 1))

	return chainSample{sink: sum.sink / n, upstream: sum.upstream / n, backlog: sum.backlog / n}
}

// alsaStatusDir is the playback substream whose status alsaDelay reads.
func alsaStatusDir() string {
	if p := os.Getenv("AUDIO_CLOCK_STATUS"); p != "" {
		return filepath.Dir(p)
	}

	return "/proc/asound/card0/pcm0p/sub0"
}

// afterMixer is the PCM the Mixer has already written that the DAC has not played yet:
// the leader's delay blocks, aplay's pipe and the DAC ring. Zero with the sink closed.
func afterMixer(delayBlocks int64) time.Duration {
	return time.Duration(delayBlocks)*blockDuration + sinkPipe.Load().delay() + alsaDelay(alsaStatusDir())
}

// soundAfter is the sink as far as the sound: aplay's pipe and the DAC ring, plus what the
// output adds after the DAC. On the ST300 that is the soundbar processor, which reports it
// (lpm.Link.OutputLatency): 55 ms, which the chain left out, so the ST300 sounded that much
// after the speakers it was grouped with, as follower and as leader. A closed sink stays 0:
// that is how the chain meter tells it is closed.
func soundAfter(pipeAndRing, output time.Duration) time.Duration {
	if pipeAndRing == 0 {
		return 0
	}

	return pipeAndRing + output
}

// chainPipes are the FIFOs runChainMeter measures: the source bus into the Mixer and the
// snapserver tap out of it, with the tap's byte rate.
type chainPipes struct {
	bus, tap          string
	tapBytesPerSecond int
}

// runChainMeter keeps downstream (what a follower reports to its leader) and, while this
// speaker leads, the leader's own delay in step with the measured chain. Before, the
// leader held a fixed 340 ms and followers counted their chain as zero; on the WLA, ST10
// and ST20 that left them 50 to 400 ms apart (2026-10-09).
func runChainMeter(ctx context.Context, mix *audio.Mixer, pipes chainPipes,
	delay *leaderDelay, downstream *chainReport, log *slog.Logger,
) {
	busMeter := openPipeMeter(pipes.bus, audio.BytesPerSecond)
	tapMeter := openPipeMeter(pipes.tap, pipes.tapBytesPerSecond)

	defer closePipeMeters(busMeter, tapMeter)

	alsaDir := alsaStatusDir()
	// A held follower samples five times as often, so its windows take 2 s, not 5 s.
	pace := map[bool]chainPace{
		false: {every: chainEvery, window: chainWindow},
		true:  {every: chainHeldEvery, window: chainHeldWindow},
	}

	clock := newSampleClock(time.Now(), pace[false].every, randomJitter)

	timer := time.NewTimer(clock.next(time.Now()))
	defer timer.Stop()

	var (
		samples []chainSample
		state   chainState
	)

	for {
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
		}

		// A window must not mix two pacings, two sessions or a tap edge.
		tap, tapGen := delay.state()
		if state.observe(chainSignals{held: mix.Held(), tap: tap, tapGen: tapGen, session: chainSession.Load()}) {
			samples = samples[:0]

			clock.reset(time.Now(), pace[state.held].every)
		}

		timer.Reset(clock.next(time.Now()))
		// The leader polls every 3 s; once it has read a settled chain there is nothing
		// left to wait for.
		if state.held && state.hold.settled && downstream.applied(time.Now()) {
			mix.Unhold()
			log.Info("multiroom follower in sync",
				"downstream", time.Duration(downstream.value.Load()), "windows", state.hold.windows)
		}

		samples = append(samples, chainSample{
			sink:     soundAfter(sinkPipe.Load().delay()+alsaDelay(alsaDir), soundbar.OutputLatency()),
			upstream: busMeter.delay() + time.Duration(mix.Queued())*blockDuration,
			backlog:  tapMeter.delay(),
		})
		if len(samples) < pace[state.held].window {
			continue
		}

		window := windowSample(samples)
		samples = samples[:0]

		state.publish(window, chainOut{unhold: mix.Unhold, delay: delay, downstream: downstream, log: log})
	}
}

// chainSession counts snapclient restarts: a join, a leave, a direct handover from one
// leader to another. Each starts a new follow session whose chain owes nothing to the
// last one, so runChainMeter forgets its smoothed history.
//
//nolint:gochecknoglobals // process-wide: restartSnapclient bumps it, runChainMeter reads it
var chainSession atomic.Uint64

// chainSignals are what runChainMeter checks before each sample: the follower's hold, the
// leader's tap and which opening or closing of it, or of snapserver's feed, this is
// (leaderDelay), and the follow session.
type chainSignals struct {
	held, tap       bool
	tapGen, session uint64
}

// chainState is what runChainMeter carries from one window to the next.
type chainState struct {
	chainSignals

	hold   followerHold
	steady chainFilter
}

// chainOut is where a window's result goes.
type chainOut struct {
	unhold     func()
	delay      *leaderDelay
	downstream *chainReport
	log        *slog.Logger
}

// observe takes the signals before a sample. A change of any of them forgets the smoothed
// chain: a hold has its own raw windows, and a new session or a tap or feed that just opened
// or closed is another chain. It reports whether the samples so far must be dropped.
func (st *chainState) observe(now chainSignals) bool {
	if now == st.chainSignals {
		return false
	}

	if now.held != st.held || now.session != st.session {
		st.hold = followerHold{}
	}

	var fresh chainFilter

	fresh.held = now.held
	st.chainSignals, st.steady = now, fresh

	return true
}

// publish acts on one window: it publishes the downstream a leader reads, decides a held
// follower's hold and, while this speaker leads, moves its delay and trim.
func (st *chainState) publish(window chainSample, out chainOut) {
	mean := st.steady.take(window)

	latency := followerLatency(mean)
	prev := out.downstream.publish(latency)
	// A chain that never settles is still played after followerHoldMax: late sound
	// beats none.
	if !st.held || mean.sink == 0 {
		st.hold = followerHold{}
	} else if st.hold.window(latency, prev) {
		out.unhold()
		out.log.Info("multiroom follower not settled, playing anyway", "downstream", latency)
	}

	switch {
	case !st.tap:
		out.downstream.trim.Store(0) // a stale residual must not shift the next group
		out.downstream.sound.Store(0)
	case mean.sink != 0:
		moved := out.delay.whileOn(st.tapGen, func(blocks *atomic.Int64) {
			adjustLeaderDelay(mean, blocks, out.log)
			out.downstream.trim.Store(int64(leaderTrim(mean, blocks.Load())))
			out.downstream.sound.Store(int64(time.Duration(blocks.Load())*blockDuration + mean.sink))
		})
		// The tap closed, or closed and opened again, after this window's last look. A move of
		// the feed alone leaves the delay as it was, and what it sounds at with it.
		if !moved && !out.delay.sameOpening(st.tapGen) {
			out.downstream.trim.Store(0)
			out.downstream.sound.Store(0)
		}
	default: // a leader with its sink closed keeps the residual it had
	}
}

// chainSmoothing is how many windows chainFilter averages over, as an exponential mean. A
// window's mean still wandered by 6 ms (sd) on an ST10 following an ST20, and the leader's
// residual by about as much; the sum crossed multiroom.LatencyStep every 12 s or so, and
// every crossing was a new latency and a hard resync on the follower: 51 in ten minutes
// of TuneIn (2026-12-06). Over 8 windows (40 s) the noise is a third of that.
const chainSmoothing = 8

// A window chainDrift or more off the mean starts a run on its side, and the run goes on
// while each window stays at least half that far off the mean from before the run, on the
// same side. A run of chainPersist windows that are chainDrift off on average confirms a
// change, and so do two windows in a row chainJump or more off: the mean then takes the
// change at once. Anything smaller or shorter goes through the mean.
//
// At 10 ms, a 5 s window's noise on an ST10 following an ST20 confirmed 10-19 ms changes
// about once every 100 s, each a hard resync, and the next pair often undid it: 83 of the
// 90 changes in the 150-minute soak of 36f8dd3b. Replaying that soak's latency at 20 ms
// gives 19 changes instead of 84 (TestChainMeterReplaysSoakLatency).
//
// Two windows of 20 ms were still not enough: in the 75-minute soak of alpha.27 with a
// WLA leading an ST10, three times a follower's chain stood about 25 ms off for some 15 s
// and came back. Two windows confirmed each, and the return was confirmed 15 s later:
// six hard resyncs for nothing (2026-12-11). A change under chainJump must now hold for
// 25 s, and one that does not moves the mean by under a step (TestChainMeterReplaysAlpha27Soak).
// A drift goes through the mean as before, and a jump of chainJump or more is still taken
// after two windows.
const (
	chainDrift   = 20 * time.Millisecond
	chainJump    = 35 * time.Millisecond
	chainPersist = 5
)

// chainFilter smooths the windows of a speaker that plays steadily: a follower once it is
// heard, and a leader. A held follower uses its raw windows, which the hold compares.
type chainFilter struct {
	mean   chainSample                 // the smoothed chain
	recent []chainSample               // the last chainPersist windows, oldest first
	runs   [len(chainParts{})]driftRun // a run off the mean per part
	ok     bool
	held   bool // the follower is held: its raw windows count
}

// chainParts are the two numbers a window feeds into a follower's latency: its own
// chain, and the part of a leader's residual the window measures.
type chainParts [2]time.Duration

// partsOf is a window's chainParts.
func partsOf(s chainSample) chainParts {
	return chainParts{followerLatency(s), s.backlog - s.sink}
}

// driftRun is a run of windows off the mean on one side, in one part.
type driftRun struct {
	from time.Duration // the part's mean when the run began
	side int           // +1 above it, -1 below it, 0 no run
	n    int           // windows in the run
	big  int           // the last windows of the run in a row chainJump or more off from
}

// sideOf is the side of the mean off is on, 0 when it is less than limit off.
func sideOf(off, limit time.Duration) int {
	switch {
	case off >= limit:
		return 1
	case off <= -limit:
		return -1
	default:
		return 0
	}
}

// next takes a window's part now against the part's mean. A run starts at a window
// chainDrift off the mean and goes on while each window stays at least half that off the
// mean from before it, on the same side, so one window of noise does not end it.
func (r *driftRun) next(now, mean time.Duration) {
	if r.side == 0 || sideOf(now-r.from, chainDrift/2) != r.side { //nolint:mnd // half
		*r = driftRun{from: mean, side: sideOf(now-mean, chainDrift)}
		if r.side == 0 {
			return
		}
	}

	r.n++

	if sideOf(now-r.from, chainJump) == r.side {
		r.big++
	} else {
		r.big = 0
	}
}

// confirmed reports how many of the last windows confirm a change, 0 for none: two in a
// row chainJump off, or chainPersist that are chainDrift off on average (avg, their part).
func (r *driftRun) confirmed(avg func(n int) time.Duration) int {
	switch {
	case r.side == 0:
		return 0
	case r.big >= 2: //nolint:mnd // two windows in a row
		return 2 //nolint:mnd // the two
	case r.n >= chainPersist && sideOf(avg(chainPersist)-r.from, chainDrift) == r.side:
		return chainPersist
	default:
		return 0
	}
}

// take returns the chain to act on for window: the window itself while the follower is
// held or the sink is closed, which also starts the mean over, and the smoothed chain
// otherwise.
func (f *chainFilter) take(window chainSample) chainSample {
	if f.held || window.sink == 0 {
		f.ok = false

		return window
	}

	return f.next(window)
}

// next takes a window and returns the smoothed chain.
func (f *chainFilter) next(window chainSample) chainSample {
	if !f.ok {
		f.mean, f.recent, f.runs, f.ok = window, append(f.recent[:0], window), [len(chainParts{})]driftRun{}, true

		return f.mean
	}

	f.recent = append(f.recent, window)
	if len(f.recent) > chainPersist {
		f.recent = f.recent[1:]
	}

	confirmed := 0
	now, mean := partsOf(window), partsOf(f.mean)

	for i := range now {
		f.runs[i].next(now[i], mean[i])
		confirmed = max(confirmed, f.runs[i].confirmed(func(n int) time.Duration {
			return partsOf(meanSample(f.recent[len(f.recent)-n:]))[i]
		}))
	}

	switch {
	case confirmed > 0:
		f.mean = meanSample(f.recent[len(f.recent)-min(confirmed, len(f.recent)):])
		f.runs = [len(chainParts{})]driftRun{}
	case !f.extreme(window):
		// Keep extreme windows for confirmation without moving the mean by a whole step.
		toward := func(m, x time.Duration) time.Duration { return m + (x-m)/chainSmoothing }
		f.mean = chainSample{
			sink: toward(f.mean.sink, window.sink), upstream: toward(f.mean.upstream, window.upstream),
			backlog: toward(f.mean.backlog, window.backlog),
		}
	default: // an extreme window waits for a run to confirm it
	}

	return f.mean
}

// extreme reports whether one smoothed window could move either part by a full
// latency step. Wait for confirmation before allowing such a window into the mean.
func (f *chainFilter) extreme(window chainSample) bool {
	now, mean := partsOf(window), partsOf(f.mean)
	for i := range now {
		if (now[i] - mean[i]).Abs() >= chainSmoothing*time.Duration(multiroom.LatencyStep)*time.Millisecond {
			return true
		}
	}

	return false
}

// sampleClock times runChainMeter's looks: one per interval, at a random point in it.
// Every buffer it measures fills and drains on a fixed beat: snapclient's 50 ms writes,
// snapserver's 20 ms reads, the Mixer's 20 ms blocks, the DAC's 80 ms periods. A ticker
// at 500 or 100 ms, a multiple of the first three, looked at the same point of each beat
// on every sample, so a window's mean was off by up to a whole beat, by a different amount
// at every start: up to 50 ms on a follower's bus alone. At a random point in an interval
// that is a multiple of the beat, every point of it is equally likely and the mean is the
// true one; the DAC's 80 ms comes out even over four intervals.
type sampleClock struct {
	every  time.Duration
	slot   time.Time // start of the next interval
	jitter func(time.Duration) time.Duration
}

// newSampleClock starts the intervals at now; jitter returns a duration in [0, every).
func newSampleClock(now time.Time, every time.Duration, jitter func(time.Duration) time.Duration) *sampleClock {
	return &sampleClock{every: every, slot: now, jitter: jitter}
}

// reset starts intervals of every at now: the pace changed.
func (c *sampleClock) reset(now time.Time, every time.Duration) {
	c.every, c.slot = every, now
}

// next is how long to wait from now for the look in the next interval.
func (c *sampleClock) next(now time.Time) time.Duration {
	if now.Sub(c.slot) > c.every { // a stall: start over rather than look in a burst
		c.slot = now
	}

	at := c.slot.Add(c.jitter(c.every))
	c.slot = c.slot.Add(c.every)

	return max(at.Sub(now), 0)
}

// randomJitter is a uniform point in [0, d). It only spreads measurements; nothing
// depends on it being unpredictable.
func randomJitter(d time.Duration) time.Duration {
	return time.Duration(rand.Int64N(int64(d))) //nolint:gosec // not security-relevant: spreads samples over a beat
}

// How often runChainMeter samples and how many samples make a window: a window takes 5 s,
// and 2 s for a held follower. Both intervals are multiples of 20 and 50 ms (sampleClock).
const (
	chainEvery      = 500 * time.Millisecond
	chainWindow     = 10
	chainHeldEvery  = 100 * time.Millisecond
	chainHeldWindow = 20
)

// chainPace is how often runChainMeter samples and how many samples make a window.
type chainPace struct {
	every  time.Duration
	window int
}

// leaderDelayStep is the smallest error in blocks worth moving the leader's delay for.
const leaderDelayStep = 2

// adjustLeaderDelay moves the leader's delay to what the measured chain asks for. Moving
// it drops or repeats PCM, so only a real error is worth it.
func adjustLeaderDelay(mean chainSample, delayBlocks *atomic.Int64, log *slog.Logger) {
	want, have := leaderDelayBlocks(mean), delayBlocks.Load()
	if want-have >= leaderDelayStep || have-want >= leaderDelayStep {
		delayBlocks.Store(want)
		log.Info("multiroom leader delay", "blocks", want, "sink", mean.sink, "backlog", mean.backlog)
	}
}

// closePipeMeters closes the descriptors of the meters that opened.
func closePipeMeters(meters ...*pipeMeter) {
	for _, meter := range meters {
		if meter != nil {
			_ = syscall.Close(int(meter.fd))
		}
	}
}
