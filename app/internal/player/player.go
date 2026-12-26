// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

// Package player plays the sources soundtapd decodes itself, radio (TUNEIN) and UPnP,
// through ffmpeg into the audio sink: it resolves a station to its streams, reads a radio
// stream ahead, confirms that audio reaches the DAC, and retries a stream that fails.
package player

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/stein155/soundtap/app/internal/audio"
	"github.com/stein155/soundtap/app/internal/readahead"
	"github.com/stein155/soundtap/app/internal/safego"
	"github.com/stein155/soundtap/app/internal/safehttp"
	"github.com/stein155/soundtap/app/internal/speaker"
	"github.com/stein155/soundtap/app/internal/speakerstate"
	"github.com/stein155/soundtap/app/internal/supervise"
	"github.com/stein155/soundtap/app/internal/upnp"
)

// The source names and play statuses the player acts on, as they appear in the API.
const (
	sourceTuneIn  = "TUNEIN"
	sourceUPnP    = "UPNP"
	statusPaused  = "PAUSE_STATE"
	defaultFormat = "s16le"
)

// Config is what the player plays into.
type Config struct {
	// Sink is where the decoder writes: the Mixer's source bus. The bus stays fixed at S16_LE
	// at audio.SampleRate; the Mixer owns the DAC, applies the volume, does the ducking and
	// drives the amp mute (via the ownership tracker) -- TuneIn stopping must not mute
	// AirPlay or Bluetooth.
	Sink string
	// Health reports cumulative PCM flow, so the player can tell "ffmpeg is running"
	// apart from "audio is actually reaching the DAC". nil when the Mixer could not start.
	Health func() audio.Health
	// Flush drops whatever is still queued between the bus and the DAC. nil when the Mixer
	// could not start.
	Flush func()
	// StreamEnded tells the Mixer the decoder wrote its last block (true) or a new one
	// starts (false), so the tail running out is not counted as an underrun. nil when the
	// Mixer could not start.
	StreamEnded func(ended bool)
	// MarkStreamEnd signals when the mixer has written the last source block.
	MarkStreamEnd func() <-chan struct{}
	// Receivers are the external receivers' processes: a stream selected over one stops it.
	Receivers *supervise.Processes
	// Handoff hands the bus from the previous source to the next (soundtapd's source
	// switch, ADR 0138); nil stops the previous source's receiver directly.
	Handoff func(previous, source string)
	// Streams keeps resolved TuneIn stream lists; nil remembers nothing.
	Streams *StreamCache
	// DecoderUser is the system user every decoder runs as.
	DecoderUser string

	// Stand-ins a test sets, zero on the speaker: decoder starts instead of ffmpeg
	// (decoderCommand), resolve replaces ffmpegURL, playlist, readAhead and episode replace
	// playlistClient, readahead's clients and podcastClient, and the outage timings replace
	// outageBuffering and outageGiveUp.
	decoder                       func(ctx context.Context, user, name string, args ...string) (*exec.Cmd, error)
	resolve                       func(ctx context.Context, url string) string
	playlist, readAhead, episode  *http.Client
	outageBuffering, outageGiveUp time.Duration
}

const (
	// retryBackoffMin/Max bound how fast a failing station is retried. A station that
	// cannot be resolved (DNS not up yet right after boot is the common case) used to
	// stop retrying forever, because the player had already recorded the new state as
	// current and never saw a change again.
	retryBackoffMin = 2 * time.Second
	retryBackoffMax = 30 * time.Second

	// bufferDeadline is how long a stream may sit in BUFFERING_STATE before the player
	// gives up and reports it as stopped. It must exceed the stream-resolve timeout
	// plus a slow ffmpeg connect.
	bufferDeadline       = 25 * time.Second
	ffmpegBufferDeadline = 45 * time.Second

	// confirmBlocks is how many blocks of PCM, silent or not, must reach the bus before a
	// station counts as playing. A few blocks avoids confirming on a lone decode glitch.
	confirmBlocks = 8

	// backoffFactor multiplies the wait before each retry of a failing station.
	backoffFactor = 2

	// reportsBuffered is how many decoder exits and no-audio reports may wait for the loop.
	reportsBuffered = 4
)

// A station that played and dropped shows "buffering" for outageBuffering before
// "stopped"; retries end outageGiveUp after the first failure, so music cannot come back
// hours later.
const (
	outageBuffering = time.Minute
	outageGiveUp    = 10 * time.Minute
)

func decoderStartupDeadline(decoder string) time.Duration {
	if decoder == "ffmpeg" {
		return ffmpegBufferDeadline
	}

	return bufferDeadline
}

// lookupWhileWanted runs lookup until it returns or wanted turns false, whichever comes
// first; wanted is checked again on every change signal. current is false when the
// selection moved on, and then url and err mean nothing.
func lookupWhileWanted(ctx context.Context, changed func() <-chan struct{}, wanted func() bool,
	lookup func(context.Context) (string, error),
) (string, bool, error) {
	lookupCtx, cancel := context.WithCancel(ctx)
	defer cancel()

	safego.Go("lookupWhileWanted", func() {
		for {
			change := changed() // taken before the check, so no change slips between them

			if !wanted() {
				cancel()

				return
			}

			select {
			case <-change:
			case <-lookupCtx.Done():
				return
			}
		}
	})

	url, err := lookup(lookupCtx)

	if !wanted() {
		return "", false, nil
	}

	return url, true, err
}

