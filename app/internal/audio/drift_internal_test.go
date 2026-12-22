// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package audio

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math/rand/v2"
	"strconv"
	"testing"
	"time"
)

// rampFrames is n stereo frames whose left sample counts up from 0 and whose right sample
// counts down, so a frame inserted or dropped shows as a repeated or skipped step.
func rampFrames(n int) []byte {
	pcm := make([]byte, n*frameBytes)
	for i := range n {
		binary.LittleEndian.PutUint16(pcm[i*frameBytes:], uint16(int16(i%30000)))
		binary.LittleEndian.PutUint16(pcm[i*frameBytes+bytesPerSamp:], uint16(-int16(i%30000)))
	}

	return pcm
}

// leftSamples is the left channel of pcm.
func leftSamples(pcm []byte) []int {
	out := make([]int, 0, len(pcm)/frameBytes)
	for i := 0; i < len(pcm); i += frameBytes {
		out = append(out, int(int16(binary.LittleEndian.Uint16(pcm[i:]))))
	}

	return out
}

// A block read one frame short gets the mean of the middle frames inserted; one read a
// frame long loses its middle frame into such a mean. Either way the block is whole, and
// every other frame is where it was, one place on after the middle.
func TestFitBlockInsertsAndDropsTheMiddleFrame(t *testing.T) {
	t.Parallel()

	short := make([]byte, blockBytes+frameBytes)
	copy(short, rampFrames(blockFrames-1))

	if n := fitBlock(short, blockBytes-frameBytes); n != blockBytes {
		t.Fatalf("insert: length %d, want %d", n, blockBytes)
	}

	got := leftSamples(short[:blockBytes])
	if got[midFrame-1] != midFrame-1 || got[midFrame] != midFrame-1 || got[midFrame+1] != midFrame ||
		got[blockFrames-1] != blockFrames-2 {
		t.Fatalf("insert: around the middle %v, last %d", got[midFrame-1:midFrame+2], got[blockFrames-1])
	}

	long := rampFrames(blockFrames + 1)

	if n := fitBlock(long, blockBytes+frameBytes); n != blockBytes {
		t.Fatalf("drop: length %d, want %d", n, blockBytes)
	}

	got = leftSamples(long[:blockBytes])
	if got[midFrame-1] != midFrame-1 || got[midFrame] != midFrame || got[midFrame+1] != midFrame+2 ||
		got[blockFrames-1] != blockFrames {
		t.Fatalf("drop: around the middle %v, last %d", got[midFrame-1:midFrame+2], got[blockFrames-1])
	}

	whole := rampFrames(blockFrames)
	if n := fitBlock(whole, blockBytes); n != blockBytes || !bytes.Equal(whole, rampFrames(blockFrames)) {
		t.Fatal("a whole block changed")
	}
}

// The feeder trims one frame every trimEvery blocks while the Mixer asks for it, and the
// stream stays continuous: the ramp only repeats (insert) or skips (drop) one step there.
func TestFeedTrimsOneFrameEveryFewBlocks(t *testing.T) {
	t.Parallel()

	for _, trim := range []int32{trimInsert, trimDrop} {
		t.Run(strconv.Itoa(int(trim)), func(t *testing.T) {
			t.Parallel()

			const blocks = 4 * trimEvery

			mix := NewMixer(io.Discard, true)
			mix.trim.Store(trim)

			queue := make(chan pcmBlock, blocks)
			src := bytes.NewReader(rampFrames(blocks*blockFrames + blocks))

			go mix.feed(t.Context(), src, queue)

			played := make([]int, 0, blocks*blockFrames)

			for range blocks {
				block := <-queue
				if len(block.pcm) != blockBytes {
					t.Fatalf("block of %d bytes, want %d", len(block.pcm), blockBytes)
				}

				played = append(played, leftSamples(block.pcm)...)
			}

			trimmed := 0

			for frame := 1; frame < len(played); frame++ {
				switch step := played[frame] - played[frame-1]; step {
				case 1:
				case 1 + int(trim):
					trimmed++
				default:
					t.Fatalf("step %d at frame %d", step, frame)
				}
			}

			if trimmed != blocks/trimEvery {
				t.Fatalf("%d frames trimmed in %d blocks, want %d", trimmed, blocks, blocks/trimEvery)
			}
		})
	}
}

// driftSim is a multiroom follower in virtual time: snapclient's file player writes 50 ms
// every 50 ms on the CPU's clock, the feeder cuts the bus into blocks, and the DAC, ppm
// faster than the CPU, takes burst blocks at a time, as aplay does each period. The Mixer's
// side follows Run: a live refill to FollowerBuffer, a dry queue waits sourceWait for the
// next block before it counts an underrun, and clockTrim sees the queue after each block.
type driftSim struct {
	rnd       *rand.Rand
	clock     clockTrim
	trim      int32
	trimmed   int
	pipe      int // frames written to the bus that are not a block yet
	want      int // frames the next block reads
	queued    int // blocks in the jitter buffer
	writes    int
	filling   bool
	fix       bool
	spikes    bool // one write in simSpikeOdds wakes simWriterSpike late
	underruns int
	levels    []time.Duration // the mean of bus and queue over each 5 s window
}

