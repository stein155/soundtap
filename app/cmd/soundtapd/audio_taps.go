// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package main

import (
	"encoding/binary"
	"fmt"
	"io"
	"log/slog"
	"math"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/stein155/soundtap/app/internal/audio"
	"github.com/stein155/soundtap/app/internal/counters"
)

type delayWriter struct {
	w       io.Writer
	blocks  *atomic.Int64
	fifo    []delayed // oldest first
	free    [][]byte  // the buffers of blocks already played, for reuse
	zero    []byte
	buf     []byte
	ramp    []byte
	samples []int16 // fade's scratch space
	// playing: the last block written was audio, not the silence of a filling delay.
	// fadeIn: the stream was cut off; the next audio block starts from zero.
	playing, fadeIn bool
}

// newDelayWriter delays what it writes to w by blocks blocks, starting with none queued.
func newDelayWriter(w io.Writer, blocks *atomic.Int64) *delayWriter {
	return &delayWriter{
		w: w, blocks: blocks,
	}
}

type delayed struct {
	pcm  []byte
	gain float64
}

func (w *delayWriter) Write(pcm []byte) (int, error) { return w.WriteGain(pcm, 1) }

// WriteGain delays each block together with its gain: the gain belongs to the samples,
// not to the moment they leave.
//
// A change of the delay (multiroom on or off, or the chain meter's correction) is a jump
// in the stream: growing it puts silence in the middle of the music, shrinking it skips
// blocks. A jump cut off mid-waveform is a click on the speaker, so the block that is
// cut off is faded out and the first one after the jump faded in, a block (about 20 ms)
// each.
func (w *delayWriter) WriteGain(pcm []byte, gain float64) (int, error) {
	want := int(w.blocks.Load())
	if want == 0 && len(w.fifo) == 0 && !w.fadeIn {
		w.playing = true

		written, err := audio.WriteGain(w.w, pcm, gain, &w.buf)
		if err != nil {
			return written, fmt.Errorf("delay: %w", err)
		}

		return written, nil
	}

	w.push(pcm, gain)

	switch {
	case len(w.fifo) > want+1:
		// Shrunk: the oldest block fades out, the ones the shorter delay skips go.
		err := w.writeFaded(w.fifo[0], fadeToSilence)
		if err != nil {
			return 0, err
		}

		w.pop(len(w.fifo) - want)
		w.playing, w.fadeIn = true, true
	case len(w.fifo) == want+1:
		block := w.fifo[0]

		var err error
		if w.fadeIn {
			err = w.writeFaded(block, fadeFromSilence)
		} else {
			_, err = audio.WriteGain(w.w, block.pcm, block.gain, &w.buf)
		}

		if err != nil {
			return 0, fmt.Errorf("delay: %w", err)
		}

		w.pop(1)
		w.playing, w.fadeIn = true, false
	case w.playing:
		// Grown while playing: the block that would have played next fades out; it plays
		// again, whole, once the delay has filled.
		err := w.writeFaded(w.fifo[0], fadeToSilence)
		if err != nil {
			return 0, err
		}

		w.playing, w.fadeIn = false, true
	default:
		if len(w.zero) != len(pcm) {
			w.zero = make([]byte, len(pcm))
		}

		_, err := audio.WriteGain(w.w, w.zero, 1, &w.buf)
		if err != nil {
			return 0, fmt.Errorf("delay silence: %w", err)
		}
	}

	return len(pcm), nil
}

// push queues a copy of pcm. The converter in front emits 937 and 938 frame blocks in turn,
// so each block keeps its own length.
func (w *delayWriter) push(pcm []byte, gain float64) {
	var reused []byte
	if n := len(w.free); n > 0 {
		reused, w.free = w.free[n-1][:0], w.free[:n-1]
	}

	w.fifo = append(w.fifo, delayed{pcm: append(reused, pcm...), gain: gain})
}

// pop drops the n oldest blocks.
func (w *delayWriter) pop(n int) {
	for _, b := range w.fifo[:n] {
		w.free = append(w.free, b.pcm)
	}

	w.fifo = append(w.fifo[:0], w.fifo[n:]...)
}

// writeFaded writes block with a linear ramp from or to silence.
func (w *delayWriter) writeFaded(block delayed, direction fadeDirection) error {
	w.ramp = append(w.ramp[:0], block.pcm...)
	w.samples = fade(w.ramp, direction, w.samples)

	_, err := audio.WriteGain(w.w, w.ramp, block.gain, &w.buf)
	if err != nil {
		return fmt.Errorf("delay fade: %w", err)
	}

	return nil
}

// fadeDirection is which way fade ramps.
type fadeDirection int

const (
	fadeFromSilence fadeDirection = iota // from silence to full: the first frame is zero
	fadeToSilence                        // from full to silence: the last frame is zero
)