// exit is a decoder's end as its watcher reports it.
type exit struct {
	gen       int
	clean     bool // ffmpeg exited 0: it reached the end of its input
	brokeOff  bool // that end was a connection giving out (brokeOff)
	reason    string
	connected bool
}

// state is what the speaker wants played, as the loop last acted on it.
type state struct {
	src, loc  string
	vol       int
	selection uint64
	paused    bool
}

// loop is one Run: the decoder it runs and what it knows of the attempts so far.
type loop struct {
	sp                 *speakerstate.Speaker
	tc                 Resolver
	cfg                Config
	log                *slog.Logger
	sink, rate, format string

	// gen tags each spawned ffmpeg. A watcher goroutine Waits on the process and reports
	// its gen on dead when it exits; the loop restarts playback if that gen is still
	// current (an unexpected exit — dropped stream) rather than one we killed on a source
	// change (stop bumps gen so its watcher's report is stale).
	cmd           *exec.Cmd
	gen           int
	dead          chan exit
	noAudio       chan uint64
	activePlayGen uint64
	// private: what plays is a podcast's episode, whose address the log names without its
	// query. Set when play begins, so a switch on the way does not change it.
	private    bool
	playoutEnd <-chan struct{}
	// brokeOff: the decoder that ended last broke off (brokeOff); its end is told once its
	// audio has played out.
	brokeOff bool
	busStart uint64
	// tailAt: when the last UPnP track ran to its end; the Mixer may still be playing it.
	// The next track of that controller continues behind it instead of flushing it.
	tailAt time.Time

	changed <-chan struct{}
	cur     state
	// A failed attempt must stay retryable. The loop used to record the new state as
	// current before resolving the stream, so after a transient resolve or spawn
	// failure `next == cur` forever and the speaker sat silently "playing" nothing
	// until the user changed something else.
	retryAt   time.Time
	backoff   time.Duration
	startedAt time.Time // when the current decoder was spawned
	// troubleAt: the first failed attempt since the last genuine change or the last drop of
	// a playing stream; heard: that trouble began as a drop of a stream that played.
	troubleAt time.Time
	heard     bool
	openErr   error // why the station could not be opened, for when ffmpeg fails too
	// slowURL is the station whose read-ahead connect last timed out after connecting
	// (a slow station, see readAhead); its next such timeout hands it to ffmpeg.
	slowURL string
	// Resolved stream URLs for the station currently selected — see streamCandidates.
	cands streamCandidates
	// hold is the running decoder as yield sees it from outside the loop.
	hold decoderHold
}

// yieldWait bounds how long a yield waits for the killed decoder to exit.
const yieldWait = time.Second

// decoderHold is the running decoder for yield, which another source's claim calls from
// its own goroutine; everything else about the decoder belongs to the loop.
type decoderHold struct {
	mu      sync.Mutex
	proc    *os.Process
	gen     int
	exited  <-chan struct{}
	yielded int // gen+1 of the decoder a yield ended, 0 for none
}

// start starts cmd and holds it as gen's decoder in one step: a yield in between found no
// decoder, returned, and the decoder went on writing the bus next to the new source.
func (h *decoderHold) start(cmd *exec.Cmd, gen int, exited <-chan struct{}) error {
	h.mu.Lock()
	defer h.mu.Unlock()

	err := cmd.Start()
	if err == nil {
		h.proc, h.gen, h.exited = cmd.Process, gen, exited

		return nil
	}

	return fmt.Errorf("start decoder: %w", err)
}

func (h *decoderHold) clear() {
	h.mu.Lock()
	h.proc, h.exited = nil, nil
	h.mu.Unlock()
}

// wasYielded reports whether gen's decoder was ended by a yield.
func (h *decoderHold) wasYielded(gen int) bool {
	h.mu.Lock()
	defer h.mu.Unlock()

	return h.yielded == gen+1
}

// yield stops the running decoder and waits for it to exit: another source is taking the
// amp. It is the decoder's preempt in the receivers' handoff, which runs before the new
// source's claim returns. Without it the decoder went on writing the bus until the loop saw
// the new state, after the handoff had flushed the bus, next to the new source.
func (l *loop) yield() {
	hold := &l.hold

	hold.mu.Lock()
	proc, exited := hold.proc, hold.exited

	if proc != nil {
		hold.yielded = hold.gen + 1
		hold.proc, hold.exited = nil, nil
	}
	hold.mu.Unlock()

	if proc == nil {
		return
	}

	_ = proc.Kill()

	select {
	case <-exited:
	case <-time.After(yieldWait):
	}
}

