// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package main

import (
	"cmp"
	"context"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"strconv"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/stein155/soundtap/app/internal/audio"
	"github.com/stein155/soundtap/app/internal/childproc"
	"github.com/stein155/soundtap/app/internal/counters"
	"github.com/stein155/soundtap/app/internal/hw"
	"github.com/stein155/soundtap/app/internal/player"
	"github.com/stein155/soundtap/app/internal/safehttp"
	"github.com/stein155/soundtap/app/internal/speakerstate"
	"github.com/stein155/soundtap/app/internal/supervise"
)

// announcementLimit bounds one announcement, from the wait for the amp to the clip's end.
const announcementLimit = 60 * time.Second

// audioReadyPoll is how often waitForAudioReady looks at the amp and codec.
const audioReadyPoll = 10 * time.Millisecond

// Modes of the source bus FIFO and the directory it is made in.
const (
	fifoDirMode = 0o755
	fifoMode    = 0o600
)

// playAnnouncement decodes the clip URL to raw PCM and hands it to the arbiter, which
// ducks the bus, mixes it over the top, and restores when ffmpeg (and thus the clip)
// ends.
func playAnnouncement(
	ctx context.Context,
	arb *audio.Arbiter,
	notification *speakerstate.Notification,
	ampDemand *atomic.Int32,
	notificationReady *atomic.Bool,
	router *sourceRouter,
	output func() int,
	log *slog.Logger,
) {
	cctx, cancel := context.WithTimeout(ctx, announcementLimit)
	defer cancel()

	ampDemand.Add(1)
	defer ampDemand.Add(-1)

	wakeOwnership()
	// Held across the whole clip, including the wait for the amp, so the source route
	// keeps the codec on the PCM path until the last sample is out.
	router.announcementDemand(1)
	defer router.announcementDemand(-1)

	if !waitForAudioReady(cctx, notificationReady) {
		return
	}
	// Same probe limits as playback: a chime must not spend five seconds in
	// avformat_find_stream_info before the first sample.
	cmd := exec.CommandContext(cctx, "ffmpeg", "-nostdin", "-loglevel", "warning",
		"-probesize", "32768", "-analyzeduration", "0",
		"-rw_timeout", "15000000", "-max_redirects", "0",
		"-protocol_whitelist", player.FFmpegProtocols, "-i", notification.URL,
		"-f", "s16le", "-ar", strconv.Itoa(audio.SampleRate), "-ac", "2",
		"-flush_packets", "1", "pipe:1")

	cmd.Stderr = supervise.ChildLog("ffmpeg")

	err := childproc.RunAs(cmd, decoderUser)
	if err != nil {
		log.Warn("announcement decoder", "err", err)

		return
	}

	out, err := cmd.StdoutPipe()
	if err != nil {
		log.Error("announce pipe", "err", err)

		return
	}

	err = cmd.Start()
	if err != nil {
		log.Error("announce ffmpeg start", "err", err)

		return
	}
	// Through the same curve as the music, so that a chime at the listening volume really
	// is as loud as what it interrupts. A linear volume/ceiling put one at 14 about 49 dB
	// above the music at 14.
	gain := announceGain(notification.Volume, output(), volumePastBus())
	log.Info("announce", "url", safehttp.LogURL(notification.URL), "gain", gain)

	// Signal EOF so we only Wait() (which closes the stdout pipe) once the Mixer has
	// drained the whole clip — otherwise the last ~1/3s of every announcement is cut.
	done := make(chan struct{})
	arb.Announce(&eofSignal{r: out, done: done}, gain)

	select {
	case <-done:
	case <-cctx.Done():
	}

	_ = cmd.Wait()
}

// announceGain is the gain of a clip asked at volume asked, mixed in past the music's volume.
// Where SoundTap applies the volume that is the asked volume's own gain. Where the soundbar
// processor or the adapter's host applies the listening volume (output) after the bus, to the
// clip too, the clip takes only the step from the listening volume to its own: at the
// listening volume unity, so it is as loud as the music, and never above unity, so never
// louder than asked. A muted or silent output leaves nothing to divide by: unity, which the
// output silences as it does the music.
//
//nolint:revive // flag-parameter: past says who applies the volume, the one thing the gain turns on.
func announceGain(asked, output int, past bool) float64 {
	gain := audio.VolumeGain(asked)
	if !past {
		return gain
	}

	listening := audio.VolumeGain(output)
	if listening <= gain {
		return 1
	}

	return gain / listening
}