const (
	simFileChunk   = 50 * time.Millisecond // snapclient's file player
	simChunk       = 2400                  // frames per write
	simWriterLate  = time.Millisecond      // how late a write may wake
	simDACLate     = time.Millisecond      // how late the DAC's period may be served
	simSpikeOdds   = 100                   // one write in so many wakes simWriterSpike late
	simWriterSpike = 30 * time.Millisecond
)

// writeAt is when snapclient's nth write lands: on its 50 ms grid, a little late at times,
// and with spikes now and then a lot.
func (s *driftSim) writeAt(n int) time.Duration {
	late := time.Duration(s.rnd.Int64N(int64(simWriterLate)))
	if s.spikes && s.rnd.IntN(simSpikeOdds) == 0 {
		late = simWriterSpike
	}

	return time.Duration(n)*simFileChunk + late
}

// write lands one snapclient write and cuts what it can into blocks, as feed does.
func (s *driftSim) write() {
	s.pipe += simChunk
	s.writes++

	for s.pipe >= s.want {
		s.pipe -= s.want
		s.queued++
		s.want = trimmedRead(s.trim, &s.trimmed) / frameBytes
	}
}

// take is Run's turn for one block at now: checkFill, takeSource and trackDrift.
func (s *driftSim) take(now time.Duration, next *time.Duration) {
	if s.filling && s.queued >= int(FollowerBuffer/blockDuration) {
		s.filling = false
	}

	if !s.filling {
		if s.queued == 0 && *next <= now+sourceWait && s.pipe+simChunk >= s.want {
			s.write()
			*next = s.writeAt(s.writes)
		}

		if s.queued > 0 {
			s.queued--
		} else {
			s.underruns++
			s.filling = true
		}
	}

	if s.filling || !s.fix {
		s.clock, s.trim = clockTrim{}, 0

		return
	}

	if trim, ok := s.clock.observe(s.queued); ok {
		s.trim = trim
	}
}

// run plays length of a DAC ppm faster than the CPU (negative: slower), taking burst blocks
// per period.
func (s *driftSim) run(length time.Duration, ppm float64, burst int) {
	period := time.Duration(float64(time.Duration(burst)*blockDuration) / (1 + ppm*1e-6))
	next := s.writeAt(0)

	var (
		sum     time.Duration
		samples int
	)

	for tick := 0; ; tick++ {
		now := time.Duration(tick)*period + time.Duration(s.rnd.Int64N(int64(simDACLate)))
		if now > length {
			return
		}

		for next <= now {
			s.write()
			next = s.writeAt(s.writes)
		}

		for range burst {
			s.take(now, &next)

			sum += time.Duration(s.queued*blockFrames+s.pipe) * time.Second / SampleRate
			samples++

			if samples == trimWindow {
				s.levels = append(s.levels, sum/time.Duration(samples))
				sum, samples = 0, 0
			}
		}
	}
}

// simulateDrift plays an hour and returns the underruns and the span of the chain's level
// from the tenth minute on, which the leader's latency has to follow.
func simulateDrift(ppm float64, burst int, fix, spikes bool) (int, time.Duration) {
	sim := &driftSim{
		rnd: rand.New(rand.NewPCG(1, 2)), want: blockFrames, filling: true, fix: fix, spikes: spikes,
	}

	sim.run(time.Hour, ppm, burst)

	tail := sim.levels[len(sim.levels)/6:]
	lowest, highest := tail[0], tail[0]

	for _, level := range tail {
		lowest, highest = min(lowest, level), max(highest, level)
	}

	return sim.underruns, highest - lowest
}

// A DAC 100 or 200 ppm off the CPU's clock, faster or slower, plays an hour without an
// underrun, and the chain stays within about one block, which the leader's walk follows.
// Without the trim the same hour runs dry again and again when the DAC is the faster.
func TestClockTrimHoldsADriftingFollower(t *testing.T) {
	t.Parallel()

	for _, burst := range []int{1, 4} {
		for _, ppm := range []float64{100, 200, -100, -200, 0} {
			t.Run(fmt.Sprintf("burst%d/%+.0fppm", burst, ppm), func(t *testing.T) {
				t.Parallel()

				underruns, span := simulateDrift(ppm, burst, true, false)
				old, oldSpan := simulateDrift(ppm, burst, false, false)
				t.Logf("trimmed: %d underruns, chain within %v; untrimmed: %d underruns, chain within %v",
					underruns, span, old, oldSpan)

				if underruns != 0 {
					t.Errorf("%d underruns in an hour with the trim, want 0", underruns)
				}

				if span > 30*time.Millisecond {
					t.Errorf("chain moved over %v with the trim, want within 30ms", span)
				}

				if want := int(ppm) / 50; ppm > 0 && old < want {
					t.Errorf("%d underruns in an hour without the trim, want the old gaps: %d or more", old, want)
				}
			})
		}
	}
}