// Run watches speakerState for TUNEIN and UPNP selections until ctx ends, resolves a station's
// stream URL through resolver, and plays it through ffmpeg into cfg.Sink. All calls are
// direct — no HTTP loopback.
//
//nolint:gocritic // hugeParam: Run keeps its own copy of cfg, filling in what the caller left out
func Run(ctx context.Context, speakerState *speakerstate.Speaker, resolver Resolver, cfg Config, log *slog.Logger) {
	run := &loop{
		sp: speakerState, tc: resolver, cfg: cfg, log: log,
		sink: cfg.Sink, rate: strconv.Itoa(audio.SampleRate), format: defaultFormat,
		dead: make(chan exit, reportsBuffered), noAudio: make(chan uint64, reportsBuffered),
		cands: streamCandidates{cache: cfg.Streams},
	}
	defer run.stop()

	if cfg.Receivers != nil {
		unregisterTuneIn := cfg.Receivers.Register(sourceTuneIn, run.yield, nil)
		defer unregisterTuneIn()

		unregisterUPnP := cfg.Receivers.Register(sourceUPnP, run.yield, nil)
		defer unregisterUPnP()
	}
	// External receivers must preempt TuneIn before their first PCM reaches the bus:
	// the loop wakes on every state change (speakerstate.Changed), not on a poll.
	// The first pass reads the state as it already is: a selection made before this loop
	// started (a restore at boot, a quick first tap) would otherwise wait for the next
	// change to be played.
	start := make(chan struct{})
	close(start)

	run.changed = start
	for run.wait(ctx) {
		run.pass(ctx)
	}
}

func (l *loop) stop() {
	l.hold.clear()

	if l.cmd != nil && l.cmd.Process != nil {
		l.gen++ // supersede the watcher so its exit report is ignored
		_ = l.cmd.Process.Kill()
		l.cmd = nil
	}
}

// finishStream ends a decoded stream once its last source block reaches the output writer.
// The output device can still hold a few hundred milliseconds of audio.
func (l *loop) finishStream() {
	l.playoutEnd = nil
	l.log.Info("decoded stream ended")
	l.tailAt = time.Now()
	l.sp.EndPlayback(l.activePlayGen, l.brokeOff)
}

// finishPlayout waits for queued audio before judging a clean custom stream.
func (l *loop) finishPlayout() {
	if l.customStream() {
		if l.silent() {
			l.playoutEnd = nil
			l.fail(l.activePlayGen, reasonNoAudio)

			return
		}

		l.sp.ConfirmPlaying(l.activePlayGen)
	}

	l.finishStream()
}

// customStream reports whether the current selection is a station URL the user entered.
func (l *loop) customStream() bool {
	return l.cur.src == sourceTuneIn && speaker.OwnStream(l.cur.loc)
}

// silent reports that the current attempt moved no audio to the bus.
func (l *loop) silent() bool {
	if l.cfg.Health == nil {
		return neverPlayedReason(l.openErr, "") == reasonNoAudio
	}

	return l.cfg.Health().BusBytes <= l.busStart
}

// fail records an attempt that produced no audio: tell the UI, unless a dropped stream
// is still inside its buffering grace, and schedule a retry instead of wedging.
func (l *loop) fail(playGen uint64, reason string) {
	if l.troubleAt.IsZero() {
		l.troubleAt = time.Now()
	}

	// A failure nothing retries is shown at once, also for a stream that played: "buffering"
	// would otherwise stay for good.
	giveUp := time.Since(l.troubleAt) >= cmp.Or(l.cfg.outageGiveUp, outageGiveUp) ||
		l.refusedOwnStream() || l.refusedEpisode()
	if !l.heard || giveUp || time.Since(l.troubleAt) >= cmp.Or(l.cfg.outageBuffering, outageBuffering) {
		l.sp.FailPlaybackWhy(playGen, reason)
	} else if attempt := l.sp.BeginBuffering(l.cur.src); attempt != 0 {
		// Still buffering, under a new attempt: a late confirmation of the failed
		// one must not show PLAY.
		l.activePlayGen = attempt
	}

	if giveUp {
		l.log.Warn("stream failed for good, no retry until the next selection or play", "reason", reason)
		l.retryAt = time.Time{}

		return
	}

	l.backoff = min(max(l.backoff*backoffFactor, retryBackoffMin), retryBackoffMax)
	l.retryAt = time.Now().Add(l.backoff)
}

// wait waits for something to act on: a state change, a retry that is due, a decoder
// that ended or one that produced no audio. It reports false once ctx has ended.
func (l *loop) wait(ctx context.Context) bool {
	var retry <-chan time.Time // the backoff, when an attempt failed
	if !l.retryAt.IsZero() {
		retry = time.After(time.Until(l.retryAt))
	}

	select {
	case <-ctx.Done():
		return false
	case <-l.changed:
	case <-retry:
	case ended := <-l.dead:
		l.exited(ctx, ended)
	case <-l.playoutEnd:
		l.finishPlayout()
	case failedGen := <-l.noAudio:
		// Only a decoder that still runs: one that ended was judged on its exit, and its
		// watchdog must not replace that reason with "no audio".
		if failedGen == l.activePlayGen && l.cmd != nil {
			l.stop()
			l.fail(failedGen, reasonNoAudio)
		}
	}

	return true
}

