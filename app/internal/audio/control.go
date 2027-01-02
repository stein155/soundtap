// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package audio

import (
	"context"
	"errors"
	"fmt"
	"math"
	"time"
)

// Health is a cumulative PCM flow snapshot. Nonzero block counts distinguish real
// audio from the silence Run emits to keep the hardware clock alive.
type Health struct {
	// BusBytes is what the feeder read off the source bus: what the bus writers wrote,
	// even while Run plays nothing of it. SourceBytes moves only as Run plays the
	// jitter buffer, so with seconds queued it kept moving long after every writer had
	// stopped.
	BusBytes uint64
	// BusNonzeroBlocks counts the reads off the bus that carried sound, as they are read:
	// the writer's sound now, not the jitter buffer's seconds behind it.
	BusNonzeroBlocks    uint64
	SourceBytes         uint64
	SourceNonzeroBlocks uint64
	// SourceLoudBlocks counts the source blocks whose peak reached QuietLevel, the level
	// SetQuietLevel set, while one is set (0: none): a line input's noise floor is never
	// all zero.
	SourceLoudBlocks   uint64
	QuietLevel         int
	MixedBytes         uint64
	MixedNonzeroBlocks uint64
	SinkBytes          uint64
	SinkNonzeroBlocks  uint64
	Underruns          uint64 // times the jitter buffer ran dry and silence was emitted
	// NewSourceStarts counts new sources whose first audio left the jitter buffer: the
	// old source's queued blocks, still playing until the switch's flush, do not count.
	NewSourceStarts uint64
}

// Health reports PCM crossing the FIFO reader, mixer, and sink writer respectively.
func (m *Mixer) Health() Health {
	return Health{
		BusBytes:            m.busBytes.Load(),
		BusNonzeroBlocks:    m.busNonzeroBlocks.Load(),
		SourceBytes:         m.sourceBytes.Load(),
		SourceNonzeroBlocks: m.sourceNonzeroBlocks.Load(),
		SourceLoudBlocks:    m.sourceLoudBlocks.Load(),
		QuietLevel:          int(m.quietLevel.Load()),
		MixedBytes:          m.mixedBytes.Load(),
		MixedNonzeroBlocks:  m.mixedNonzeroBlocks.Load(),
		SinkBytes:           m.sinkBytes.Load(),
		SinkNonzeroBlocks:   m.sinkNonzeroBlocks.Load(),
		Underruns:           m.underruns.Load(),
		NewSourceStarts:     m.newSourceStarts.Load(),
	}
}

// Queued is how many blocks wait in the jitter buffer: audio that is already off the
// source bus but not yet in the sink. Multiroom sync counts it as part of the chain.
func (m *Mixer) Queued() int {
	if ch := m.queue.Load(); ch != nil {
		return len(*ch)
	}

	return 0
}

// FollowerBuffer is the live refill target for a multiroom follower: the track-change
// buffer, since snapclient has already done the jitter buffering.
const FollowerBuffer = flushBufferBlocks * blockFrames * time.Second / SampleRate

// SetLive marks the source as one that already delivers each block when it is due, as
// a multiroom follower's snapclient does. Such a source gets the short track-change
// buffer instead of the 2 s prebuffer: snapclient has done the jitter buffering, and the
// prebuffer only made the follower 2 s late, more than Snapcast's latency can make up
// (2026-10-09: an ST10 follower measured 2.4 s after one underrun).
//
// A source going live also starts held: silent until Unhold. A follower's first seconds
// play before its leader has measured and set its latency, out of sync and with jumps
// at every correction; the project wants its sound on only once it is in sync.
//
// buffer is the refill target: FollowerBuffer for a follower, longer for a source whose
// blocks come in with more jitter. 0 ends live mode.
func (m *Mixer) SetLive(buffer time.Duration) {
	blocks := int32(buffer / (blockFrames * time.Second / SampleRate))
	live := blocks > 0
	m.live.Store(blocks)
	m.held.Store(live)
	m.mu.Lock()
	m.closing = live
	m.mu.Unlock()
}

