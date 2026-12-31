// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package audio

import (
	"context"
	"io"
	"os"
	"syscall"
	"time"
	"unsafe"
)

// feed reads fixed-size blocks from the source bus into ch. A FIFO stays open across
// sources, so a transient EOF (all writers closed) is treated as a gap: feed keeps
// trying until ctx ends rather than closing ch.
//
// The bus pipe is kept small (BusPipeBytes) so what feed cannot drop on a flush stays
// bounded, and so the bus writers get real back-pressure instead of running ahead.
func (m *Mixer) feed(ctx context.Context, source io.Reader, blocks chan<- pcmBlock) {
	// A ring of buffers two wider than the channel, so a block still queued (or the
	// one Run is mixing) is never overwritten. Reusing them keeps the feeder out of
	// the allocator entirely. The channel's own capacity, not sourceBufferBlocks: a
	// long prebuffer (the ST20's 6 s) widens the channel, and a narrower ring then
	// rewrote blocks still waiting to be played.
	// Each holds one frame more than a block, for a read that drops one (trimmedRead).
	ring := make([][]byte, cap(blocks)+feedRingSpare)
	for i := range ring {
		ring[i] = make([]byte, blockBytes+frameBytes)
	}

	slot := 0
	seen := uint64(0)
	trimmed := 0

	if f, ok := source.(*os.File); ok {
		m.bus.Store(f)
		defer m.bus.CompareAndSwap(f, nil)
	}

	for {
		if ctx.Err() != nil {
			return
		}

		seen = m.dropFlushed(source, seen)

		buf := ring[slot]
		request := m.endRequest.Load()
		armEndProbe(source, request)

		read, err := m.readBlock(source, buf, &trimmed)

		if gen := m.flushGen.Load(); gen != seen {
			// The flush landed during this read: the block is (at least partly) old.
			continue
		}

		if read > 0 && !m.discard.Load() && m.acceptInput() {
			slot = (slot + 1) % len(ring)
			// Tagged with the flush generation it was read under: a send blocked on a
			// full channel can complete right after Run drained it for a flush, and
			// Run must then still recognise the block as the old stream's.
			select {
			case blocks <- pcmBlock{pcm: buf[:read], gen: seen}:
			case <-ctx.Done():
				return
			}
		}

		// A cancelled ctx makes settleEnd give up; the loop's own check then returns.
		m.settleEnd(ctx, source, request, err, seen, blocks)

		if err != nil && read == 0 {
			// No data right now (all bus writers closed -> EOF, or a transient read
			// error). Do NOT exit — the bus is long-lived and a later source will write
			// again; just wait a block-duration so we don't hot-spin, then retry. (In
			// production the bus is opened O_RDWR so this rarely fires, but the feeder's
			// survival must not depend on that.)
			select {
			case <-ctx.Done():
				return
			case <-time.After(blockFrames * time.Second / SampleRate):
			}
		}
	}
}

// readBlock reads the next block off the bus into buf, trimmed by a frame when clockTrim
// asks for one (trimmedRead), and returns its length in whole frames.
func (m *Mixer) readBlock(source io.Reader, buf []byte, trimmed *int) (int, error) {
	want := trimmedRead(m.trim.Load(), trimmed)
	read, err := io.ReadFull(source, buf[:want])
	// A short read ends at EOF, possibly mid-frame. Run mixes whole stereo frames
	// only; a trailing partial frame is dropped rather than sliced at a negative
	// offset.
	read -= read % frameBytes
	m.busBytes.Add(uint64(read))

	if nonzeroPCM(buf[:read]) {
		m.busNonzeroBlocks.Add(1)
	}

	if read == want {
		read = fitBlock(buf, read)
	}

	return read, err //nolint:wrapcheck // io.ReadFull's EOF is the feeder's to read as is
}

// dropFlushed acknowledges a flush newer than seen and returns the generation now seen.
//
// A flush also owns what sits in the bus FIFO at that moment: the writer that produced
// it (the killed ffmpeg of the previous preset, librespot before a skip) is gone, so it
// is the previous stream's tail. Left in place it became the first blocks after the
// flush and played as a blip of the old station right before the new one started.
func (m *Mixer) dropFlushed(source io.Reader, seen uint64) uint64 {
	if gen := m.flushGen.Load(); gen == seen {
		return seen
	}

	m.flushWakeMu.Lock()
	gen := m.flushGen.Load()

	if f, ok := source.(*os.File); ok {
		_ = f.SetReadDeadline(time.Time{})
	}

	discardQueued(source)
	m.flushAck.Store(gen)
	m.flushWakeMu.Unlock()

	return gen
}