// exited takes a decoder's end.
func (l *loop) exited(ctx context.Context, ended exit) {
	if ended.gen != l.gen || ctx.Err() != nil {
		return
	}

	if l.hold.wasYielded(ended.gen) {
		// Another source took the amp; the state change that follows moves the loop on. Should
		// the source stay, the stream comes back after the shortest backoff.
		l.cmd = nil
		l.gen++
		l.retryAt = time.Now().Add(retryBackoffMin)

		return
	}

	wasPlaying := l.sp.Played(l.activePlayGen)
	if ended.clean && l.finishesOnCleanExit(wasPlaying) {
		l.brokeOff = ended.brokeOff
		// A clean UPnP file or custom URL finishes after its queued audio plays.
		// The mixer marker follows the decoder output; a silent custom URL fails
		// instead of being mistaken for a completed stream.
		l.cmd = nil
		l.gen++
		l.streamEnded(true)

		if l.cfg.MarkStreamEnd != nil {
			l.playoutEnd = l.cfg.MarkStreamEnd()
		} else {
			l.finishPlayout()
		}

		return
	}

	l.log.Warn("decoder exited unexpectedly, trying fallback")
	l.cmd = nil
	l.gen++
	// A drop of a stream that played starts a new outage and shows buffering;
	// a decoder that dies right after every spawn climbs the same ladder as a
	// failed start.
	if wasPlaying {
		l.troubleAt, l.heard = time.Time{}, true
	}

	if wasPlaying || time.Since(l.startedAt) > retryBackoffMax {
		l.backoff = 0
	}

	reason := reasonDecoderExit
	if !wasPlaying {
		reason = neverPlayedReason(l.openErr, ended.reason)
		if reason == reasonDecoderExit && ended.connected {
			reason = reasonNoAudio
		}
	}

	l.fail(l.activePlayGen, reason)
}

// refusedOwnStream: a stream URL of the user's own, not a dropped stream (heard), whose
// server refused the connection or answered 4xx other than "try later" (408, 429). A retry
// meets the same answer and the UI already shows the failure, so it is final. A network
// that is not up yet gave no answer and is retried, as is a 5xx.
func (l *loop) refusedOwnStream() bool {
	if !l.customStream() || l.heard {
		return false
	}

	if response, ok := errors.AsType[*readahead.NotDirectError](l.openErr); ok {
		return saysNo(response.StatusCode)
	}

	return errors.Is(l.openErr, syscall.ECONNREFUSED)
}

// refusedEpisode: the host of a podcast's episode answered the question where its file is
// with 4xx other than "try later". It says so again at every retry, and the UI shows the
// failure: final, until the episode is played again.
func (l *loop) refusedEpisode() bool {
	status, ok := errors.AsType[safehttp.HTTPStatusError](l.openErr)

	return ok && l.cur.src == sourceUPnP && l.podcastOn() && saysNo(status.Status)
}

// saysNo: an HTTP status that a retry meets again, 4xx other than "try later" (408, 429).
func saysNo(code int) bool {
	return code >= http.StatusBadRequest && code < http.StatusInternalServerError &&
		code != http.StatusRequestTimeout && code != http.StatusTooManyRequests
}

// finishesOnCleanExit: a custom URL ends for good only when no attempt of this play
// request has played, or this attempt moved no audio. After that a clean exit is a
// drop, retried within the outage bound, as for any live stream.
func (l *loop) finishesOnCleanExit(wasPlaying bool) bool {
	if l.cur.src == sourceUPnP {
		return true
	}

	return l.customStream() && !wasPlaying && (!l.heard || l.silent())
}

// neverPlayedReason uses the read-ahead and decoder diagnoses when available.
func neverPlayedReason(openErr error, decoderReason string) string {
	if reason := failReason(openErr); reason != reasonUnknown {
		return reason
	}

	if response, ok := errors.AsType[*readahead.NotDirectError](openErr); ok {
		if response.StatusCode >= http.StatusMultipleChoices {
			return reasonNoStream
		}

		if response.StatusCode == http.StatusOK && response.ContentLength == 0 {
			return reasonNoAudio
		}
	}

	if decoderReason != "" {
		return decoderReason
	}

	return reasonDecoderExit
}