func waitForAudioReady(ctx context.Context, ready *atomic.Bool) bool {
	ticker := time.NewTicker(audioReadyPoll)
	defer ticker.Stop()

	for !ready.Load() {
		select {
		case <-ctx.Done():
			return false
		case <-ticker.C:
		}
	}

	return true
}

// eofSignal closes done the first time the wrapped reader reports EOF.
type eofSignal struct {
	r    io.Reader
	done chan struct{}
	once sync.Once
}

func (e *eofSignal) Read(p []byte) (int, error) {
	n, err := e.r.Read(p)
	if err == io.EOF {
		e.once.Do(func() { close(e.done) })
	}

	return n, err //nolint:wrapcheck // a reader passes its source's io.EOF on as is
}

// ownershipWake gets trackOwnership out of its settled wait for demand speakerstate does
// not signal: an announcement needs the amp now, not at the next slow step.
//
//nolint:gochecknoglobals // process-wide state: announcements wake the one ownership loop
var ownershipWake = make(chan struct{}, 1)

func wakeOwnership() {
	select {
	case ownershipWake <- struct{}{}:
	default:
	}
}

// Steps of trackOwnership: fast while anything is in motion, settled otherwise.
const (
	ownershipFastStep    = 50 * time.Millisecond
	ownershipSettledStep = time.Second
)

// ownershipFlags are the arbiter's shared flags trackOwnership reads and drives: the
// daemon shutting down, the announcements' amplifier demand and whether an announcement
// may start, and whether AUX owns the DAC sink (the sink then reopens on auxSinkTiming).
type ownershipFlags struct {
	shuttingDown      *atomic.Bool
	ampDemand         *atomic.Int32
	notificationReady *atomic.Bool
	auxOwnsSink       *atomic.Bool
	paired            func() bool // half of a stereo pair
}

// ampDrive is what trackOwnership drives the amplifier through: the speaker's ampControl,
// and in a test a recorder of the line edges.
type ampDrive interface {
	setMute(muted bool, log *slog.Logger)
	setPowered(powered bool, log *slog.Logger) bool
	hasPower() bool
	faulted() bool
	setSourceTrim(arb *audio.Arbiter, source string)
}

// trackOwnership follows speaker state and keeps the arbiter's exclusive owner, master
// volume, and amp mute in sync. It steps every 50 ms while anything is in motion (audio,
// an announcement, the amp or mute sequence); settled in standby it waits for a state
// change, with a slow step for what speakerstate does not signal (amp faults).
func trackOwnership(
	ctx context.Context,
	speaker *speakerstate.Speaker,
	arb *audio.Arbiter,
	health audioHealth,
	amp ampDrive,
	flags ownershipFlags,
	leaveMultiroom func(),
	log *slog.Logger,
) {
	shuttingDown, ampDemand, notificationReady := flags.shuttingDown, flags.ampDemand, flags.notificationReady
	// The rest of the tracker starts at its zero value: no source yet, nothing flowing.
	var tracker ownershipTracker

	tracker.arb, tracker.health, tracker.log = arb, health, log
	tracker.ampDemand, tracker.notificationReady, tracker.leaveMultiroom = ampDemand, notificationReady, leaveMultiroom
	tracker.lines, tracker.auxOwnsSink, tracker.paired = amp, flags.auxOwnsSink, flags.paired
	tracker.amp.enabled = amp.hasPower()
	tracker.amp.delay = cmp.Or(board.AmpPowerDelay, ampPowerDelay)
	tracker.mute.muted = true // the boot script leaves the amp muted
	step := ownershipFastStep

	for {
		changed := speaker.Changed()
		select {
		case <-ctx.Done():
			notificationReady.Store(false)
			amp.setMute(true, log)
			amp.setPowered(false, log)

			return
		case <-changed:
		case <-ownershipWake:
		case <-time.After(step):
		}

		snap := speaker.StatusSnapshot()

		if shuttingDown.Load() {
			continue
		}

		step = tracker.tick(&snap)
	}
}

