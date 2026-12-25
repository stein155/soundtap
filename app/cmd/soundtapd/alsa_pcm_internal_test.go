// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package main

import (
	"encoding/binary"
	"errors"
	"slices"
	"sync"
	"testing"
	"time"
	"unsafe"
)

// The ioctl structs must match the kernel's, or every ioctl number is wrong:
// include/uapi/sound/asound.h, with C long the size of a pointer.
func TestALSAStructsMatchTheKernel(t *testing.T) {
	t.Parallel()

	hwSize, swSize, xferSize := uintptr(604), uintptr(104), uintptr(12)
	if unsafe.Sizeof(uintptr(0)) == 8 {
		hwSize, swSize, xferSize = 608, 136, 24
	}

	if got := unsafe.Sizeof(*(*sndHWParams)(nil)); got != hwSize {
		t.Errorf("snd_pcm_hw_params %d bytes, want %d", got, hwSize)
	}

	if got := unsafe.Sizeof(*(*sndSWParams)(nil)); got != swSize {
		t.Errorf("snd_pcm_sw_params %d bytes, want %d", got, swSize)
	}

	if got := unsafe.Sizeof(*(*sndXferi)(nil)); got != xferSize {
		t.Errorf("snd_xferi %d bytes, want %d", got, xferSize)
	}

	// The numbers asound.h's _IOWR, _IOR, _IO and _IOW give, for 32 and 64 bits.
	want := []uintptr{0xc25c4111, 0xc0684113, 0x80044121, 0x4140, 0x40044146, 0x400c4150}
	if unsafe.Sizeof(uintptr(0)) == 8 {
		want = []uintptr{0xc2604111, 0xc0884113, 0x80084121, 0x4140, 0x40084146, 0x40184150}
	}

	got := []uintptr{ioctlHWParams, ioctlSWParams, ioctlDelay, ioctlPrepare, ioctlRewind, ioctlWritei}
	if !slices.Equal(got, want) {
		t.Errorf("ioctl numbers %#x, want %#x", got, want)
	}

	if node, ok := hwDevice("hw:0,0"); !ok || node != "/dev/snd/pcmC0D0p" {
		t.Errorf("hw:0,0 is %q %v", node, ok)
	}
}

// A cut fades the sound to zero in pcmFade, holds it there while muted, and fades the
// next sound back in over pcmFade: no step anywhere, no tail past the fade.
func TestPCMCutFadesOutAndBackIn(t *testing.T) {
	t.Parallel()

	const rate = 46875

	fade := int(pcmFade.Seconds() * rate)
	pcm := &alsaPCM{
		mu: sync.Mutex{}, fd: -1, closed: false, log: nil, rate: rate, ringFrames: 0, keep: 0,
		hist: nil, written: 0, gain: 1, mutedUntil: time.Time{}, scratch: nil,
	}

	full := func(frames int) []byte {
		b := make([]byte, frames*pcmFrameBytes)
		for i := 0; i < len(b); i += 4 {
			binary.LittleEndian.PutUint32(b[i:], uint32(1<<30))
		}

		return b
	}
	sample := func(b []byte, frame int) int32 {
		return int32(binary.LittleEndian.Uint32(b[frame*pcmFrameBytes:]))
	}

	out := full(2 * fade)
	pcm.ramp(out, 0)

	maxStep := int32(1<<30/fade) + 2
	prev := int32(1 << 30)

	for i := range 2 * fade {
		s := sample(out, i)
		if prev-s > maxStep || s > prev {
			t.Fatalf("fade out: frame %d steps from %d to %d", i, prev, s)
		}

		prev = s
	}

	if s := sample(out, fade); s != 0 {
		t.Errorf("still %d one fade after the cut", s)
	}

	back := full(2 * fade)
	pcm.ramp(back, 1)

	if s := sample(back, 0); s > maxStep {
		t.Errorf("the sound after the cut starts at %d", s)
	}

	if s := sample(back, fade); s != 1<<30 {
		t.Errorf("faded back in to %d, want %d", s, 1<<30)
	}

	if g := rampGain(1, 0, fade/2, rate); g < 0.49 || g > 0.51 {
		t.Errorf("half a fade leaves gain %f", g)
	}
}

// A write the ring takes only part of waits for room before it goes on, once per part and
// never after the last frame: no loop that follows the DMA frame by frame.
func TestPCMWriteWaitsAfterAPartialWrite(t *testing.T) {
	t.Parallel()

	const (
		blockFrames = 960
		roomFrames  = 480
	)

	writes, waits := 0, 0
	some := func(pcm []byte) (int, error) {
		writes++

		return min(len(pcm), roomFrames*pcmFrameBytes), nil
	}

	wrote, err := writeWaiting(make([]byte, blockFrames*pcmFrameBytes), some, func() { waits++ })
	if err != nil || wrote != blockFrames*pcmFrameBytes {
		t.Fatalf("wrote %d, %v", wrote, err)
	}

	if writes != blockFrames/roomFrames || waits != writes-1 {
		t.Errorf("%d writes and %d waits, want %d and one fewer", writes, waits, blockFrames/roomFrames)
	}
}

// A write that takes nothing, a full ring or the pass after an underrun, waits and goes on.
func TestPCMWriteWaitsWhenNothingFits(t *testing.T) {
	t.Parallel()

	const blockBytes = 4 * pcmFrameBytes

	writes, waits := 0, 0
	some := func(pcm []byte) (int, error) {
		writes++
		if writes == 1 {
			return 0, nil
		}

		return len(pcm), nil
	}

	wrote, err := writeWaiting(make([]byte, blockBytes), some, func() { waits++ })
	if err != nil || wrote != blockBytes {
		t.Fatalf("wrote %d, %v", wrote, err)
	}

	if writes != 2 || waits != 1 {
		t.Errorf("%d writes and %d waits, want 2 and 1", writes, waits)
	}
}

// An error ends the write with what was done before it, and nothing waits for a ring that
// will take no more.
func TestPCMWriteEndsOnAnErrorWithoutWaiting(t *testing.T) {
	t.Parallel()

	const blockBytes = 4 * pcmFrameBytes

	waits := 0
	some := func([]byte) (int, error) { return 0, errPCMClosed }

	wrote, err := writeWaiting(make([]byte, blockBytes), some, func() { waits++ })
	if !errors.Is(err, errPCMClosed) || wrote != 0 || waits != 0 {
		t.Errorf("wrote %d with %d waits, %v", wrote, waits, err)
	}
}

// A block that fits is one write and no wait.
func TestPCMWriteThatFitsDoesNotWait(t *testing.T) {
	t.Parallel()

	const blockBytes = 4 * pcmFrameBytes

	writes, waits := 0, 0
	some := func(pcm []byte) (int, error) {
		writes++

		return len(pcm), nil
	}

	wrote, err := writeWaiting(make([]byte, blockBytes), some, func() { waits++ })
	if err != nil || wrote != blockBytes || writes != 1 || waits != 0 {
		t.Errorf("wrote %d in %d writes with %d waits, %v", wrote, writes, waits, err)
	}
}