// decoderReason maps ffmpeg diagnostics to the same reasons used by station lookup.
func decoderReason(output string) string {
	diagnostic := strings.ToLower(output)
	switch {
	case strings.Contains(diagnostic, "temporary failure in name resolution"),
		strings.Contains(diagnostic, "name or service not known"),
		strings.Contains(diagnostic, "no address associated with hostname"),
		strings.Contains(diagnostic, "could not resolve hostname"):
		return reasonDNS
	case strings.Contains(diagnostic, "certificate verify failed"),
		strings.Contains(diagnostic, "certificate verification failed"),
		strings.Contains(diagnostic, "tls handshake"),
		strings.Contains(diagnostic, "ssl handshake"),
		strings.Contains(diagnostic, "ssl routines") && strings.Contains(diagnostic, "wrong version number"),
		strings.Contains(diagnostic, "ssl routines") && strings.Contains(diagnostic, "unsupported protocol"),
		strings.Contains(diagnostic, "ssl routines") && strings.Contains(diagnostic, "no shared cipher"),
		strings.Contains(diagnostic, "sslv3 alert"),
		strings.Contains(diagnostic, "tlsv1 alert"),
		strings.Contains(diagnostic, "self-signed certificate"):
		return reasonTLS
	case strings.Contains(diagnostic, "connection refused"),
		strings.Contains(diagnostic, "connection timed out"),
		strings.Contains(diagnostic, "network is unreachable"),
		strings.Contains(diagnostic, "no route to host"):
		return reasonConnect
	case strings.Contains(diagnostic, "http error"),
		strings.Contains(diagnostic, "server returned 4"),
		strings.Contains(diagnostic, "server returned 5"):
		return reasonNoStream
	case strings.Contains(diagnostic, "invalid data found when processing input"),
		strings.Contains(diagnostic, "end of file"),
		strings.Contains(diagnostic, "output file does not contain any stream"):
		return reasonNoAudio
	}

	return ""
}

// brokeOff: ffmpeg exited 0 because its input broke off, not at the file's end. ffmpeg 9.1
// with playbackInput's options exits 0 when a connection closes or times out mid-file and
// -reconnect gets nowhere, and then says "Error during demuxing: I/O error". A reconnect
// that gets the rest says "Stream ends prematurely" but not that. A file sent without a
// length says it at its real end too, which is no proof either way.
func brokeOff(output string) bool {
	return strings.Contains(strings.ToLower(output), "error during demuxing")
}

// decoderOutput retains a bounded tail of diagnostics for classification.
const decoderOutputLimit = 32768

type decoderOutput struct{ data []byte }

func (d *decoderOutput) Write(p []byte) (int, error) {
	written := len(p)

	d.data = append(d.data, p...)
	if len(d.data) > decoderOutputLimit {
		d.data = bytes.Clone(d.data[len(d.data)-decoderOutputLimit:])
	}

	return written, nil
}

// pass acts on the state as it is now.
func (l *loop) pass(ctx context.Context) {
	l.changed = l.sp.Changed()
	src, loc, vol, _, selection := l.sp.PlaybackSelection()
	// A paused radio stream has nothing to hold: stop it, and tune in again on play.
	paused := l.sp.StatusSnapshot().PlayStatus == statusPaused
	next := state{src, loc, vol, selection, paused}

	retryDue := !l.retryAt.IsZero() && !time.Now().Before(l.retryAt)
	if next == l.cur && !retryDue {
		return
	}

	cur := l.cur
	change := l.compare(cur, next, retryDue)
	l.cur = next

	if !change.restart {
		// e.g. a volume-only change: the Mixer handles it live, and a failing stream keeps
		// its pending retry, its backoff and its outage clock.
		return
	}

	if !retryDue {
		// A genuine state change starts the backoff ladder and the outage over.
		l.backoff = 0
		l.troubleAt = time.Time{}
		l.heard = false
	}

	l.retryAt = time.Time{}

	l.tailAt = time.Time{}
	l.playoutEnd = nil
	l.streamEnded(false)
	l.handOver(cur.src, src)
	// A continuation keeps the tail: its blocks then count towards confirmPlayback,
	// so the next track can read as playing up to a tail (~4 s) early.
	// a next track that runs but stays silent is not caught then; skip the
	// queued blocks in confirmPlayback if that ever shows up.
	if !change.continuation {
		l.flush()
	}
	// soundtapd streams two source kinds through ffmpeg: TUNEIN (resolve station ->
	// stream URL) and UPNP (the location IS the media URL, from a DLNA controller).
	if (src != sourceTuneIn && src != sourceUPnP) || loc == "" {
		return
	}

	if paused {
		l.stop()

		return
	}

	// The first attempt may play a cached stream list; a retry moves past what failed.
	pick := l.cands.url
	if retryDue {
		pick = l.cands.retry
	}

	var fade time.Duration
	if change.fadeIn && !change.continuation {
		fade = radioFadeIn
	}

	l.play(ctx, next, pick, fade)
}

// change is what moving from one state to the next asks of the decoder.
type change struct {
	restart      bool // the decoder starts over
	fadeIn       bool // the new stream fades in
	continuation bool // next continues a UPnP track that just ended
}

// compare says what moving from cur to next asks of the decoder: a restart, a fade-in, and
// whether next continues a UPnP track that just ended.
func (l *loop) compare(cur, next state, retryDue bool) change {
	newStream := next.src != cur.src || next.loc != cur.loc || next.selection != cur.selection
	// Restart ffmpeg only when something it actually bakes in changed: source, stream,
	// Bass is not one of them: the Mixer's shelf applies it, so a bass change
	// must not respawn the stream. Volume lives in the Mixer too (a vol-only change must
	// NOT respawn ffmpeg — that used to leak a second decoder onto the bus).
	return change{
		restart: retryDue || newStream || next.paused != cur.paused,
		// A new station (or a dropped one coming back) fades in; a volume
		// respawn of the same stream must not dip the sound every time.
		fadeIn: retryDue || newStream,
		// Gapless: the next track of the same controller, right after the last one ended.
		// Only a new location counts; anything else (Stop, pause, another source)
		// flushes as before.
		continuation: !l.tailAt.IsZero() && time.Since(l.tailAt) < tailMax && !retryDue &&
			cur.src == sourceUPnP && next.src == sourceUPnP && next.loc != cur.loc &&
			next.paused == cur.paused,
	}
}

