// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package lpm

import (
	"bytes"
	"encoding/binary"
	"io"
	"slices"
	"testing"
	"time"
)

// FuzzLPMFrames feeds the soundbar processor's UART stream (ST300) to the frame reader:
// whatever arrives, in whatever reads and with whatever pauses, only frames for the module
// come out, a valid frame that comes whole after a pause is still found, and the readers
// of a key or content frame take any valid frame. cuts splits the noise into reads: each
// byte's low 7 bits are a read's length less one, its top bit a pause before it.
// `go test` runs the seeds; `go test -fuzz=FuzzLPMFrames ./internal/lpm` searches further.
func FuzzLPMFrames(f *testing.F) {
	key := make([]byte, 24)
	binary.BigEndian.PutUint32(key[12:], 4)
	f.Add(lpmFrame(lpmModule, lpmKey, key), []byte{}, []byte{})
	f.Add(lpmFrame(lpmModule, lpmContent, []byte{0, 0, 0, 3}), []byte{0x55, 0xaa}, []byte{0x80, 3})
	f.Add(lpmHealthAnswer(lpmProcessor, "SoundTap"), bytes.Repeat([]byte{0xff}, 200), []byte{0x7f, 0x85})
	f.Add([]byte{}, []byte{1, 2, 3}, []byte{0x81})
	f.Fuzz(func(t *testing.T, noise, tail, cuts []byte) {
		want := lpmFrame(lpmModule, lpmKey, key)
		line := &cutLine{}
		line.add(noise, cuts)
		line.chunks = append(line.chunks, want, tail)
		line.gaps = append(line.gaps, time.Second, 0)

		var frames [][]byte

		_ = lpmFrames(line, line.now, func(frame []byte) { frames = append(frames, frame) }, func(int) {})
		found := false

		for _, frame := range frames {
			if !lpmForModule(frame) {
				t.Fatalf("an invalid frame or one not for the module came out: % x", frame)
			}

			found = found || bytes.Equal(frame, want)
			_, _, _ = lpmKeyOf(frame)
			_, _ = lpmContentOf(frame)
		}
		// A frame that came before it and ran into it can hide it; nothing else can.
		if !found && !holdsValidFrame(slices.Concat(noise, want[:lpmFrameLen-1])) {
			t.Fatalf("the frame after %d bytes of noise in %d reads was not found", len(noise), len(cuts))
		}
	})
}

// cutLine gives its chunks one per Read, each after its gap.
type cutLine struct {
	chunks [][]byte
	gaps   []time.Duration
	clock  time.Time
}

func (l *cutLine) Read(dst []byte) (int, error) {
	if len(l.chunks) == 0 {
		return 0, io.EOF
	}

	l.clock = l.clock.Add(l.gaps[0])
	got := copy(dst, l.chunks[0])

	if got < len(l.chunks[0]) {
		l.chunks[0], l.gaps[0] = l.chunks[0][got:], 0
	} else {
		l.chunks, l.gaps = l.chunks[1:], l.gaps[1:]
	}

	return got, nil
}

// add splits noise into chunks as cuts says (FuzzLPMFrames), the rest in one.
func (l *cutLine) add(noise, cuts []byte) {
	for _, cut := range cuts {
		size := min(int(cut&0x7f)+1, len(noise))
		if size == 0 {
			return
		}

		l.chunks = append(l.chunks, noise[:size])
		l.gaps = append(l.gaps, time.Duration(cut>>7)*time.Second)
		noise = noise[size:]
	}

	if len(noise) > 0 {
		l.chunks = append(l.chunks, noise)
		l.gaps = append(l.gaps, 0)
	}
}

func (l *cutLine) now() time.Time { return l.clock }

// holdsValidFrame reports whether any frame-sized window of b, or of b running into a
// frame, checks out.
func holdsValidFrame(b []byte) bool {
	for i := 0; i+lpmFrameLen <= len(b); i++ {
		if lpmValid(b[i : i+lpmFrameLen]) {
			return true
		}
	}

	return false
}