// Unhold lets a held live source fade in over holdFade.
func (m *Mixer) Unhold() { m.held.Store(false) }

// Held reports whether a live source is still kept silent.
func (m *Mixer) Held() bool { return m.held.Load() }

// SetStreamEnded says whether the source has written its last block, as a UPnP track that
// played to its end has. The jitter buffer running dry after that is the stream's end and
// is not counted as an underrun. The next stream on the bus sets it back to false.
func (m *Mixer) SetStreamEnded(ended bool) { //nolint:revive // ended is the stream's state, not a mode
	m.ended.Store(ended)

	if !ended {
		m.endRequest.Store(nil)
	}
}

// MarkStreamEnd queues a marker after the decoder has closed its FIFO writer.
// It fires after the mixer writes the preceding block; the output device may still
// hold a few hundred milliseconds of audio. The caller must stop the writer first.
func (m *Mixer) MarkStreamEnd() <-chan struct{} {
	done := make(chan struct{})
	m.endRequest.Store(&done)

	f := m.bus.Load()
	if f != nil {
		_ = f.SetReadDeadline(time.Now())
	}

	return done
}

// holdFade is how long a released live source takes to come up from silence.
const holdFade = time.Second

func (m *Mixer) refillTarget() int {
	if n := m.live.Load(); n > 0 {
		return int(n)
	}

	if n := m.prebuffer.Load(); n > 0 {
		return int(n)
	}

	return prebufferBlocks
}

// SetSourceGain sets the fixed input gain of the source now playing, as stock's
// wifiAttenuation/auxAttenuation. It scales the source only: announcements
// keep their own level, and the multiroom tap stays untrimmed so a follower applies
// its own source's gain, not the leader's as well.
func (m *Mixer) SetSourceGain(g float64) {
	m.mu.Lock()
	m.srcTrim = g
	m.mu.Unlock()
}

// SetTapWanted tells the Mixer how to learn whether anything takes its tap: a Snapcast
// listener or an output of another kind. Only then does a muted speaker, or one at 0, give
// the tap a block of its own (stepInto).
func (m *Mixer) SetTapWanted(wanted func() bool) {
	m.mu.Lock()
	m.tapWanted = wanted
	m.mu.Unlock()
}

// SetPrebuffer replaces the 2 s startup/underrun prebuffer, for a model whose network
// stalls for longer than that (the ST20's own BCO Wi-Fi). Takes effect on the next Run.
func (m *Mixer) SetPrebuffer(d time.Duration) {
	m.prebuffer.Store(int32(d / (blockFrames * time.Second / SampleRate)))
}

// Flush drops the jitter buffer — the bulk of the audio queued for the DAC — without
// closing the PCM device, since a McASP stop/start is audible as a crack. It is what
// makes a track change stop the previous track instead of letting it play out.
//
// What survives is deliberately small and bounded rather than drained: the block the
// feeder has in hand (20 ms), the source FIFO (BusPipeBytes, 85 ms), the sink pipe
// (SinkPipeBytes, 43 ms) and the DAC ring (SinkBufferMicros, 320 ms) — about 470 ms
// in total, against roughly 1.4 s with the stock aplay and pipe sizes.
//
// The feeder also drops what sits in the bus FIFO at that moment. Call after the
// old writer stopped (preset switch: ffmpeg killed first; Spotify: the synchronous
// sink-close hook uses FlushWait before allowing the new track to write), so those bytes are the
// old stream's tail. Kept, they played as a blip of the previous station just before
// the new one began.
//
// Padding the flush with silence to "push the old audio out" was also tried and
// removed. It cannot work: the PCM downstream of this point is already past the gain
// stage and drains at real time whatever we write next, so silence does not replace
// it — it queues behind it. The listener heard the same old-track tail and then an
// extra gap as long as the silence, which on the ST10's direct-DAC path was 1.3 s
// against buffers that path does not even have. Shortening the sink ring is the only
// thing that actually reduces this tail.
func (m *Mixer) Flush() {
	m.flushWakeMu.Lock()
	defer m.flushWakeMu.Unlock()

	m.flushGen.Add(1)
}