// ownershipTracker is trackOwnership's state between its steps.
type ownershipTracker struct {
	arb               *audio.Arbiter
	lines             ampDrive
	health            audioHealth
	ampDemand         *atomic.Int32
	notificationReady *atomic.Bool
	auxOwnsSink       *atomic.Bool
	leaveMultiroom    func()
	paired            func() bool // half of a stereo pair; nil for never
	log               *slog.Logger

	last         string       // the source of the previous step
	selection    uint64       // its Selection
	flowBase     audio.Health // the counts at the last source change
	changedAt    time.Time    // when the source last changed
	audioFlowing bool         // the source's PCM reached the sink since the change
	soundLogged  bool
	playLogged   bool // the source's first audio left the jitter buffer since the change
	settle       sinkSettle
	amp          ampSequence
	mute         muteDelay
	idleSince    time.Time // since when the amp has had nothing to do
}

// tick is one step: it applies snap and returns how long to wait for the next one.
func (tr *ownershipTracker) tick(snap *speakerstate.StatusSnapshot) time.Duration {
	// Reconciliation only: sp.OnVolume already pushed this the moment it changed.
	// Kept so a missed hook (a source that mutates state another way) cannot leave
	// the gain stale for as long as playback lasts.
	tr.arb.SetVolume(mixerLevel(snap.Output()))
	tr.arb.SetBass(snap.Bass)

	idle := idleSource(snap.Source)
	tr.noteSource(snap)

	tr.followSound(snap.Source)

	announcing := tr.arb.Announcing()
	moment := ownershipMoment{
		idle:       idle,
		ampIdle:    idle && !announcing && tr.ampDemand.Load() == 0,
		announcing: announcing,
		starting:   stillStarting(tr.arb.Held(), snap.PlayStatus),
		now:        time.Now(),
	}

	tr.trackIdle(moment.ampIdle, moment.now)

	pumpRest.set(pumpMayRest(moment.ampIdle, tr.idleSince, moment.now, codecOutputReady(), tvSharing.Load()))

	amp := tr.driveAmp(moment)

	settledIdle := moment.ampIdle && !amp.powered && amp.muted && amp.want
	// Steady playback is settled too: a source change, an announcement and an amp
	// fault all wake or act without this loop, and 20 wakeups a second cost CPU the
	// multiroom leader does not have.
	steadyPlay := !idle && tr.audioFlowing && !announcing && amp.ready && !amp.muted && !amp.want
	if settledIdle || steadyPlay {
		return ownershipSettledStep
	}

	return ownershipFastStep
}

// ownershipMoment is what one step decides from: whether the source and the amp have
// nothing to do, whether an announcement plays, and when the step is.
type ownershipMoment struct {
	idle, ampIdle, announcing bool
	starting                  bool // the source says it is still starting (see stillStarting)
	now                       time.Time
}

// ownershipAmp is what driveAmp did to the amplifier.
type ownershipAmp struct {
	powered, ready bool // the amp's power line, and whether it has warmed up
	muted, want    bool // the mute as set, and whether a mute was wanted
}

// followSound notes when the source's PCM reaches the sink after a change.
func (tr *ownershipTracker) followSound(source string) {
	if !idleSource(source) && !tr.audioFlowing {
		now := tr.health()
		tr.audioFlowing = pcmFlowStarted(&tr.flowBase, &now)
	}
	// Timed from the switch, before any volume or mute: a muted speaker at volume 0 says
	// how long a preset took to start too, which the DAC line cannot.
	// The old source's queued audio plays on until the switch's flush, so this waits for the
	// Mixer's own count of new sources that started.
	if !idleSource(source) && !tr.playLogged && tr.health().NewSourceStarts > tr.flowBase.NewSourceStarts {
		tr.playLogged = true

		tr.log.Info("source audio plays", "source", source, "after_ms", time.Since(tr.changedAt).Milliseconds())
	}
	// A held follower's sink carries only the join chime, not the source: its sound
	// reaches the DAC once the hold ends.
	if tr.audioFlowing && !tr.soundLogged && !tr.arb.Held() {
		tr.soundLogged = true

		tr.log.Info("source sound reaches the DAC", "source", source)
	}
}

