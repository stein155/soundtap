// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package main

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"os"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/stein155/soundtap/app/internal/audio"
	"github.com/stein155/soundtap/app/internal/counters"
	"github.com/stein155/soundtap/app/internal/hw"
	"github.com/stein155/soundtap/app/internal/speakerstate"
)

// Audio arbiter wiring. The Mixer is the single writer of the sound card: every source
// funnels raw S16_LE PCM into the clock-corrected bus FIFO, and notifications duck the bus
// and play over the top — see internal/audio.

const (
	defaultBus    = "/run/soundtap/source.pcm"
	ampPowerDelay = 3 * time.Second // where the model names none of its own
	// ampMuteDelay is how long the amp stays unmuted after the pipeline stopped; muting on
	// the tick the source went away cut the amplifier with the last audio still in the DAC.
	// one value for every model. Stock's AmpMute delayDisable is shorter: 100 ms
	// in APConfig-rhino.xml (ST10), 500 ms in APConfig-spotty.xml and -mojo.xml (ST20/30).
	// Go per model if the slower mute ever matters; the sound itself does not change.
	ampMuteDelay = time.Second
	// sourceStartHold keeps an unmuted amp unmuted while a newly picked source starts.
	// A Spotify preset takes about two seconds to produce sound; muting after
	// ampMuteDelay and unmuting when it arrived made the amp pop on every switch.
	sourceStartHold = 5 * time.Second
)

// The Mixer's timing outside the PCM path.
const (
	fadeOutSteps     = 10                     // the volume ramp of FadeOut, in tenths
	fadeOutStep      = 10 * time.Millisecond  // one step of that ramp
	muteBeforePower  = 50 * time.Millisecond  // between the amp's mute and its power off
	dacRetryEvery    = 30 * time.Second       // how often a paused pump looks for the DAC again
	pumpRestartDelay = 2 * time.Second        // after the pump exits on an error
	pcmHealthEvery   = 10 * time.Second       // logPCMHealth's window
	ringFirstGuess   = 260 * time.Millisecond // the ST10's ring, until runChainMeter measures
)

// errMixerUnavailable is what FlushWait answers when no Mixer runs.
var errMixerUnavailable = errors.New("audio mixer unavailable")

func busPath() string {
	if p := os.Getenv("AUDIO_BUS"); p != "" {
		return p
	}

	return defaultBus
}

// audioTap is what the rest of the daemon may do to the running Mixer: drop the audio
// queued between the bus writers and the DAC, and read PCM flow counters.
type audioTap struct {
	FlushWait func(context.Context) error
	Flush     func()
	// NewSource is Flush for a source switch: the next source starts behind the full
	// prebuffer (audio.Mixer.NewSource).
	NewSource func()
	Discard   func(bool) // drops the bus unplayed while on (audio.Mixer.Discard)
	Queued    func() int // blocks in the jitter buffer
	// CutDAC mutes the DAC until the PCM queued past the Mixer has played out; a no-op
	// without a codec that takes the mute (codecVolume.Cut).
	CutDAC     func()
	Health     audioHealth
	Announcing func() bool // a chime or another clip is playing; nil without an arbiter
	// SetMultiroom switches the leader's delay on while a Snapcast listener or an output
	// plays along (lead), and the tap into snapserver only while a listener does.
	SetMultiroom  func(lead, listeners bool)
	SetChannel    func(audio.Channel)
	FadeOut       func()
	StreamEnded   func(bool)
	MarkStreamEnd func() <-chan struct{}
	// Downstream is the Snapcast latency this speaker asks for as a follower, its chain
	// from the source bus to the DAC (runChainMeter); LeaderTrim is, while it leads, what
	// its own delay misses the target by (leaderTrim).
	Downstream func() time.Duration
	LeaderTrim func() time.Duration
	// SoundDelay is how long after the Mixer wrote a block the speaker sounds it while it
	// leads (chainReport.SoundDelay).
	SoundDelay func() time.Duration
}