// fade ramps 48 kHz S16_LE stereo in place, frame by frame: from silence to full, or from
// full to silence, so the first or the last frame is zero. Bytes after the last whole
// frame are left alone. samples is scratch space, returned for reuse.
func fade(pcm []byte, direction fadeDirection, samples []int16) []int16 {
	const (
		channels       = 2
		bytesPerSample = 2 // S16_LE
	)

	frames := len(pcm) / (channels * bytesPerSample)
	if cap(samples) < frames*channels {
		samples = make([]int16, frames*channels)
	}

	samples = samples[:frames*channels]

	_, err := binary.Decode(pcm, binary.LittleEndian, samples)
	if err != nil {
		return samples // cannot happen: pcm holds at least frames whole frames
	}

	for frame := range frames {
		// 0 <= gain <= 1, so every scaled sample stays within int16.
		gain := float64(frame) / float64(max(frames-1, 1))
		if direction == fadeToSilence {
			gain = 1 - gain
		}

		for c := range channels {
			s := &samples[frame*channels+c]
			*s = int16(math.Round(float64(*s) * gain))
		}
	}

	_, err = binary.Encode(pcm, binary.LittleEndian, samples)
	if err != nil {
		return samples // cannot happen: samples came from pcm
	}

	return samples
}

// tapWriter never lets a slow Snapcast pipe stall the physical DAC. One PCM block is
// below PIPE_BUF, so the non-blocking tap write is either complete or safely dropped.
// The tap carries the mix before this speaker's volume and bass: every follower applies
// its own.
// With the leader's gain baked in, a follower scaled it a second time -- the WLA and the
// ST10 both at 10 left the ST10 at about 1%, silent (2026-09-29).
// With no follower the tap stays quiet: feeding it cost snapserver 13-15% CPU and its
// anchor client 4-5% on a speaker playing alone, which Spotify needed (2026-09-29). So it
// does with only outputs of another kind playing along: they take the mix through TapMix.
type tapWriter struct {
	primary io.Writer
	tapFD   int
	on      *atomic.Bool
	stalls  *tapStalls
	buf     []byte
	quiet   int // bytes of digital silence in a row; only the Mixer's goroutine touches it
}

// newTapWriter writes to primary and, while on, taps every block into the pipe tapFD.
func newTapWriter(primary io.Writer, tapFD int, on *atomic.Bool, stalls *tapStalls) *tapWriter {
	// Start with the silence hold exhausted. Until the first sound, a slow-starting
	// snapserver would only drop standby silence and report a spurious stall.
	return &tapWriter{primary: primary, tapFD: tapFD, on: on, stalls: stalls, quiet: tapSilenceHold}
}

// tapSilenceHold is how much digital silence still goes to snapserver. The Mixer feeds the
// DAC silence in standby, and with followers connected the tap sent all of it: a WLA
// leader in standby streamed ~430 KB/s over Wi-Fi and spent ~15 % CPU in snapserver, its
// followers ~6 % each (2026-10-30). With the pipe quiet snapserver sends nothing; the
// first block with sound goes out at once. Gaps between tracks are much shorter.
const tapSilenceHold = 5 * audio.BytesPerSecond

func (w *tapWriter) Write(pcm []byte) (int, error) { return w.WriteGain(pcm, 1) }

// WriteGain writes the block to the speaker's own output; the tap got it already.
func (w *tapWriter) WriteGain(pcm []byte, gain float64) (int, error) {
	written, err := audio.WriteGain(w.primary, pcm, gain, &w.buf)
	if err != nil {
		return written, fmt.Errorf("primary output: %w", err)
	}

	return written, nil
}

// Tap gets the block before bass (audio.Tapper); the Mixer calls it right before
// WriteGain with the same samples otherwise.
func (w *tapWriter) Tap(pcm []byte) {
	// While the ST300 shares its TV input, shareTV feeds the tap instead.
	if !w.on.Load() || tvSharing.Load() {
		w.stalls.stopNow()

		return
	}

	if audio.AllZero(pcm) {
		w.quiet = min(w.quiet+len(pcm), tapSilenceHold+1)
		if w.quiet > tapSilenceHold {
			w.stalls.stopNow()

			return
		}
	} else {
		w.quiet = 0
	}

	writeTap(w.tapFD, pcm, w.stalls)
}

// TapMix passes the mix as mixed on to the outputs of another kind (audio.MixTapper). Not
// while the ST300 shares its TV input: that sound never went through the Mixer.
func (*tapWriter) TapMix(pcm []byte) {
	if hub := mixOutputs.Load(); hub != nil && !tvSharing.Load() {
		hub.TapMix(pcm)
	}
}