// handOver stops what played before src: the decoder, and the receiver that owned the amp.
func (l *loop) handOver(previous, src string) {
	handoff := l.cfg.Handoff
	if handoff == nil {
		handoff = l.cfg.Receivers.Preempt
	}

	preemptSource(previous, src, l.stop, handoff)
}

// flush drops the outgoing stream's queued audio. Killing its ffmpeg leaves ~300 ms
// sitting in the jitter buffer and the pipes, and that tail does two visible
// things: you hear the end of the previous station over the start of the new one,
// and confirmPlayback counts it. The counters advance at the moment the Mixer
// *writes* to the sink, so a tail of a few hundred milliseconds is easily the
// confirmBlocks the new attempt is waiting for — the UI leaves "buffering" while
// the new stream has not produced a single byte, and then sits silent until it
// does. Flushing first makes the Mixer write silence (which is not counted), so
// confirmation once again means this stream's audio.
func (l *loop) flush() {
	if l.cfg.Flush != nil {
		l.cfg.Flush()
	}
}

func (l *loop) streamEnded(ended bool) {
	if l.cfg.StreamEnded != nil {
		l.cfg.StreamEnded(ended)
	}
}

// picker returns the stream to try for a TuneIn location: streamCandidates.url or retry.
type picker func(ctx context.Context, resolver Resolver, loc string) (string, error)

// play starts the stream next selects, fading it in over fade.
func (l *loop) play(ctx context.Context, next state, pick picker, fade time.Duration) {
	src, loc := next.src, next.loc
	// From here the UI shows "buffering" until PCM actually reaches the DAC.
	// playGen names this attempt so a slow stream cannot report on behalf of the
	// station the user switched to in the meantime.
	// A station that has not played yet and fails again stays shown as failed, with its
	// reason, while the retry runs; a dropped stream (heard) shows buffering.
	begin := l.sp.BeginBuffering
	if !l.heard && !l.troubleAt.IsZero() {
		begin = l.sp.BeginRetry
	}

	playGen := begin(src)
	l.private = src == sourceUPnP && l.podcastOn()

	beganAt := time.Now()
	l.activePlayGen = playGen

	// wanted is false once the selection moved on, or playback stopped or paused.
	wanted := func() bool {
		nowSrc, nowLoc, _, _, nowSelection := l.sp.PlaybackSelection()

		return nowSrc == src && nowLoc == loc && nowSelection == next.selection &&
			l.sp.StatusSnapshot().PlayStatus != statusPaused
	}

	url, current, err := l.streamURL(ctx, src, loc, pick, wanted)
	if !current {
		return
	}

	if err != nil {
		if errors.Is(err, errNotMedia) {
			l.log.Warn("refusing UPNP location that is not a media URL", "loc", safehttp.LogURL(loc))
		} else {
			l.log.Warn("no stream url", "src", src, "loc", l.logURL(loc), "err", err, "retry_in", l.backoff)
		}

		l.openErr = err
		l.fail(playGen, failReason(err))

		return
	}

	// A plain radio stream is read ahead here and fed to ffmpeg on stdin, so a Wi-Fi
	// stall shorter than the buffer is not heard and a reconnect does not repeat the
	// server's burst (ADR 0041). UPnP media are files with a length and keep ffmpeg's
	// own reader, as does anything the reader declines (HLS, playlists, ICY).
	var (
		feed  *readahead.Stream
		trace readahead.Timing
	)

	resolvedAt := time.Now() // stream URL known; what follows is the connect to the station

	l.openErr = nil

	if src == sourceTuneIn {
		var ok bool

		feed, ok = l.readAhead(ctx, url, wanted, &trace, playGen)
		if !ok {
			return
		}
	}
	// A stream read ahead arrives on stdin; ffmpeg opens anything else itself.
	input := pipeInput
	if feed == nil {
		input, current, err = l.followRedirects(ctx, url, wanted)
		if !current {
			return
		}

		if err != nil {
			l.log.Warn("refusing a stream that is not a media URL", "src", src, "url", l.logURL(url),
				"err", err)
			l.openErr = err
			l.fail(playGen, failReason(err))

			return
		}
	}

	decoder, args := l.decoderArgs(src, input, fade)
	l.log.Info("play", "src", src, "decoder", decoder, "url", l.logURL(url), "vol", next.vol, "dev", l.sink,
		"resolve_ms", resolvedAt.Sub(beganAt).Milliseconds(), "connect_ms", time.Since(resolvedAt).Milliseconds(),
		"dns_ms", trace.DNS, "tcp_ms", trace.TCP, "tls_ms", trace.TLS, "ttfb_ms", trace.TTFB)
	l.spawn(ctx, decoder, args, feed, playGen)
}