// noopTap is the tap the daemon runs with when there is no arbiter — the setup failed or
// the daemon runs without audio. Every field is non-nil: main wires these
// straight into callers that do not check.
func noopTap() audioTap {
	return audioTap{
		FlushWait:    func(context.Context) error { return errMixerUnavailable },
		Flush:        func() {},
		NewSource:    func() {},
		Discard:      func(bool) {},
		Queued:       func() int { return 0 },
		CutDAC:       func() {},
		SetMultiroom: func(bool, bool) {},
		SetChannel:   func(audio.Channel) {},
		FadeOut:      func() {},
		StreamEnded:  func(bool) {},
		Downstream:   func() time.Duration { return 0 },
		LeaderTrim:   func() time.Duration { return 0 },
		SoundDelay:   func() time.Duration { return 0 },
	}
}

// setupArbiter builds the Mixer + Arbiter, starts the DAC pump, and wires the
// notification hook and source-ownership tracker. Sink failures are supervised so
// the daemon keeps serving the API and can recover audio later.
func setupArbiter( //nolint:funlen // the audio chain's wiring, one part after the other
	ctx context.Context, speaker *speakerstate.Speaker, amp *ampControl, leaveMultiroom func(), paired func() bool,
	router *sourceRouter, log *slog.Logger,
) audioTap {
	bus := busPath()

	err := ensureFIFO(bus)
	if err != nil {
		log.Error("source bus fifo", "path", bus, "err", err)

		return noopTap()
	}

	dev := os.Getenv("AUDIO_DEV")
	if dev == "" {
		dev = board.AudioDev // the model's audio device (internal/hw/model)
	}

	mix, sinkBytesPerSecond := newArbiterMixer(speaker)

	var (
		shuttingDown      atomic.Bool
		ampDemand         atomic.Int32
		notificationReady atomic.Bool
		delayBlocks       atomic.Int64
		tapOn             atomic.Bool // this speaker leads: the leader's delay is on
		snapcastTap       atomic.Bool // a Snapcast listener plays along: snapserver gets the mix
		auxOwnsSink       atomic.Bool
		codec             atomic.Pointer[codecVolume]
		downstream        chainReport // from the source bus to the DAC
	)

	delay := newLeaderDelay(&tapOn, &delayBlocks)

	// Muted or at 0 the leader still feeds what plays along with it.
	mix.SetTapWanted(tapWanted(&snapcastTap))

	arb := audio.NewArbiter(mix, func(old string) {
		// Preempt the previous source so two daemons never write the bus at once.
		// Log-only until it is confirmed on hardware which signal each daemon
		// honours; runPlayer already yields the bus for TUNEIN, and external daemons
		// only emit during an active session, so double-writers are the rare case.
		log.Info("preempt source", "old", old)
	})

	startMcASPWatch(ctx, log)

	go runMixerPump(ctx, &mixerPump{
		mix: mix, dev: dev, bus: bus, delayBlocks: &delayBlocks, tapOn: &snapcastTap, auxOwnsSink: &auxOwnsSink,
		tapStalls: newTapStalls(sinkBytesPerSecond, log), log: log,
	})

	// The codec's gain pass needs the DAC clock the pump above provides — see codec_gain.go.
	// Then the volume moves into the codec, where stock has it: a step is heard at once
	// and the PCM keeps its full resolution at the lowest steps.
	// An image whose codec tool predates the coefficient argument refuses every try of the
	// first write and keeps the volume in the PCM. A write that fails only for want of the
	// clock is tried again, as the gain pass is.
	go applyCodecGain(ctx, mix.Health, log, func(command []string) {
		moveVolumeToCodec(ctx, mix, command, &delayBlocks, &codec, log)
	})

	// Volume is pushed, not polled. trackOwnership still reconciles it every 50 ms as
	// a safety net, but waiting for that tick put up to 50 ms between the key press
	// and the gain change, on top of the PCM already queued for the DAC. The hook runs
	// on the caller's goroutine (keypad, IR, API) and only takes the Mixer's mutex.
	speaker.OnVolume(func(level int) { arb.SetVolume(mixerLevel(level)) })

	var announcements announcementLifetime

	output := func() int { return speaker.StatusSnapshot().Output() }

	speaker.OnNotify(func(n *speakerstate.Notification) {
		announcements.Start(ctx, func(announceCtx context.Context) {
			playAnnouncement(announceCtx, arb, n, &ampDemand, &notificationReady, router, output, log)
		})
	})
	speaker.OnStandby(announcements.Stop)

	pipes := chainPipes{bus: bus, tap: os.Getenv("AUDIO_TAP"), tapBytesPerSecond: sinkBytesPerSecond}
	go runChainMeter(ctx, mix, pipes, delay, &downstream, log)
	go runTVShare(ctx, speaker, os.Getenv("AUDIO_TAP"), &snapcastTap, log)

	flags := ownershipFlags{
		shuttingDown: &shuttingDown, ampDemand: &ampDemand, notificationReady: &notificationReady,
		auxOwnsSink: &auxOwnsSink, paired: paired,
	}

	go trackOwnership(ctx, speaker, arb, mix.Health, amp, flags, leaveMultiroom, log)
	go logPCMHealth(ctx, mix, arb, sinkBytesPerSecond, log)

	log.Info("audio arbiter up", "dev", dev, "bus", bus)

	return audioTap{
		FlushWait: mix.FlushWait, Flush: mix.Flush, NewSource: mix.NewSource, Discard: mix.Discard,
		Queued: mix.Queued, Health: mix.Health, SetChannel: mix.SetChannel, Announcing: arb.Announcing,
		CutDAC: cutDAC(&codec, &delayBlocks, log), StreamEnded: mix.SetStreamEnded, MarkStreamEnd: mix.MarkStreamEnd,
		FadeOut: func() {
			shuttingDown.Store(true)
			fadeOutAndPowerDown(speaker, arb, amp.lines, &delayBlocks, log)
		},
		SetMultiroom: switchMultiroom(delay, &snapcastTap),
		Downstream:   downstream.Read,
		LeaderTrim:   downstream.Trim,
		SoundDelay:   downstream.SoundDelay,
	}
}