// driveAmp steps the amp's power sequence and mute for moment and sets both lines.
func (tr *ownershipTracker) driveAmp(moment ownershipMoment) ownershipAmp {
	_, powered, ampReady := tr.amp.step(moment.ampIdle, moment.now)
	if !tr.lines.setPowered(powered, tr.log) && powered {
		tr.amp.powerUnavailable(moment.now)

		ampReady = false
	}

	ampFault := tr.lines.faulted()
	codecReady := codecOutputReady()
	tr.notificationReady.Store(ampReady && codecReady && !ampFault)

	starting := holdForStart(moment.idle, tr.mute.muted, moment.starting, moment.now.Sub(tr.changedAt))
	// A muted amp opens on sound that keeps coming, not on its first block: after the
	// pump's rest the DAC can still run dry once while it starts (an ST20 underrun
	// right after the unmute, heard as a pop on 2026-11-22).
	sounding := tr.audioFlowing &&
		(!tr.mute.muted || tr.settle.step(tr.health().SinkNonzeroBlocks, counters.ALSAUnderruns.Load()))
	want := shouldMute(ampFault, moment.ampIdle, codecReady, sounding || moment.announcing || starting, ampReady)
	muted := tr.mute.step(want, ampFault || !powered, moment.now)
	tr.lines.setMute(muted, tr.log)

	return ownershipAmp{powered: powered, ready: ampReady, muted: muted, want: want}
}

// The origins, as speakerstate names them, of a source picked on this speaker: a key on it
// or its remote, and the app.
const (
	originKey = "key"
	originWeb = "web"
)

// leavesGroupStandby says whether a follower that kept its follow through its group's
// standby leaves the group for source. Still following, it kept its outputs silent
// (2026-12-26), so it leaves for what the owner picked on it, with a key or in the app.
// An alarm, a wake, the TV, the adapter's host or a phone that starts AirPlay, Spotify or
// Bluetooth leaves the group as it was, and so does a half of a stereo pair: the pair
// acts as one speaker, and a key its slow leader did not take played here.
func (tr *ownershipTracker) leavesGroupStandby(source, origin string) bool {
	if source == sourceMultiroom || idleSource(source) || tr.paired != nil && tr.paired() {
		return false
	}

	return origin == originKey || origin == originWeb
}

// idleSource is a source that plays nothing: standby, or none yet.
func idleSource(source string) bool {
	return source == sourceStandby || source == ""
}

// trackIdle keeps idleSince: since when the amp has had nothing to do, zero while it has.
func (tr *ownershipTracker) trackIdle(ampIdle bool, now time.Time) {
	switch {
	case !ampIdle:
		tr.idleSince = time.Time{}
	case tr.idleSince.IsZero():
		tr.idleSince = now
	default: // still idle since idleSince
	}
}

// noteSource takes a change of source, or of what the source plays.
func (tr *ownershipTracker) noteSource(snap *speakerstate.StatusSnapshot) {
	picked := snap.Selection != tr.selection
	tr.selection = snap.Selection

	switch {
	case snap.Source != tr.last:
		tr.switchSource(snap.Source, snap.SourceOrigin)
	case picked && tr.leavesGroupStandby(snap.Source, snap.SourceOrigin):
		tr.leaveMultiroom() // a pick on the source an alarm or a wake had started
	default: // the same source, playing what it played
	}
}

