// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package audio

import "encoding/binary"

// A live source writes the bus on a clock of its own, and the DAC drains the Mixer on
// another. A multiroom follower's snapclient writes 50 ms every 50 ms of the CPU's clock;
// the DAC plays on its crystal, which on the ST20 runs 50 to 100 ppm faster. Nothing
// downstream ties one to the other: a latency change or a resync in snapclient moves which
// audio it writes, and it only writes less when a tick or a write runs late, never more
// to keep up with the DAC. So the jitter buffer drained 3 to 6 ms a minute, ran dry every
// 13 to 25 minutes and played a faded gap of 80 to 100 ms (ST20 following an ST300,
// 2026-12-22).
//
// clockTrim holds a live source's jitter buffer near where it settled. It watches the
// lowest queue in each window of trimWindow blocks: below the first window's, the feeder
// slips in one frame every trimEvery blocks during the next window; above it, it takes one
// out. A queue that only drifts settles at the edge of a block and stays there. The trim
// moves the chain by at most 0.35 ms a second, about as fast as the leader's walk of 1 ms
// per 3 s tick, so a slow lift (after a refill, say) is followed without a resync, though
// the chain meter's smoothing can lag it by a 10 ms step. The floor of trimFloor blocks
// keeps a drain in sight and a write that wakes late from running the queue dry: a queue
// whose lowest point is already empty only shows a drain as an underrun. After a refill a
// lower first window is lifted to the floor at that rate, 20 ms a minute.
type clockTrim struct {
	ref  int // the first window's lowest queue, at least trimFloor; 0 until that window ends
	low  int // the lowest queue so far in this window
	seen int // blocks so far in this window
}

// trimFloor is the least queue, in blocks, clockTrim holds: 40 ms against a write that
// wakes late or a period served late. One block ran dry on simulated 30 ms write spikes
// at 100 and 200 ppm; two keep the underruns at what the same spikes give a DAC that does
// not drift.
const trimFloor = 2

type clockTrim struct {
	ref  int // the first window's lowest queue, at least 1; 0 until that window ends
	low  int // the lowest queue so far in this window
	seen int // blocks so far in this window
}

// trimWindow is how many blocks one window takes: 5 s. snapclient's 50 ms writes and the
// DAC's 80 ms periods each swing the queue by a few blocks; over 5 s the lowest point is
// steady.
const trimWindow = 250

// trimEvery is how many blocks the feeder reads between two trimmed frames: one frame in
// 2880 is 347 ppm, above the drift of any crystal the speakers have (the ST20's 100 ppm)
// and still a tempo change of 0.6 cents while it lasts, far below what an ear can hear.
const trimEvery = 3

// The trims observe asks the feeder for: one frame in, or one out.
const (
	trimInsert int32 = -1
	trimDrop   int32 = 1
)

// observe takes the queue after one block and, at the end of a window, returns the trim
// for the next one: frames to drop per trimEvery blocks, negative to insert. ok is false
// within a window, when the trim stays as it is.
func (t *clockTrim) observe(queued int) (int32, bool) {
	if t.seen == 0 || queued < t.low {
		t.low = queued
	}

	t.seen++

	if t.seen < trimWindow {
		return 0, false
	}

	low := t.low
	t.seen = 0

	if t.ref == 0 {
		t.ref = max(low, trimFloor)
	}

	switch {
	case low < t.ref:
		return trimInsert, true
	case low > t.ref:
		return trimDrop, true
	default:
		return 0, true
	}
}

// trimmedRead is how many bytes the feeder reads for the next block: one frame more to
// drop it, one less to insert it, every trimEvery blocks while trim asks for it. count is
// the feeder's own count of blocks since the last trimmed one.
func trimmedRead(trim int32, count *int) int {
	if trim == 0 {
		*count = 0

		return blockBytes
	}

	*count++

	if *count < trimEvery {
		return blockBytes
	}

	*count = 0

	return blockBytes + int(trim)*frameBytes
}

// midFrame is where fitBlock inserts or drops a frame: the middle of the block.
const midFrame = blockFrames / 2

// fitBlock makes a block whole again that the feeder read one frame longer or shorter, as
// trimmedRead asked (read is the bytes read, which the caller checks are all it asked
// for): it drops or inserts the frame in the middle as the mean of its neighbours, and
// returns the block's length. Any other length is returned as it is.
func fitBlock(buf []byte, read int) int {
	mid := midFrame * frameBytes
	next := mid + frameBytes

	switch read {
	case blockBytes - frameBytes:
		copy(buf[next:blockBytes], buf[mid:read])
		meanFrame(buf[mid:], buf[mid-frameBytes:], buf[next:])
	case blockBytes + frameBytes:
		meanFrame(buf[mid:], buf[mid:], buf[next:])
		copy(buf[next:blockBytes], buf[next+frameBytes:read])
	default:
		return read
	}

	return blockBytes
}

// meanFrame writes the mean of frames a and b into dst; dst may be a.
func meanFrame(dst, a, b []byte) {
	for i := 0; i < frameBytes; i += bytesPerSamp {
		sum := int32(int16(binary.LittleEndian.Uint16(a[i:]))) + int32(int16(binary.LittleEndian.Uint16(b[i:])))
		binary.LittleEndian.PutUint16(dst[i:], uint16(int16(sum>>1)))
	}
}

// SetClockTrim says whether the live source writes on a clock other than the DAC's, as a
// multiroom follower's snapclient does: clockTrim then holds its queue. AUX comes off the
// codec that plays it, and its delay budget has no block to spare for the trim's floor.
// Turned off, the feeder stops trimming at once.
func (m *Mixer) SetClockTrim(on bool) {
	m.trimOn.Store(on)

	if !on {
		m.trim.Store(0)
	}
}

// trackDrift feeds clockTrim one block of a live source that plays on a clock of its own,
// and starts it over otherwise: a refill, a flush or another source ends what it measured.
func (m *Mixer) trackDrift(state *mixRun) {
	if state.filling || m.live.Load() == 0 || !m.trimOn.Load() {
		state.trim = clockTrim{}
		m.trim.Store(0)

		return
	}

	if trim, ok := state.trim.observe(len(state.ch)); ok {
		m.trim.Store(trim)
	}
}