// newArbiterMixer is the Mixer at the model's prebuffer, the card's rate and the
// persisted volume and bass, and the bytes a second its sink takes.
func newArbiterMixer(speaker *speakerstate.Speaker) (*audio.Mixer, int) {
	mix := audio.NewMixer(io.Discard, true)
	mix.SetInputAllowed(func() bool {
		snap := speaker.StatusSnapshot()

		return snap.Source != sourceBluetooth || snap.PlayStatus != statusPaused
	})

	if board.Prebuffer > 0 {
		mix.SetPrebuffer(board.Prebuffer)
	}

	outputRate := audio.SampleRate

	rate, rateErr := strconv.Atoi(os.Getenv("AUDIO_PHYSICAL_RATE"))
	if rateErr == nil && rate > 0 {
		outputRate = rate
		mix.SetOutputRate(rate)
	}

	snapshot := speaker.StatusSnapshot()
	mix.SetVolume(snapshot.Output()) // start at persisted controls, not full-scale
	mix.SetBass(snapshot.Bass)

	return mix, audio.BytesPerSecond / audio.SampleRate * outputRate
}

// leaderDelay is whether this speaker leads (tapOn: a Snapcast listener or an output plays
// along) and the leader's delay, which switch together; snapserver itself is fed only for a
// listener (switchMultiroom). In what follows, the tap means leading, and gen also counts
// the feed's edges (feed). The chain meter moves the delay only under the same lock and only
// while the tap is on: a tap that closed after the meter's last look must not get back the
// hundreds of ms of delay that closing it took away, as the pump plays every block through
// it. Nor may a window of the last group move the delay of the next one: the last member
// leaving and a new one joining between two looks closes and opens the tap again, and gen
// tells the meter it is another tap.
type leaderDelay struct {
	mu     sync.Mutex
	tapOn  *atomic.Bool
	blocks *atomic.Int64
	gen    uint64 // counts the tap's edges and the feed's, under mu
	opened uint64 // gen at the tap's last edge, not the feed's
}