// switchSource preempts and hands ownership over on an actual source change; origin is
// what made it, as speakerstate names it.
func (tr *ownershipTracker) switchSource(source, origin string) {
	// A follower that picks another source stops following. Left running, its
	// snapclient kept writing the leader's stream into the bus under the new
	// source: the ST10 stuttered and the ST20 crackled (2026-09-29).
	if tr.last == sourceMultiroom || tr.leavesGroupStandby(source, origin) {
		tr.leaveMultiroom() // reads the follow now; the leave runs on its own goroutine
	}
	// A follower's handoff to another source is over once its source changed.
	followYielded.Store(false)
	// snapclient runs on MULTIROOM as a follower, and otherwise only as a leader's
	// anchor: each change may start or park it.
	if source == sourceMultiroom {
		wakeSnapclient()
	} else {
		pokeSnapclient()
	}

	tr.last = source
	tr.arb.SetLive(liveBuffer(source))
	tr.arb.SetClockTrim(source == sourceMultiroom)
	tr.auxOwnsSink.Store(source == sourceAux)
	tr.arb.SetQuietLevel(auxQuiet(source)) // AUX's silence is its noise floor, for auto-off
	tr.lines.setSourceTrim(tr.arb, source)

	if source == sourceAux {
		tr.arb.Unhold() // nothing to sync with; only the fade-in of a held source
	}

	tr.flowBase = tr.health()
	tr.changedAt = time.Now()
	tr.audioFlowing, tr.soundLogged, tr.playLogged = false, false, false
	tr.settle = sinkSettle{}

	if idleSource(source) {
		tr.arb.Release(tr.arb.Owner())
	} else {
		tr.arb.Acquire(source)
	}
	// With amp mute, amp power and codec volume, the order a pop is read from.
	tr.log.Info("source switch", "source", source, "held", tr.arb.Held())
}

// ampSequence keeps the ST20 amp muted around its slow standby line without blocking
// the ownership loop. Stock gives the amplifier three seconds to shut down and wake, on the
// SoundTouch 30 four (model.AmpPowerDelay).
type ampSequence struct {
	enabled     bool
	delay       time.Duration
	initialized bool
	idle        bool
	powered     bool
	ready       bool
	warm        bool
	changedAt   time.Time
}

// step returns whether the amp-power GPIO must change, its new value, and whether
// the mute may be released. Initialization always reconciles power explicitly because
// the service supervisor can restart the daemon after a prior process powered it down.
//
//nolint:revive // idle is the amplifier's input state, not a control flag
func (a *ampSequence) step(idle bool, now time.Time) (bool, bool, bool) {
	if !a.enabled {
		return false, false, true
	}

	if !a.initialized {
		a.initialized = true
		a.idle = idle
		a.powered = true
		a.ready = false
		a.changedAt = now

		return true, true, a.ready
	}

	if idle != a.idle {
		a.idle = idle
		a.changedAt = now

		a.ready = false
		if !idle && !a.powered {
			a.powered = true
			a.warm = false

			return true, true, false
		}

		if !idle {
			a.ready = a.warm // a short standby does not cool a powered amplifier
		}

		return false, a.powered, a.ready
	}

	if idle && a.powered && now.Sub(a.changedAt) >= a.delay {
		a.powered = false
		a.warm = false

		return true, false, false
	}

	if !idle && a.powered && !a.ready && now.Sub(a.changedAt) >= a.delay {
		a.ready = true
		a.warm = true
	}

	return false, a.powered, a.ready
}

// powerUnavailable is an amp-power write that failed: the amp counts as cold and not ready.
func (a *ampSequence) powerUnavailable(now time.Time) {
	a.ready = false
	a.warm = false
	a.changedAt = now
}

// shouldMute is the amp mute decision trackOwnership applies on every tick.
//
// An asserted amp fault has to be part of this expression, not merely a one-shot
// setMute from runAmpFault: trackOwnership rewrites the mute GPIO every 50 ms, so a
// mute it does not know about is undone within one tick and the protection does
// nothing. While the fault is latched the amp stays muted whatever the source state
// says; runAmpFault clears the latch on the falling edge and the normal state resumes
// on the next tick.
//
// The rest keeps the amp off while the DAC carries only startup silence — ST20
// otherwise emits a loud transient before the decoder's first PCM block reaches McASP.
func shouldMute(ampFault, idle, codecReady, audioFlowing, ampReady bool) bool {
	return ampFault || idle || !codecReady || !audioFlowing || !ampReady
}

// unmuteSettleBlocks is how much sound (in Mixer blocks, about 300 ms) the sink carries
// without an ALSA underrun before a muted amp opens on it.
const unmuteSettleBlocks = 15