// A write that wakes 30 ms late now and then underruns a queue held at its floor no more
// often than it does the untrimmed queue of a DAC that does not drift.
func TestClockTrimRidesOutLateWrites(t *testing.T) {
	t.Parallel()

	for _, burst := range []int{1, 4} {
		for _, ppm := range []float64{100, 200, -200} {
			t.Run(fmt.Sprintf("burst%d/%+.0fppm", burst, ppm), func(t *testing.T) {
				t.Parallel()

				underruns, _ := simulateDrift(ppm, burst, true, true)
				still, _ := simulateDrift(0, burst, false, true)
				old, _ := simulateDrift(ppm, burst, false, true)
				t.Logf("trimmed: %d underruns; untrimmed: %d, and %d without drift", underruns, old, still)

				if underruns > still {
					t.Errorf("%d underruns in an hour with the trim, want at most the %d without drift", underruns, still)
				}
			})
		}
	}
}

// Run trims only a live source that SetClockTrim marked, and a refill starts it over. A
// queue that sits empty after each block is below the floor of one block: it gets frames
// inserted once the first window ends.
func TestTrackDriftOnlyTrimsAMarkedLiveSource(t *testing.T) {
	t.Parallel()

	mix := NewMixer(io.Discard, true)
	mix.SetLive(FollowerBuffer)

	state := mixRun{ch: make(chan pcmBlock, 1)}
	window := func() int32 {
		for range trimWindow {
			mix.trackDrift(&state)
		}

		return mix.trim.Load()
	}

	if trim := window(); trim != 0 {
		t.Fatalf("trim %d on AUX's kind of live source, want 0", trim)
	}

	mix.SetClockTrim(true)

	if trim := window(); trim != trimInsert {
		t.Fatalf("trim %d on an empty queue, want %d", trim, trimInsert)
	}

	state.filling = true
	mix.trackDrift(&state)

	if trim := mix.trim.Load(); trim != 0 || state.trim != (clockTrim{}) {
		t.Fatalf("a refill kept trim %d, state %+v", trim, state.trim)
	}

	state.filling = false

	if trim := window(); trim != trimInsert {
		t.Fatalf("trim %d after the refill, want %d", trim, trimInsert)
	}

	mix.SetLive(0)
	mix.trackDrift(&state)

	if trim := mix.trim.Load(); trim != 0 || state.trim != (clockTrim{}) {
		t.Fatalf("a source that is not live kept trim %d, state %+v", trim, state.trim)
	}

	mix.SetLive(FollowerBuffer)
	window()
	mix.SetClockTrim(false)

	if trim := mix.trim.Load(); trim != 0 {
		t.Fatalf("trim %d after SetClockTrim(false), want 0", trim)
	}
}

// observe settles on the first window's lowest queue, at least trimFloor, and asks for a
// frame out while the queue sits above it, a frame in below it, and nothing at it.
func TestObserveTrimsTowardTheFirstWindow(t *testing.T) {
	t.Parallel()

	var clock clockTrim

	window := func(queued ...int) (int32, bool) {
		var (
			trim int32
			ok   bool
		)

		for block := range trimWindow {
			trim, ok = clock.observe(queued[block%len(queued)])
			if ok != (block == trimWindow-1) {
				t.Fatalf("window ended after %d blocks", block+1)
			}
		}

		return trim, ok
	}

	if trim, _ := window(9, 5, 7); trim != 0 || clock.ref != 5 {
		t.Fatalf("first window: trim %d, ref %d, want 0 and 5", trim, clock.ref)
	}

	for _, step := range []struct {
		queued []int
		want   int32
	}{
		{[]int{8, 6}, trimDrop},
		{[]int{5, 9}, 0},
		{[]int{4, 9}, trimInsert},
	} {
		if trim, _ := window(step.queued...); trim != step.want {
			t.Fatalf("lowest %v against 5: trim %d, want %d", step.queued, trim, step.want)
		}
	}

	clock = clockTrim{}

	if window(0, 3); clock.ref != trimFloor {
		t.Fatalf("a first window down to 0 set ref %d, want the floor %d", clock.ref, trimFloor)
	}
}

// A trimmed read that meets the end of the bus returns what it got, whole frames only and
// as read: fitBlock fills or cuts only a block read to the length it asked for.
func TestReadBlockLeavesAShortTrimmedReadAlone(t *testing.T) {
	t.Parallel()

	mix := NewMixer(io.Discard, true)
	mix.trim.Store(trimDrop)

	buf := make([]byte, blockBytes+frameBytes)
	trimmed := trimEvery - 1
	src := append(rampFrames(blockFrames), 0)

	read, err := mix.readBlock(bytes.NewReader(src), buf, &trimmed)
	if !errors.Is(err, io.ErrUnexpectedEOF) || read != blockBytes || !bytes.Equal(buf[:read], src[:blockBytes]) {
		t.Fatalf("read %d, err %v, block changed %t", read, err, !bytes.Equal(buf[:read], src[:blockBytes]))
	}
}