// takeBlock takes the next queued block. On a dry queue it waits a beat rather than
// punching a hole in the stream at once: only a real stall (stalled) is an underrun.
// done is ctx ending.
func takeBlock(ctx context.Context, blocks <-chan pcmBlock, wait *time.Timer) (pcmBlock, bool, bool) {
	var block pcmBlock

	select {
	case block = <-blocks:
		return block, false, false
	default:
	}

	wait.Reset(sourceWait)

	select {
	case block = <-blocks:
		if !wait.Stop() {
			<-wait.C
		}

		return block, false, false
	case <-wait.C:
		return block, true, false
	case <-ctx.Done():
		if !wait.Stop() {
			<-wait.C
		}

		return block, false, true
	}
}

// pcmBlock is one bus read, tagged with the flush generation it was read under.
type pcmBlock struct {
	pcm []byte
	gen uint64
	end chan struct{}
}

// endProbe is how long a read waits for audio once the decoder has ended its stream: the
// bus is then expected to run dry.
const endProbe = 100 * time.Millisecond

// setReadDeadline bounds the next read of the bus when it is a file; time.Time{} lifts it.
func setReadDeadline(source io.Reader, at time.Time) {
	f, ok := source.(*os.File)
	if ok {
		_ = f.SetReadDeadline(at)
	}
}

// armEndProbe lets the next read of the bus give up soon while an end marker is pending.
func armEndProbe(source io.Reader, request *chan struct{}) { //nolint:gocritic // the pointer is the CAS key
	if request != nil {
		setReadDeadline(source, time.Now().Add(endProbe))
	}
}

// settleEnd runs after a read. Once the bus has run dry it queues the pending end marker
// behind the audio already sent; without one it clears a deadline that an end request or a
// flush set on a read that started earlier, even if the request was cancelled.
func (m *Mixer) settleEnd(
	ctx context.Context, source io.Reader,
	request *chan struct{}, //nolint:gocritic // the pointer is the CAS key
	err error, seen uint64, blocks chan<- pcmBlock,
) {
	if err == nil {
		return
	}

	if request == nil {
		setReadDeadline(source, time.Time{})

		return
	}

	// An end request's deadline can expire on a read that has audio waiting behind it (the
	// request sets the deadline at once, a read arms its own probe a moment earlier or
	// later): the read fails before it looks, and a marker queued now would overtake that
	// audio. The marker waits until the bus is dry.
	if queuedBytes(source) > 0 {
		setReadDeadline(source, time.Time{})

		return
	}

	if !m.endRequest.CompareAndSwap(request, nil) {
		return
	}

	setReadDeadline(source, time.Time{})

	select {
	case blocks <- pcmBlock{gen: seen, end: *request}:
	case <-ctx.Done():
	}
}

// discardQueued drops the bytes waiting in a pipe right now without blocking for more.
// Anything that is not a pipe (tests use io.Pipe) has nothing kernel-side to drop.
// fionread is FIONREAD/TIOCINQ on Linux; not every GOARCH's syscall package names it.
const fionread = 0x541B

// feedRingSpare is how many buffers feed's ring holds beyond the channel's capacity: the
// block Run is mixing and the one feed is reading into.
const feedRingSpare = 2

// queuedBytes is how many bytes wait in a pipe right now; zero for anything that is not one.
func queuedBytes(r io.Reader) int {
	file, ok := r.(*os.File)
	if !ok {
		return 0
	}

	raw, err := file.SyscallConn()
	if err != nil {
		return 0
	}

	var queued int32 // FIONREAD writes a C int

	_ = raw.Control(func(fd uintptr) {
		_, _, errno := syscall.Syscall(syscall.SYS_IOCTL, fd, fionread, uintptr(unsafe.Pointer(&queued)))
		if errno != 0 {
			queued = 0
		}
	})

	return int(queued)
}

func discardQueued(r io.Reader) {
	file, ok := r.(*os.File)
	if !ok {
		return
	}
	// Whole frames only: a writer caught mid-write must not leave the next read
	// starting halfway through a sample.
	if queued := queuedBytes(file); queued-queued%frameBytes > 0 {
		_, _ = io.CopyN(io.Discard, file, int64(queued-queued%frameBytes))
	}
}

// acceptInput leaves the bus running while the selected source is gated.
func (m *Mixer) acceptInput() bool { return m.inputAllowed == nil || m.inputAllowed() }