// newLeaderDelay switches tapOn and blocks together.
func newLeaderDelay(tapOn *atomic.Bool, blocks *atomic.Int64) *leaderDelay {
	d := new(leaderDelay)
	d.tapOn, d.blocks = tapOn, blocks

	return d
}

// on starts leading with a first guess at the leader's delay. Called on every
// WatchMultiroom tick: only a change sets the delay, or the chain meter's correction would
// be undone every 3 s.
func (d *leaderDelay) on() {
	d.mu.Lock()
	defer d.mu.Unlock()

	if !d.tapOn.Swap(true) {
		d.gen++
		d.opened = d.gen
		// A first guess (740 ms + the ST10's ~260 ms ring = snapcastBuffer) until
		// runChainMeter has measured this speaker's chain.
		d.blocks.Store(int64((snapcastBuffer - ringFirstGuess) / blockDuration))
	}
}

// off stops leading and drops the leader's delay.
func (d *leaderDelay) off() {
	d.mu.Lock()
	defer d.mu.Unlock()

	if d.tapOn.Swap(false) {
		d.gen++
		d.opened = d.gen
		d.blocks.Store(0)
	}
}

// feed switches the tap into snapserver while leading. The backlog the chain meter reads
// comes and goes with it, a step of tens of ms: gen counts it as another tap, so the meter
// starts its smoothed chain afresh instead of taking up to 40 s to believe the step.
//
//nolint:revive // flag-parameter: a setter, on is the feed's state asked for
func (d *leaderDelay) feed(snapcast *atomic.Bool, on bool) {
	d.mu.Lock()
	defer d.mu.Unlock()

	if snapcast.Swap(on) != on {
		d.gen++
	}
}

// state is whether the tap is on, and which opening or closing of it or of the feed this is.
func (d *leaderDelay) state() (bool, uint64) {
	d.mu.Lock()
	defer d.mu.Unlock()

	return d.tapOn.Load(), d.gen
}

// sameOpening reports whether the tap is on and has not closed or opened again since gen:
// only the feed may have moved. The delay of such a window still holds.
func (d *leaderDelay) sameOpening(gen uint64) bool {
	d.mu.Lock()
	defer d.mu.Unlock()

	return d.tapOn.Load() && gen >= d.opened
}

// whileOn runs move with the delay while the tap is on and still the opening gen, and
// reports whether it ran.
func (d *leaderDelay) whileOn(gen uint64, move func(blocks *atomic.Int64)) bool {
	d.mu.Lock()
	defer d.mu.Unlock()

	if !d.tapOn.Load() || d.gen != gen {
		return false
	}

	move(d.blocks)

	return true
}

// switchMultiroom is audioTap.SetMultiroom: the leader's delay follows lead, and the tap into
// snapserver follows listeners, on only while the delay is. Outputs of another kind take the mix
// from the Mixer itself (audio.MixTapper), so with only those playing along snapserver read and
// encoded the tap for nobody: 13-15 % of a single-core speaker's CPU at nice 5, behind the
// AirPlay sender. On the WLA it fell up to 880 ms behind, and each time logged a multiroom tap
// stall with nobody to hear one (2026-12-26). The delay goes on first and off last, so the tap
// never carries a block the leader's own sound was not delayed for.
func switchMultiroom(delay *leaderDelay, snapcast *atomic.Bool) func(lead, listeners bool) {
	return func(lead, listeners bool) {
		if !lead {
			snapcast.Store(false)
			delay.off()

			return
		}

		delay.on()
		delay.feed(snapcast, listeners)
	}
}