// errNotMedia is a UPnP location or a stream for ffmpeg that is not a media URL.
var errNotMedia = errors.New("not a media URL")

// streamURL resolves what src and loc play, a TuneIn location through pick. The second
// result is false when the selection moved on meanwhile.
func (l *loop) streamURL(ctx context.Context, src, loc string, pick picker, wanted func() bool,
) (string, bool, error) {
	if src == sourceUPnP && l.podcastOn() {
		return loc, true, nil // its address leads to one file, found in followRedirects
	}

	if src == sourceUPnP {
		// Defence in depth: /api/upnp/play validates this, but a DLNA controller on
		// the LAN can also set the location, and ffmpeg would open file:, concat: or
		// pipe: just as willingly as http. A .pls or plain .m3u, which controllers
		// send for radio and ffmpeg cannot open, plays its first entry.
		if !upnp.MediaURL(ctx, loc) {
			return "", true, errNotMedia
		}

		return lookupWhileWanted(ctx, l.sp.Changed, wanted, func(lookupCtx context.Context) (string, error) {
			urls, err := ownStreamURLs(lookupCtx, l.playlistHTTP(), loc)
			if err != nil {
				return "", err
			}

			return urls[0], nil
		})
	}
	// The lookup can take up to 10 s. A new selection, another source or standby
	// cancels it, and its result is dropped: the loop picks up the new state at once
	// instead of starting the old station's decoder after it.
	return lookupWhileWanted(ctx, l.sp.Changed, wanted, func(lookupCtx context.Context) (string, error) {
		return pick(lookupCtx, l.tc, loc)
	})
}

// ownReadAheadClient is what a stream URL of the user's own is read ahead with: it may be on
// the home network, so not the public-only shared client, which refused it and left every
// failure to look like "cannot connect". Loopback and link-local stay out, every hop is
// checked (upnp.MediaClient). No overall timeout: the stream is read for as long as it plays.
//
//nolint:gochecknoglobals // built once
var ownReadAheadClient = func() *http.Client {
	client := upnp.MediaClient(resolveTimeout)
	client.Timeout = 0

	return client
}()

// readAheadHTTP is the client the station on air is read ahead with.
func (l *loop) readAheadHTTP() *http.Client {
	if l.cfg.readAhead == nil && speaker.OwnStream(l.cur.loc) {
		return ownReadAheadClient
	}

	return l.cfg.readAhead // nil: readahead's own shared client
}

// playlistHTTP is the client a playlist of the user's own is fetched with.
func (l *loop) playlistHTTP() *http.Client {
	if l.cfg.playlist != nil {
		return l.cfg.playlist
	}

	return playlistClient
}

// followRedirects is url after its redirects, for ffmpeg to open (ffmpegURL). ffmpeg dials
// it itself, so url must be a media URL first (ADR 0041): a TuneIn stream comes here
// unchecked when its read-ahead refused a non-public address, and a station listed at
// loopback would otherwise reach the speaker's own loopback services.
//
// An episode's file is looked up past the open internet's download counters, which may take
// episodeTimeout: that lookup ends when the selection moves on, and current is then false.
func (l *loop) followRedirects(ctx context.Context, url string, wanted func() bool) (string, bool, error) {
	if l.cfg.resolve != nil {
		return l.cfg.resolve(ctx, url), true, nil
	}

	if l.cur.src == sourceUPnP && l.podcastOn() {
		return lookupWhileWanted(ctx, l.sp.Changed, wanted, func(lookupCtx context.Context) (string, error) {
			return podcastFile(lookupCtx, cmp.Or(l.cfg.episode, podcastClient), url)
		})
	}

	err := upnp.MediaErr(ctx, url)
	if err != nil {
		return "", true, fmt.Errorf("%w: %w", errNotMedia, err)
	}

	return ffmpegURL(ctx, l.playlistHTTP(), url), true, nil
}