// sinkSettle times that window. An underrun inside it starts the window again, so the
// amp opens only on a DAC that has kept up for the whole of it.
type sinkSettle struct {
	started     bool
	base, xruns uint64
}

// step takes the sink's nonzero block count and the ALSA underrun count, and reports
// whether the window is over.
func (s *sinkSettle) step(sinkBlocks, xruns uint64) bool {
	if !s.started || xruns != s.xruns {
		s.started, s.base, s.xruns = true, sinkBlocks, xruns
	}

	return sinkBlocks-s.base >= unmuteSettleBlocks
}

// stillStarting reports a source that is starting for longer than sourceStartHold: a
// multiroom follower held until it is in sync, or a source in BUFFERING_STATE, such as a
// radio station whose read-ahead waits for up to 8 s of audio before it plays.
func stillStarting(held bool, playStatus string) bool {
	return held || playStatus == playBuffering
}

// holdForStart reports whether a source that has not produced sound yet still counts as
// playing: only while it starts, and only if the amp was not already muted. A held
// multiroom follower is still starting until it is in sync, which takes longer than
// sourceStartHold: muting it on the way and unmuting at the fade-in popped the ST20.
func holdForStart(idle, muted, held bool, sinceChange time.Duration) bool {
	return !idle && !muted && (held || sinceChange < sourceStartHold)
}

// muteDelay holds a mute back by ampMuteDelay, so the amplifier is cut on silence
// rather than on the tail of what just stopped. A fault, or an amplifier losing power,
// mutes at once; so does anything that stays wanted, and a want that goes away inside
// the delay (a quick source switch) never mutes at all. Unmuting is never delayed.
type muteDelay struct {
	muted     bool
	wantSince time.Time
}

func (m *muteDelay) step(want, urgent bool, now time.Time) bool {
	switch {
	case !want:
		m.muted = false
		m.wantSince = time.Time{}
	case m.muted:
	case urgent:
		m.muted = true
	case m.wantSince.IsZero():
		m.wantSince = now
	case now.Sub(m.wantSince) >= ampMuteDelay:
		m.muted = true
	default: // wanted for less than ampMuteDelay yet
	}

	return m.muted
}

func pcmFlowStarted(base, current *audio.Health) bool {
	return current.SourceNonzeroBlocks > base.SourceNonzeroBlocks &&
		current.SinkNonzeroBlocks > base.SinkNonzeroBlocks
}

// ensureFIFO makes a FIFO at path if it isn't one already.
func ensureFIFO(path string) error {
	fi, err := os.Stat(path)
	if err == nil {
		if fi.Mode()&os.ModeNamedPipe != 0 {
			return nil
		}

		removeErr := os.Remove(path)
		if removeErr != nil {
			return fmt.Errorf("replace %s with a FIFO: %w", path, removeErr)
		}
	}

	err = os.MkdirAll(dirOf(path), fifoDirMode)
	if err != nil {
		return fmt.Errorf("FIFO directory: %w", err)
	}

	return mkfifo(path)
}

// ensureDACStreaming claims the McASP DMA clock so raw writes to /dev/snd/snd_shelby drain.
// Ownership tracking controls mute separately; opening the DAC must stay silent in standby.
// Best-effort: on a device we don't manage (dev != the shelby DAC) or in QEMU the sysfs
// paths are absent and the writes no-op with a warning.
func ensureDACStreaming(dev string, log *slog.Logger) {
	if dev != board.AudioDev {
		return // custom AUDIO_DEV (test/tap) — don't poke the real DAC's sysfs
	}

	initAudio(log) // aic3256 codec config (idempotent; skipped if AUDIO_NOINIT)

	if board.ShelbySource != "" {
		_ = hw.SysfsWrite(board.ShelbySource, "wifi", log) // McASP DMA clock — written directly, not AUDIO_NOINIT-gated
	}
}

func mkfifo(path string) error {
	err := syscall.Mkfifo(path, fifoMode)
	if err != nil {
		return fmt.Errorf("mkfifo %s: %w", path, err)
	}

	return nil
}

func dirOf(p string) string {
	for i := len(p) - 1; i >= 0; i-- {
		if p[i] == '/' {
			return p[:i]
		}
	}

	return "."
}