// tapWanted reports whether anything takes the mix the tap is handed: a Snapcast listener, or
// an output of another kind, also one that is being called again. The Mixer asks it while this
// speaker is muted or at 0 (audio.Mixer.SetTapWanted).
func tapWanted(snapcast *atomic.Bool) func() bool {
	return func() bool {
		hub := mixOutputs.Load()

		return snapcast.Load() || hub != nil && hub.TakesMix()
	}
}

// tapLateAfter is how much audio may wait in the tap's pipe before the tap counts snapserver
// as stalled. snapserver reads a chunk every 20 ms and the Mixer hands over up to a DAC
// period (80 ms) at once, so a reader that keeps up leaves less than about 100 ms; more is
// audio the followers get late, or never.
const tapLateAfter = 250 * time.Millisecond

// tapBurst is what a reader that keeps up may leave in the pipe on top of where it stands: a
// DAC period handed over at once, and a chunk.
const tapBurst = 100 * time.Millisecond

// tapFloorWindow is half the time over which the tap takes the pipe's lowest fill as where
// it stands: many DAC periods, and short next to a stall that matters. A stall ends once the
// pipe has stayed back within a burst of it for two windows: a reader that falls behind in
// steps, or a full pipe that takes some blocks, is one stall, not one per step or block.
const tapFloorWindow = 500 * time.Millisecond

// tapStandingQuiet is how long a standing backlog must stay under tapLateAfter to be over.
// snapserver can keep a backlog in the pipe for good while it reads on time: it restarts
// its schedule when it reads too late, and the audio that comes after that waits from then
// on. Each burst of the DAC then crossed tapLateAfter: on an ST300 leading with 180 ms
// standing, 11 stalls a second that were none, which rotated the log twice in 8 minutes
// (2027-01-02).
const tapStandingQuiet = time.Minute

// tapFrameBytes is one S16 stereo frame, the tap's format.
const tapFrameBytes = 4

// tapStalls follows the stalls of snapserver's pipe reader, as the tap sees them: a backlog
// past tapLateAfter, or a block the full pipe had no room for. During a 3 s stall the
// followers heard a hole and soundtapd's health lines showed nothing (2026-12-12). Each
// stall counts in GET /api/health and logs one line with its length when it ends.
//
// A stall is a crossing of tapLateAfter that rises more than tapLateAfter-tapBurst above
// where the pipe stands, its lowest fill of the last half second to second: from a pipe that
// stands at a burst, any crossing. It ends once the pipe has stayed back within a burst of
// where it stands (tapFloorWindow), also where the reader left the audio it was late for
// standing, and lasted until the pipe was last that high. A crossing that rises less belongs
// to a standing backlog, which counts as one stall: it logs a line when it begins, and its
// own stall line once it has not crossed for tapStandingQuiet. A backlog that a stall leaves
// behind counts with that stall.
// Only one goroutine writes through a tapStalls.
type tapStalls struct {
	bytesPerSecond    int
	log               *slog.Logger
	count             tapCounters
	since             time.Time // when the current stall began; zero while none is on
	high              time.Time // the current stall's last write that dropped or rose past a burst
	dropped, peak     int       // the current stall's dropped bytes and its largest backlog
	stallEnded        time.Time // when the last stall ended
	lowNow, lowBefore int       // the lowest fill in the current floor window, and in the one before
	windowAt          time.Time // when the current floor window began
	standing          time.Time // when the standing backlog began; zero while none stands
	lastOver          time.Time // its last crossing of tapLateAfter
	standingPeak      int       // its largest backlog
	standingBase      int       // where the pipe stood when it began
	standingCounted   bool      // it counted as a stall of its own: no stall left it behind
}

// tapCounters are the counters a tapStalls adds to: the process-wide ones GET /api/health
// reports, or a test's own.
type tapCounters struct {
	stalls, dropped, late *atomic.Uint64
}

func newTapStalls(bytesPerSecond int, log *slog.Logger) *tapStalls {
	return &tapStalls{
		bytesPerSecond: bytesPerSecond, log: log,
		count: tapCounters{
			stalls: &counters.TapStalls, dropped: &counters.TapDroppedFrames, late: &counters.TapLateFrames,
		},
	}
}

// duration is bytes of tap audio as time.
func (s *tapStalls) duration(bytes int) time.Duration {
	return time.Duration(int64(bytes) * int64(time.Second) / int64(s.bytesPerSecond))
}

// floor takes the fill after a write at now and returns where the pipe stands: its lowest
// over the current floor window and the one before.
func (s *tapStalls) floor(now time.Time, queued int) int {
	switch {
	case s.windowAt.IsZero() || now.Sub(s.windowAt) >= 2*tapFloorWindow:
		// After a pause in writing the old windows say nothing about the pipe.
		s.lowNow, s.lowBefore, s.windowAt = queued, queued, now
	case now.Sub(s.windowAt) >= tapFloorWindow:
		s.lowNow, s.lowBefore, s.windowAt = queued, s.lowNow, now
	default:
		s.lowNow = min(s.lowNow, queued)
	}

	return min(s.lowNow, s.lowBefore)
}

