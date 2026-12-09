// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package audio

import (
	"bytes"
	"sync"
	"testing"
	"time"
)

type codecGains struct {
	mu    sync.Mutex
	gains []float64
}

func (c *codecGains) SetGain(g float64) {
	c.mu.Lock()
	defer c.mu.Unlock()

	c.gains = append(c.gains, g)
}

func (c *codecGains) last() float64 {
	c.mu.Lock()
	defer c.mu.Unlock()

	return c.gains[len(c.gains)-1]
}

// With the volume in the codec a step goes there at once and the PCM stays at full
// scale, the way stock does it (ADR 0012).
func TestCodecVolumeKeepsPCMAtFullScale(t *testing.T) {
	t.Parallel()

	codec := &codecGains{mu: sync.Mutex{}, gains: nil}
	mixer := NewMixer(nil, true)
	mixer.SetVolume(50)
	mixer.SetCodecVolume(codec, nil)
	mixer.SetVolume(3)

	if got := codec.last(); got != stockVolumeGain(3) {
		t.Fatalf("codec gain = %g, want %g", got, stockVolumeGain(3))
	}

	block, gain, _ := mixer.stepInto(make([]byte, blockBytes), nil, pcm(blockFrames, 12000), true)
	if gain != 1 || sampleAt(block, 0) != 12000 {
		t.Fatalf("PCM = %d at gain %g, want 12000 at 1", sampleAt(block, 0), gain)
	}
	// A sink that cannot play the PCM at full scale keeps the volume in the PCM.
	block, _, _ = mixer.stepInto(make([]byte, blockBytes), nil, pcm(blockFrames, 12000), false)
	if sampleAt(block, 0) >= 12000 {
		t.Fatalf("non-deferred PCM = %d, want the master applied", sampleAt(block, 0))
	}
}

// A chime louder than the listening volume turns the codec up when it reaches the DAC,
// and the source is turned down by the same ratio in the PCM meanwhile.
func TestCodecVolumeBoostsForALouderAnnouncement(t *testing.T) {
	t.Parallel()

	codec := &codecGains{mu: sync.Mutex{}, gains: nil}
	mixer := NewMixer(nil, true)
	mixer.SetVolume(3)
	mixer.SetCodecVolume(codec, func() time.Duration { return 10 * time.Millisecond })
	mixer.Announce(bytes.NewReader(bytes.Repeat(pcm(1, 1000), blockFrames)), stockVolumeGain(40))
	// The clip is read on its own goroutine: mix only once its first block is there.
	queued := func() int {
		mixer.mu.Lock()
		defer mixer.mu.Unlock()

		return len(mixer.ann)
	}
	for wait := time.Now().Add(5 * time.Second); queued() == 0; time.Sleep(time.Millisecond) {
		if time.Now().After(wait) {
			t.Fatal("the clip never reached the mixer")
		}
	}

	block, _, _ := mixer.stepInto(make([]byte, blockBytes), nil, pcm(blockFrames, 10000), true)
	mixer.curGain = 1 // the duck is a separate ramp

	if got := codec.last(); got != stockVolumeGain(3) {
		t.Fatalf("codec turned up before the clip reached the DAC: %g", got)
	}

	want := 10000*mixer.curGain*stockVolumeGain(3)/stockVolumeGain(40) + 1000
	if got := float64(sampleAt(block, 0)); got > want+2 {
		t.Fatalf("mixed PCM = %g, want at most %g", got, want+2)
	}

	deadline := time.Now().Add(5 * time.Second)
	for codec.last() != stockVolumeGain(40) {
		if time.Now().After(deadline) {
			t.Fatalf("codec gain = %g, never boosted to %g", codec.last(), stockVolumeGain(40))
		}

		time.Sleep(time.Millisecond)
	}

	for mixer.Announcing() {
		mixer.stepInto(make([]byte, blockBytes), nil, nil, true)
	}

	mixer.stepInto(make([]byte, blockBytes), nil, nil, true)

	for codec.last() != stockVolumeGain(3) {
		if time.Now().After(deadline) {
			t.Fatalf("codec gain = %g after the clip, want %g", codec.last(), stockVolumeGain(3))
		}

		time.Sleep(time.Millisecond)
	}
}

// slowCodec is a codec whose writes land only when the test says so, as the ST20's
// bit-banged writes land well after they are asked for.
type slowCodec struct {
	codecGains

	landed float64
}

func (c *slowCodec) Applied() float64 {
	c.mu.Lock()
	defer c.mu.Unlock()

	return c.landed
}

func (c *slowCodec) land() {
	c.mu.Lock()
	defer c.mu.Unlock()

	c.landed = c.gains[len(c.gains)-1]
}

// A clip louder than master is not mixed before the codec has been turned up for it:
// mixed earlier, its start played at master, and from a muted speaker not at all.
func TestCodecVolumeHoldsTheClipUntilTheBoostLands(t *testing.T) {
	t.Parallel()

	codec := &slowCodec{codecGains: codecGains{mu: sync.Mutex{}, gains: nil}, landed: 0}
	mixer := NewMixer(nil, true)
	mixer.SetVolume(0)
	mixer.SetCodecVolume(codec, func() time.Duration { return 0 })
	mixer.Announce(bytes.NewReader(bytes.Repeat(pcm(1, 1000), 4*blockFrames)), stockVolumeGain(30))

	// The boost is asked for at once, but the clip waits for it.
	for wait := time.Now().Add(5 * time.Second); codec.last() != stockVolumeGain(30); {
		block, _, _ := mixer.stepInto(make([]byte, blockBytes), nil, nil, true)
		if sampleAt(block, 0) != 0 {
			t.Fatal("clip mixed before the codec was turned up")
		}

		if time.Now().After(wait) {
			t.Fatalf("codec gain = %g, boost never asked for", codec.last())
		}

		time.Sleep(time.Millisecond)
	}

	codec.land()

	var first int16
	for wait := time.Now().Add(5 * time.Second); first == 0; time.Sleep(time.Millisecond) {
		block, _, _ := mixer.stepInto(make([]byte, blockBytes), nil, nil, true)
		first = sampleAt(block, 0)

		if time.Now().After(wait) {
			t.Fatal("the clip never played after the boost landed")
		}
	}

	if first != 1000 {
		t.Fatalf("first clip sample = %d, want 1000 (the clip's start at full scale)", first)
	}
}

// A codec write that never reports back does not swallow the clip.
func TestCodecVolumeHoldGivesUp(t *testing.T) {
	t.Parallel()

	codec := &slowCodec{codecGains: codecGains{mu: sync.Mutex{}, gains: nil}, landed: 0}
	mixer := NewMixer(nil, true)
	mixer.SetVolume(0)
	mixer.SetCodecVolume(codec, func() time.Duration { return 0 })
	mixer.Announce(bytes.NewReader(bytes.Repeat(pcm(1, 1000), 4*blockFrames)), stockVolumeGain(30))

	mixer.mu.Lock()
	held := mixer.holdForBoostLocked(time.Now())
	mixer.mu.Unlock()

	if !held {
		t.Fatal("clip not held while the boost is out")
	}

	mixer.mu.Lock()
	held = mixer.holdForBoostLocked(time.Now().Add(boostHoldMax))
	mixer.mu.Unlock()

	if held {
		t.Fatal("clip still held after boostHoldMax")
	}
}