// moveVolumeToCodec moves the volume from the PCM into the codec, once the codec takes the
// first write; otherwise the volume stays in the PCM. The writer goes into codec, for the
// DAC mute at a source switch.
func moveVolumeToCodec(
	ctx context.Context, mix *audio.Mixer, command []string, delayBlocks *atomic.Int64,
	codec *atomic.Pointer[codecVolume], log *slog.Logger,
) {
	first := codecRetry{tries: codecGainAttempts, wait: codecWriteRetry}

	err := writeCodecGainTries(ctx, command, 1, first, mix.Health, log)
	if err != nil {
		log.Warn("codec takes no volume steps; volume stays in the PCM", "err", err)

		return
	}

	failed := func() { mix.SetCodecVolume(nil, nil) }
	volume := newCodecVolume(ctx, command, codecStep(), mix.Health, failed, log)
	codec.Store(volume)
	mix.SetCodecVolume(volume, func() time.Duration {
		return afterMixer(delayBlocks.Load())
	})
	log.Info("volume in the codec DSP")
}

// cutDAC is audioTap.CutDAC: the DAC stays muted until what is queued past the Mixer now
// has reached it, with fadeMargin for the estimate. Where soundtapd plays the DAC itself,
// it takes the ring back instead, and silences what the leader's delay still holds.
func cutDAC(codec *atomic.Pointer[codecVolume], delayBlocks *atomic.Int64, log *slog.Logger) func() {
	return func() {
		if c := codec.Load(); c != nil {
			c.Cut(time.Now().Add(afterMixer(delayBlocks.Load()) + fadeMargin))
		}

		if p := sinkPCM.Load(); p != nil {
			back := p.Cut(time.Duration(delayBlocks.Load())*blockDuration + fadeMargin)
			log.Info("DAC ring taken back", "ms", back.Milliseconds())
		}
	}
}

// fadeOutAndPowerDown ramps the volume to silence, waits for the faded blocks to reach the
// DAC, then mutes the amp and powers it off: the daemon is shutting down.
func fadeOutAndPowerDown(
	speaker *speakerstate.Speaker, arb *audio.Arbiter, lines *hw.Amp, delayBlocks *atomic.Int64, log *slog.Logger,
) {
	start := speaker.StatusSnapshot().Output()
	for step := fadeOutSteps - 1; step >= 0; step-- {
		arb.SetVolume(start * step / fadeOutSteps)
		time.Sleep(fadeOutStep)
	}
	// The ramp happens in the Mixer, but up to ~1.3 s of PCM sits downstream of it
	// (delayWriter, the pipe, aplay's 1 s ring). Muting now cut that full-level tail
	// and popped; wait until the faded blocks have reached the DAC. The margin covers
	// the period aplay holds between its read and its write.
	time.Sleep(afterMixer(delayBlocks.Load()) + fadeMargin)
	lines.SetMute(true, log)
	time.Sleep(muteBeforePower)
	lines.SetPowered(false, log)
}

// mixerPump is what the DAC pump runs on: the Mixer, the DAC device, the source bus, and
// the delay, tap and AUX switches its sink writers read.
type mixerPump struct {
	mix         *audio.Mixer
	dev, bus    string
	delayBlocks *atomic.Int64
	tapOn       *atomic.Bool
	auxOwnsSink *atomic.Bool // trackOwnership sets it; the ALSA sink follows it
	tapStalls   *tapStalls   // kept across the pump's restarts: a stall outlives a reopened DAC
	log         *slog.Logger
}

// runMixerPump feeds the source bus through the Mixer into the DAC and restarts it
// when the sink or the bus fails.
func runMixerPump(ctx context.Context, pump *mixerPump) {
	dev, log := pump.dev, pump.log
	// The Mixer runs at normal priority, on whatever thread the Go scheduler gives it. A
	// SCHED_FIFO thread (alpha.21) livelocked on one core: when the Mixer's write to aplay
	// returned while the garbage collector, on a normal-priority thread, was scanning the
	// Mixer's stack, exitsyscall spun on the scan bit with sched_yield, which never yields to
	// a normal task. The collector got the CPU only after the kernel's real-time budget
	// (950 ms a second) ran out, so aplay starved for about 1 s: a 630 ms xrun.

	dacMissing := false

	for ctx.Err() == nil {
		if _, ok := pumpRest.awake(ctx); !ok {
			return
		}

		if dacAbsent(dev) {
			if !dacMissing {
				log.Info("DAC unavailable; mixer paused", "dev", dev)

				dacMissing = true
			}

			if !sleepUnlessDone(ctx, dacRetryEvery) {
				return
			}

			continue
		}

		dacMissing = false
		// The pump runs until standby has lasted pumpRestAfter; a wake ends the rest.
		err := pumpUntilRestChanges(ctx, pump)

		if ctx.Err() != nil {
			return
		}

		if rest, _, _ := pumpRest.state(); rest {
			log.Info("mixer pump rests in standby")

			continue
		}

		log.Warn("mixer pump exited, restarting", "err", err)

		if !sleepUnlessDone(ctx, pumpRestartDelay) {
			return
		}
	}
}

