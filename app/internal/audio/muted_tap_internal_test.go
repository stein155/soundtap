// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package audio

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"math"
	"slices"
	"sync"
	"testing"
	"time"
)

// leaderSink is a leader's sink as soundtapd builds it: a GainWriter in front of the DAC,
// here an S32Writer, with the multiroom tap and the mix tap beside it.
type leaderSink struct {
	s32           *S32Writer
	dac, tap, mix bytes.Buffer
}

func (s *leaderSink) Write(p []byte) (int, error) { return s.WriteGain(p, 1) }

func (s *leaderSink) WriteGain(p []byte, gain float64) (int, error) {
	return s.s32.WriteGain(p, gain)
}

func (s *leaderSink) Tap(p []byte) { _, _ = s.tap.Write(p) }

func (s *leaderSink) TapMix(p []byte) { _, _ = s.mix.Write(p) }

// leaderKind is where a leader's volume goes, and the rate its DAC and tap run at.
type leaderKind struct {
	name  string
	codec bool // the volume in the codec, as on the Wireless Link, the ST10 and the ST20
	rate  int
}

func (k leaderKind) String() string { return fmt.Sprintf("%s at %d Hz", k.name, k.rate) }

// leaderKinds are both kinds of sink, each with and without rate conversion.
func leaderKinds() []leaderKind {
	return []leaderKind{
		{"volume in the PCM", false, SampleRate},
		{"volume in the PCM", false, 46875},
		{"volume in the codec", true, SampleRate},
		{"volume in the codec", true, 46875},
	}
}

// leaderRig mixes block by block as Run does once its source plays, and keeps what the
// DAC, the tap and the mix tap got of each block.
type leaderRig struct {
	mixer *Mixer
	sink  *leaderSink
	codec *codecGains
	state mixRun
}

func newLeaderRig(kind leaderKind, volume int, wanted bool) *leaderRig {
	rig := new(leaderRig)
	rig.sink = new(leaderSink)
	rig.sink.s32 = NewS32Writer(&rig.sink.dac, SampleRate)
	rig.mixer = NewMixer(rig.sink, true)
	rig.mixer.SetOutputRate(kind.rate)
	rig.mixer.SetVolume(volume)
	rig.mixer.SetTapWanted(func() bool { return wanted })

	if kind.codec {
		rig.codec = &codecGains{mu: sync.Mutex{}, gains: nil}
		rig.mixer.SetCodecVolume(rig.codec, nil)
	}

	rig.state.out = make([]byte, blockBytes)
	rig.mixer.startRun(&rig.state)

	return rig
}

// play mixes src and returns what the DAC, the tap and the mix tap got of it.
func (r *leaderRig) play(t *testing.T, src []byte) ([]byte, []byte, []byte) {
	t.Helper()

	r.sink.dac.Reset()
	r.sink.tap.Reset()
	r.sink.mix.Reset()

	var mixed mixedBlock

	_, mixed.gain, mixed.tapped = r.mixer.stepInto(r.state.out, r.state.tapOut, slices.Clone(src), r.state.deferGain)

	err := r.mixer.emit(&r.state, mixed)
	if err != nil {
		t.Fatalf("emit: %v", err)
	}

	return bytes.Clone(r.sink.dac.Bytes()), bytes.Clone(r.sink.tap.Bytes()), bytes.Clone(r.sink.mix.Bytes())
}

// toneBlock is block n of a 997 Hz tone at 12000 on both channels: no two blocks alike, so a
// converter that lost its place shows.
func toneBlock(n int) []byte {
	block := make([]byte, blockBytes)

	for frame := range blockFrames {
		at := float64(n*blockFrames+frame) / SampleRate
		sample := uint16(int16(math.Round(12000 * math.Sin(2*math.Pi*997*at))))
		binary.LittleEndian.PutUint16(block[frame*frameBytes:], sample)
		binary.LittleEndian.PutUint16(block[frame*frameBytes+bytesPerSamp:], sample)
	}

	return block
}

// leaderPair plays the same blocks on a leader at volume 30 and on one muted or at 0,
// and checks that the tap and the mix tap get the same samples from both.
type leaderPair struct {
	kind         leaderKind
	loud, silent *leaderRig
	played       int
}

func newLeaderPair(kind leaderKind, silentVolume int) *leaderPair {
	return &leaderPair{
		kind: kind, loud: newLeaderRig(kind, 30, true), silent: newLeaderRig(kind, silentVolume, true), played: 0,
	}
}