// readAhead opens url for reading ahead; a nil stream leaves ffmpeg to open it. ok is
// false when the selection moved on meanwhile.
func (l *loop) readAhead(ctx context.Context, url string, wanted func() bool, trace *readahead.Timing,
	playGen uint64,
) (*readahead.Stream, bool) {
	var feed *readahead.Stream

	// While the read-ahead is dry the listener hears silence: say buffering, not playing.
	speakerState, log := l.sp, l.log
	stalled := false
	dry := func(dry bool) {
		if dry {
			stalled = speakerState.StallPlayback(playGen)
			if stalled {
				log.Warn("radio read-ahead ran dry, showing buffering")
			}

			return
		}

		if stalled {
			stalled = false

			speakerState.ConfirmPlaying(playGen)
		}
	}

	_, current, err := lookupWhileWanted(ctx, l.sp.Changed, wanted, func(dial context.Context) (string, error) {
		var err error

		feed, err = readahead.Open(ctx, dial, &readahead.Config{
			Client: l.readAheadHTTP(), Trace: trace, Log: l.log, Limit: 0, IdleTimeout: 0, MaxOutage: 0,
			BackoffMin: 0, BackoffMax: 0, ScanWait: 0, ScanMax: 0, DryAfter: 0, Dry: dry,
			Target: 0, FillWait: 0, MinLead: 0, MaxLead: 0, StallAfter: 0,
		}, url)
		if err != nil {
			return "", fmt.Errorf("open station: %w", err)
		}

		return "", nil
	})
	if !current {
		if feed != nil {
			feed.Close()
		}

		return nil, false
	}
	// With the network away (a restart after a long stall), ffmpeg would get the
	// station as soon as it is back and play it on without read-ahead, so the next
	// stall is heard. Try again later instead, as for any stream that ended. A station
	// that timed out after the connection was made may just be slow: it gets one more
	// try, then ffmpeg, whose own timeouts may suit it.
	netErr, isNetErr := errors.AsType[net.Error](err)
	slow := isNetErr && netErr.Timeout() && l.slowURL != url

	if readahead.Offline(err) || slow {
		if slow {
			l.slowURL = url
		}

		l.fail(playGen, failReason(err))
		l.log.Warn("radio read-ahead: network away, trying again", "url", safehttp.LogURL(url), "err", err,
			"retry_in", l.backoff)

		return nil, false
	}

	if err == nil {
		l.slowURL = ""
	}

	if err != nil {
		l.openErr = err
		l.log.Info("radio read-ahead off, ffmpeg opens the stream", "url", safehttp.LogURL(url), "err", err)
	}

	return feed, true
}

// decoderArgs is the decoder to start for src and its arguments; input is the URL ffmpeg
// opens, or pipeInput for a stream that comes on stdin.
func (l *loop) decoderArgs(src, input string, fade time.Duration) (string, []string) {
	// The Mixer applies master volume for all sources; ffmpeg stays full-scale.
	audioFilter := playbackAudioFilter(1.0, fade)
	outputFormat, outputDev := playbackOutput(l.format, l.sink)
	// Buildroot's ffmpeg, cut down in the defconfig to the audio parts radio and
	// AirPlay use; a general build maps dozens of video libraries and takes tens of
	// seconds to start on this box.
	if src == sourceTuneIn {
		return "/usr/bin/ffmpeg", playbackTuneInArgs(input, audioFilter, l.format, l.rate, l.sink)
	}

	args := playbackFFmpegArgs(input, audioFilter, outputFormat, l.rate, outputDev)
	if src == sourceUPnP {
		args = playbackSeek(args, l.sp.StartAt())
	}

	return "ffmpeg", args
}

// spawn starts the decoder, feeds it the read-ahead stream, and watches it.
func (l *loop) spawn(ctx context.Context, decoder string, args []string, feed *readahead.Stream, playGen uint64) {
	if l.cfg.Health != nil {
		l.busStart = l.cfg.Health().BusBytes
	}

	start := l.cfg.decoder
	if start == nil {
		start = decoderCommand
	}

	cmd, err := start(ctx, l.cfg.DecoderUser, decoder, args...)
	l.cmd = cmd
	out := l.decoderLog(supervise.ChildLog(decoder))
	diagnostics := &decoderOutput{}
	cmd.Stdout, cmd.Stderr = out, io.MultiWriter(out, diagnostics)

	var stdin io.WriteCloser
	if err == nil && feed != nil {
		// Not cmd.Stdin = reader: Wait would then wait for a copy goroutine that
		// can be stuck on a stalled stream after ffmpeg is gone.
		stdin, err = cmd.StdinPipe()
	}

	gen, dead := l.gen, l.dead
	exited := make(chan struct{})

	if err == nil {
		err = l.hold.start(cmd, gen, exited)
	}

	if err != nil {
		if feed != nil {
			feed.Close()
		}

		l.log.Error("ffmpeg start", "err", err, "retry_in", l.backoff)
		l.cmd = nil
		l.fail(playGen, reasonDecoderStart)

		return
	}

	l.startedAt = time.Now()
	// Watch this process: report its gen when it exits so the loop can restart a
	// dropped stream. It also reaps the process (stop only kills).
	if feed != nil {
		safego.Go("playerFeed", func() { // ends when the stream does or ffmpeg stops reading
			_, _ = feed.WriteTo(stdin)
			_ = stdin.Close()
		})
	}

	safego.Go("playerWait", func() {
		err := cmd.Wait()

		close(exited)

		if feed != nil {
			feed.Close()
		}

		select {
		case dead <- exit{
			gen: gen, clean: err == nil, brokeOff: brokeOff(string(diagnostics.data)),
			reason: decoderReason(string(diagnostics.data)), connected: feed != nil,
		}:
		default:
		}
	})

	health, sp, noAudio, log := l.cfg.Health, l.sp, l.noAudio, l.log

	safego.Go("confirmPlayback", func() {
		confirmPlayback(ctx, sp, health, playGen, decoderStartupDeadline(decoder), noAudio, log)
	})
}