// observe takes one write at now: dropped bytes did not fit, queued bytes wait in the pipe
// after it.
func (s *tapStalls) observe(now time.Time, dropped, queued int) {
	floor := s.floor(now, queued)
	rise, over := s.duration(max(queued-floor, 0)), s.duration(queued) > tapLateAfter

	if s.since.IsZero() {
		switch {
		case dropped > 0 || over && rise > tapLateAfter-tapBurst:
			// The reader stopped taking bytes when the pipe began to rise above where it stood.
			s.since, s.high = now.Add(-rise), now
			s.count.stalls.Add(1)
		case over:
			s.over(now, queued, floor)

			return
		default:
			if !s.standing.IsZero() && now.Sub(s.lastOver) >= tapStandingQuiet {
				s.endStanding()
			}

			return
		}
	}

	s.dropped += dropped
	s.peak = max(s.peak, queued)

	s.count.dropped.Add(uint64(dropped / tapFrameBytes)) //nolint:gosec // dropped >= 0

	switch {
	case dropped > 0 || rise > tapBurst:
		s.high = now
	case now.Sub(s.high) >= 2*tapFloorWindow:
		s.stop(now)
	default: // back within a burst, not yet for long
	}
}

// over takes a crossing of tapLateAfter that is no stall: part of a standing backlog,
// which begins with it if none stands.
func (s *tapStalls) over(now time.Time, queued, floor int) {
	if s.standing.IsZero() {
		// A backlog a stall left behind is that stall's: it counted already, and its late frames.
		s.standing, s.standingPeak, s.standingBase = now, queued, floor
		s.standingCounted = s.stallEnded.IsZero() || now.Sub(s.stallEnded) > 2*tapFloorWindow

		if s.standingCounted {
			s.count.stalls.Add(1)
		}

		s.log.Warn("multiroom tap backlog", "standing", s.duration(floor).Round(time.Millisecond),
			"late", s.duration(queued).Round(time.Millisecond))
	}

	s.lastOver = now

	// A rise past a burst may be a stall on its way: its peak is the stall's, not the backlog's.
	if s.duration(queued-floor) <= tapBurst {
		s.standingPeak = max(s.standingPeak, queued)
	}
}

// stop ends the current stall, if one is on: the reader caught up, or the tap stopped
// writing, which leaves nothing more to wait for. A stall left open would end at the next
// group's first block, hours long.
func (s *tapStalls) stop(now time.Time) {
	if s.since.IsZero() {
		return
	}

	s.count.late.Add(uint64(s.peak / tapFrameBytes)) //nolint:gosec // peak >= 0
	s.log.Warn("multiroom tap stall", "lasted", s.high.Sub(s.since).Round(time.Millisecond),
		"late", s.duration(s.peak).Round(time.Millisecond), "dropped", s.duration(s.dropped).Round(time.Millisecond))
	s.since, s.dropped, s.peak, s.stallEnded = time.Time{}, 0, 0, now
}

// endStanding ends the standing backlog, if one is on, with its stall line.
func (s *tapStalls) endStanding() {
	if s.standing.IsZero() {
		return
	}

	if s.standingCounted {
		s.count.late.Add(uint64(s.standingPeak / tapFrameBytes)) //nolint:gosec // peak >= 0
	}

	s.log.Warn("multiroom tap stall", "lasted", s.lastOver.Sub(s.standing).Round(time.Millisecond),
		"late", s.duration(s.standingPeak).Round(time.Millisecond), "dropped", time.Duration(0),
		"standing", s.duration(s.standingBase).Round(time.Millisecond))
	s.standing = time.Time{}
}

// stopNow is stop at the time it is called, and ends a standing backlog that has not crossed
// for tapStandingQuiet. It reads the clock only with either on: the tap calls it for every
// block it does not write.
func (s *tapStalls) stopNow() {
	if s.since.IsZero() && s.standing.IsZero() {
		return
	}

	now := time.Now()
	s.stop(now)

	if now.Sub(s.lastOver) >= tapStandingQuiet {
		s.endStanding()
	}
}

// finish ends the stall and the standing backlog, if on: nothing writes through s again.
func (s *tapStalls) finish() {
	s.stop(time.Now())
	s.endStanding()
}

// writeTap writes one block to the non-blocking tap. A full pipe drops the block: the
// followers hear a hole.
func writeTap(fd int, p []byte, stalls *tapStalls) {
	n, _ := syscall.Write(fd, p)
	queued, _ := pipeQueued(uintptr(fd))
	stalls.observe(time.Now(), len(p)-max(n, 0), queued)
}