// play plays blocks more tone blocks on both and returns what the silent leader's DAC got.
func (p *leaderPair) play(t *testing.T, blocks int) [][]byte {
	t.Helper()

	dacs := make([][]byte, 0, blocks)

	for range blocks {
		src := toneBlock(p.played)
		_, loudTap, loudMix := p.loud.play(t, src)
		dac, tap, mix := p.silent.play(t, src)

		if !bytes.Equal(tap, loudTap) {
			t.Fatalf("%v block %d: the tap differs from the one at volume 30", p.kind, p.played)
		}

		if !bytes.Equal(mix, loudMix) {
			t.Fatalf("%v block %d: the mix tap differs from the one at volume 30", p.kind, p.played)
		}

		if p.loud.state.tapConvLive && !p.loud.mixer.Announcing() {
			t.Fatalf("%v block %d: a second converter runs at volume 30", p.kind, p.played)
		}

		dacs = append(dacs, dac)
		p.played++
	}

	return dacs
}

// requireSilentDAC fails unless every DAC block is digital zero.
func requireSilentDAC(t *testing.T, kind leaderKind, dacs [][]byte) {
	t.Helper()

	for n, dac := range dacs {
		if len(dac) == 0 || !AllZero(dac) {
			t.Fatalf("%v: DAC block %d of %d is not digital silence", kind, n, len(dacs))
		}
	}
}

// A leader at 0 still gives its group the mix: the tap carries it before this speaker's
// volume, at 0 as at 30. Its own DAC stays digital zero.
func TestLeaderAtZeroTapsTheMix(t *testing.T) {
	t.Parallel()

	for _, kind := range leaderKinds() {
		pair := newLeaderPair(kind, 0)
		dacs := pair.play(t, 20)
		requireSilentDAC(t, kind, dacs)

		if pair.silent.codec != nil && pair.silent.codec.last() != 0 {
			t.Fatalf("%v: codec gain %g, want 0", kind, pair.silent.codec.last())
		}
	}
}

// Muting glides the volume down over about ten blocks, and unmuting up again. The tap does
// not follow it: no dip, no step and no click in either direction, and the converter the
// tap switches to and from keeps its place. Once down, the DAC is digital zero.
func TestMuteRampLeavesTheTapAlone(t *testing.T) {
	t.Parallel()

	for _, kind := range leaderKinds() {
		pair := newLeaderPair(kind, 30)
		pair.play(t, 5)
		pair.silent.mixer.SetVolume(0)

		dacs := pair.play(t, 40)
		requireSilentDAC(t, kind, dacs[len(dacs)-10:])

		pair.silent.mixer.SetVolume(30)
		pair.play(t, 40)
	}
}

// With nothing taking the tap, a muted speaker does no work for it: no block of its own,
// no second converter, and the tap gets the DAC's silence as before.
func TestMutedTapRestsWithNobodyListening(t *testing.T) {
	t.Parallel()

	for _, kind := range leaderKinds() {
		rig := newLeaderRig(kind, 0, false)
		for n := range 10 {
			dac, tap, mix := rig.play(t, toneBlock(n))
			if !AllZero(dac) || !AllZero(tap) || !AllZero(mix) || rig.state.tapConvLive {
				t.Fatalf("%v block %d: a muted speaker nobody listens to fed its tap", kind, n)
			}
		}
	}
}

// An announcement on a muted leader leaves the tap as it is at volume 30: the source alone,
// not the chime and not silence.
func TestMutedLeaderAnnouncementKeepsTheTap(t *testing.T) {
	t.Parallel()

	for _, kind := range leaderKinds() {
		pair := newLeaderPair(kind, 0)
		pair.play(t, 1)

		for _, rig := range []*leaderRig{pair.loud, pair.silent} {
			// A clip the size of the queue is queued whole before the first block is mixed,
			// so no block of it comes late and both leaders mix it into the same blocks.
			rig.mixer.Announce(bytes.NewReader(pcm(blockFrames*announceQueueBlocks, 20000)), 1)

			queued := func() int {
				rig.mixer.mu.Lock()
				defer rig.mixer.mu.Unlock()

				return len(rig.mixer.ann)
			}
			deadline := time.Now().Add(5 * time.Second)

			for queued() < announceQueueBlocks {
				if time.Now().After(deadline) {
					t.Fatalf("%v: the clip never reached the mixer", kind)
				}

				time.Sleep(time.Millisecond)
			}
		}

		pair.play(t, announceQueueBlocks)
	}
}

// The hold gate silences the tap of a muted leader as at any other volume: the same fade
// out over the same block, silence while held, and the same fade in after.
func TestHoldGateSilencesTheMutedTap(t *testing.T) {
	t.Parallel()

	for _, kind := range leaderKinds() {
		pair := newLeaderPair(kind, 0)
		pair.play(t, 5)
		pair.loud.mixer.SetLive(FollowerBuffer)
		pair.silent.mixer.SetLive(FollowerBuffer)
		pair.play(t, 10)

		_, tap, mix := pair.silent.play(t, toneBlock(pair.played))
		if !AllZero(tap) || !AllZero(mix) {
			t.Fatalf("%v: the held source reached the tap", kind)
		}

		pair.loud.play(t, toneBlock(pair.played))
		pair.played++

		pair.loud.mixer.Unhold()
		pair.silent.mixer.Unhold()
		pair.play(t, 60)
	}
}