// NewSource is Flush for a source switch: the next audio is another source starting, not
// the next track of the same one. It starts behind the full prebuffer, as after Run's start,
// instead of the short trackRestartBlocks a track change gets; a flush before its first
// block (Flush, FlushWait) does not shorten that.
func (m *Mixer) NewSource() {
	m.flushWakeMu.Lock()
	defer m.flushWakeMu.Unlock()

	m.sourceFlush.Store(m.flushGen.Add(1))
}

// Discard drops everything read off the bus while on, still counted in BusBytes, so a
// handoff can wait for the old writer to go quiet without the Mixer playing what it wrote
// meanwhile. After a Flush the Mixer plays new blocks after flushBufferBlocks, and
// librespot writes for about half a second after its pause: that tail played between the
// handoff's two flushes and reached the DAC after its mute had ended (ST20, 2026-12-12).
// Turn it off before the handoff's last flush (NewSource), which drops a block read across the edge.
func (m *Mixer) Discard(on bool) { m.discard.Store(on) }

// errBusNotRunning is FlushWait's answer while no feeder reads the source bus.
var errBusNotRunning = errors.New("audio bus is not running")

// flushPollInterval is how often FlushWait looks whether the feeder acknowledged.
const flushPollInterval = 5 * time.Millisecond

// FlushWait is a producer barrier: the caller must stop writing old PCM before
// calling it and may write the new stream only after it returns successfully.
// Unlike Flush, it wakes an idle FIFO reader and waits until it has discarded the
// old bytes. Otherwise that reader can discard the new track's first packet later.
func (m *Mixer) FlushWait(ctx context.Context) error {
	m.flushWaitMu.Lock()
	defer m.flushWaitMu.Unlock()

	bus := m.bus.Load()
	if bus == nil {
		return errBusNotRunning
	}

	m.flushWakeMu.Lock()
	gen := m.flushGen.Add(1)
	err := bus.SetReadDeadline(time.Now())
	m.flushWakeMu.Unlock()

	if err != nil {
		return fmt.Errorf("wake audio bus: %w", err)
	}

	tick := time.NewTicker(flushPollInterval)
	defer tick.Stop()

	for m.flushAck.Load() < gen {
		select {
		case <-ctx.Done():
			return fmt.Errorf("wait for the audio bus flush: %w", ctx.Err())
		case <-tick.C:
		}
	}

	return nil
}

// SetQuietLevel has the Mixer measure each source block's peak, as a sample of at most
// 32767, and count the blocks that reach level in Health.SourceLoudBlocks; 0 stops it.
// soundtapd sets it while AUX plays, whose silence is the input's noise floor, not zeros.
func (m *Mixer) SetQuietLevel(level int) {
	m.quietLevel.Store(int32(min(max(level, 0), math.MaxInt16)))
	m.sourcePeak.Store(0)
}

// TakeSourcePeak is the highest source peak measured since the last call, 0 when none was.
func (m *Mixer) TakeSourcePeak() int { return int(m.sourcePeak.Swap(0)) }

// measureSource counts block in sourceLoudBlocks and sourcePeak while a quiet level is set.
func (m *Mixer) measureSource(block []byte) {
	level := m.quietLevel.Load()
	if level == 0 {
		return
	}

	peak := peakPCM(block)
	if peak >= level {
		m.sourceLoudBlocks.Add(1)
	}

	for old := m.sourcePeak.Load(); peak > old && !m.sourcePeak.CompareAndSwap(old, peak); {
		old = m.sourcePeak.Load()
	}
}