// dacAbsent reports whether dev is a device node that does not exist (yet). An ALSA
// device is never absent here: aplay reports it.
func dacAbsent(dev string) bool {
	_, err := os.Stat(dev)

	return !strings.HasPrefix(dev, "alsa:") && os.IsNotExist(err)
}

// sleepUnlessDone waits for wait and reports false when ctx ends first.
func sleepUnlessDone(ctx context.Context, wait time.Duration) bool {
	select {
	case <-ctx.Done():
		return false
	case <-time.After(wait):
		return true
	}
}

// pumpUntilRestChanges runs pumpOnce until it fails or the pump's rest state changes.
func pumpUntilRestChanges(ctx context.Context, pump *mixerPump) error {
	pctx, cancel := context.WithCancel(ctx)
	defer cancel()

	_, _, changed := pumpRest.state()

	go func() {
		select {
		case <-changed:
			cancel()
		case <-pctx.Done():
		}
	}()

	return pumpOnce(pctx, pump)
}

// pumpOnce opens the DAC and runs the Mixer on the bus until either fails.
func pumpOnce(ctx context.Context, pump *mixerPump) error {
	mix, dev, bus, log := pump.mix, pump.dev, pump.bus, pump.log

	var (
		sink      io.Writer
		paced     bool
		closeSink func() error
		err       error
	)
	if strings.HasPrefix(dev, "alsa:") {
		sink, closeSink, err = openTimedSink(ctx, dev, mix.Flush, pump.auxOwnsSink, log)
	} else {
		var opened openedSink

		opened, err = openAudioSink(ctx, dev, defaultSinkTiming(), log)
		sink, paced, closeSink = opened.w, opened.paced, opened.close
	}

	if err != nil {
		log.Error("open DAC", "dev", dev, "err", err)

		return err
	}

	sink = newDelayWriter(sink, pump.delayBlocks)

	if tapPath := os.Getenv("AUDIO_TAP"); tapPath != "" {
		//nolint:gosec // AUDIO_TAP comes from the init script
		tap, tapErr := os.OpenFile(tapPath, os.O_RDWR|syscall.O_NONBLOCK, 0)
		if tapErr != nil {
			log.Warn("open audio tap", "path", tapPath, "err", tapErr)
		} else {
			setPipeSize(tap, audio.TapPipeBytes, "snapserver tap", log)

			primaryClose := closeSink
			sink = newTapWriter(sink, int(tap.Fd()), pump.tapOn, pump.tapStalls)
			closeSink = func() error {
				_ = tap.Close()

				return primaryClose()
			}
		}
	}

	mix.SetSink(sink, paced)
	// Run cannot interrupt a sink write that blocks (a DAC whose clock
	// stopped): closing the sink on cancellation releases it.
	closeSink = sync.OnceValue(closeSink)
	stopClose := context.AfterFunc(ctx, func() { _ = closeSink() })
	// Open the bus O_RDWR, not O_RDONLY: soundtapd then always holds a write handle, so
	// the FIFO never signals EOF when a source (e.g. TuneIn's ffmpeg on a station
	// switch, or an ended AirPlay session) closes its writer — the read just blocks
	// until the next source writes. With O_RDONLY the feeder would hit EOF on the first
	// gap and die, leaving the bus permanently silent. We never write this handle.
	busFile, openErr := os.OpenFile(bus, os.O_RDWR|syscall.O_NONBLOCK, 0)
	if openErr != nil {
		err = openErr
	} else {
		// Keep the bus shallow: the jitter buffer that absorbs scheduling
		// noise now lives in the Mixer, where a flush can reach it. A deep
		// kernel pipe would just be un-droppable latency in front of it.
		setPipeSize(busFile, audio.BusPipeBytes, "source bus", log)
		err = mix.Run(ctx, busFile)
		_ = busFile.Close()
	}

	stopClose()

	if closeErr := closeSink(); err == nil {
		err = closeErr
	}

	return err
}

// healthyLogEvery is how often a clean 10 s window is still logged. At one ~430-byte line
// every 10 s, healthy playback filled two thirds of the 32 KiB log tail kept on flash for
// after a crash, pushing out the lines that explain it.
const healthyLogEvery = time.Minute

// logHealthWindow reports whether a 10 s window goes to the log: always when it had
// silence, an underrun or a new owner, and otherwise once per healthyLogEvery.
func logHealthWindow(owner, loggedOwner string, silence int64, underruns uint64, sinceLogged time.Duration) bool {
	return silence != 0 || underruns != 0 || owner != loggedOwner || sinceLogged >= healthyLogEvery
}

// followerSilence is how many of a health window's mixed blocks a follower played without
// sound while its leader said it plays: blocks with no source block, or one of zeros. It
// counts the source, not the mix: a muted follower mixes zeros while the leader's sound
// reaches it. A paused or buffering leader counts nothing; a window wholly silent while
// the leader plays counts in full, as in the 22 s of silence of 2 January 2027.
// ponytail: a silent stretch in the music counts too; telling it from a hole needs the
// leader's own silence counters next to these.
//
//nolint:revive // flag-parameter: whether the leader plays is the fact counted, not a mode
func followerSilence(owner string, leaderPlays bool, mixedBlocks, sourceNonzeroBlocks uint64) uint64 {
	if owner != sourceMultiroom || !leaderPlays || sourceNonzeroBlocks >= mixedBlocks {
		return 0
	}

	return mixedBlocks - sourceNonzeroBlocks
}

// logPCMHealth logs the Mixer's counters every 10 s while audio moves and something is
// off, and once a minute while it is clean.
//
// Health telemetry. The counters are cumulative, but every question anyone actually
// asks of them is about a rate: is the source keeping up with real time, and how much
// silence did the Mixer have to invent to cover it. Doing that arithmetic by hand off
// a log line is error-prone — two passes over the same log gave two different answers
// — so report the derived numbers alongside the raw ones.
func logPCMHealth(ctx context.Context, mix *audio.Mixer, arb *audio.Arbiter, sinkBytesPerSecond int, log *slog.Logger) {
	ticker := time.NewTicker(pcmHealthEvery)
	defer ticker.Stop()

	last, lastAt := mix.Health(), time.Now()
	loggedOwner, loggedAt := "", time.Time{}

	for {
		select {
		case <-ctx.Done():
			return
		case now := <-ticker.C:
			health := mix.Health()

			owner := arb.Owner()

			moved := health.SourceBytes != last.SourceBytes || health.SinkNonzeroBlocks != last.SinkNonzeroBlocks
			if owner != "" || moved {
				elapsed := now.Sub(lastAt)
				// Blocks the Mixer wrote with no source audio behind them: the
				// audible dropouts, and not the same thing as Underruns, which only
				// counts the transition into a dry buffer and not the time spent
				// there.
				mixedBlocks := (health.MixedBytes - last.MixedBytes) / audio.BlockBytes
				//nolint:gosec // 10 s of blocks
				silence := int64(mixedBlocks) - int64(health.MixedNonzeroBlocks-last.MixedNonzeroBlocks)
				heard := health.SourceNonzeroBlocks - last.SourceNonzeroBlocks
				counters.FollowerSilenceBlocks.Add(followerSilence(owner, leaderPlays.Load(), mixedBlocks, heard))
				// The precise rates and the queue depth come first: the debug bundle
				// cuts long lines, and a drift of 0.5 % hides inside a rounded percent.
				perSec := func(d uint64) int64 { return int64(float64(d) / elapsed.Seconds()) }

				if !logHealthWindow(owner, loggedOwner, silence, health.Underruns-last.Underruns, now.Sub(loggedAt)) {
					last, lastAt = health, now

					continue
				}

				loggedOwner, loggedAt = owner, now
				log.Info("audio pcm health", "owner", owner,
					"silence_blocks", silence, "underruns_delta", health.Underruns-last.Underruns,
					"source_Bps", perSec(health.SourceBytes-last.SourceBytes),
					// The highest AUX peak since the last logged line: the input's noise floor
					// when nothing plays (model.AuxQuietLevel). 0 on every other source.
					"source_peak", mix.TakeSourcePeak(),
					"mixed_Bps", perSec(health.MixedBytes-last.MixedBytes),
					"sink_Bps", perSec(health.SinkBytes-last.SinkBytes),
					"queued", mix.Queued(),
					"tap_stalls", counters.TapStalls.Load(),
					"tap_dropped_frames", counters.TapDroppedFrames.Load(),
					"tap_late_frames", counters.TapLateFrames.Load(),
					"follower_silence_blocks", counters.FollowerSilenceBlocks.Load(),
					"source_realtime_pct",
					realtimePct(health.SourceBytes-last.SourceBytes, elapsed, audio.BytesPerSecond),
					"sink_realtime_pct", realtimePct(health.SinkBytes-last.SinkBytes, elapsed, sinkBytesPerSecond),
					"underruns", health.Underruns,
					"source_bytes", health.SourceBytes, "source_nonzero_blocks", health.SourceNonzeroBlocks,
					"mixed_bytes", health.MixedBytes, "mixed_nonzero_blocks", health.MixedNonzeroBlocks,
					"sink_bytes", health.SinkBytes, "sink_nonzero_blocks", health.SinkNonzeroBlocks)
			}

			last, lastAt = health, now
		}
	}
}

// fadeMargin is added to the measured chain before FadeOut mutes.
const fadeMargin = 150 * time.Millisecond

// auxLiveBuffer is AUX's live buffer. The line input comes off the codec that plays it,
// one clock and no network, so the 2 s prebuffer (6 s on the ST20) only made a TV on
// AUX that late. Since the capture opens at the playback rate, 60 ms held a
// 30-minute loopback soak on the Wireless Link with no underrun; 200 ms before
// that was the biggest part of AUX's delay after the DAC's own ring.
const auxLiveBuffer = 60 * time.Millisecond

// liveBuffer is the Mixer's live buffer for source, 0 for a source it prebuffers.
func liveBuffer(source string) time.Duration {
	switch source {
	case sourceMultiroom:
		return audio.FollowerBuffer
	case sourceAux:
		return auxLiveBuffer
	}

	return 0
}

// announcementLifetime keeps one decoder alive. Cancelling its context closes
// ffmpeg's pipe and releases its goroutine, descriptor, and amp demand promptly.
type announcementLifetime struct {
	mu     sync.Mutex
	cancel context.CancelFunc
}

func (a *announcementLifetime) Start(ctx context.Context, play func(context.Context)) {
	a.mu.Lock()
	if a.cancel != nil {
		a.cancel()
	}

	playCtx, cancel := context.WithCancel(ctx)
	a.cancel = cancel
	a.mu.Unlock()

	go func() {
		defer cancel()

		play(playCtx)
	}()
}

// Stop ends the announcement that is playing, if any. Turning the speaker off silences
// it like any other sound. It only cancels a context, so it may run on the
// speaker state's goroutine.
func (a *announcementLifetime) Stop() {
	a.mu.Lock()
	if a.cancel != nil {
		a.cancel()
	}
	a.mu.Unlock()
}
