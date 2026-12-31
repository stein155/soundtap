// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package main

import (
	"context"
	"math"
	"testing"
	"time"

	"github.com/stein155/soundtap/app/internal/audio"
)

// A muted amp opens after about 300 ms of sound the DAC kept up with, and an underrun in
// that window starts it again: the ST20 popped when the amp opened on the first block and
// the DAC ran dry right after.
func TestSinkSettleOpensOnlyOnASteadySink(t *testing.T) {
	t.Parallel()

	var settle sinkSettle
	if settle.step(100, 7) {
		t.Fatal("open on the first block")
	}

	if settle.step(100+unmuteSettleBlocks-1, 7) {
		t.Fatal("open before the window is over")
	}

	if settle.step(100+unmuteSettleBlocks-1, 8) {
		t.Fatal("open across an underrun")
	}

	if settle.step(100+2*unmuteSettleBlocks-2, 8) {
		t.Fatal("the window did not start again at the underrun")
	}

	if !settle.step(100+2*unmuteSettleBlocks-1, 8) {
		t.Fatal("still shut after a whole steady window")
	}
}

type standbyFake struct{ standby, entered bool }

func (f *standbyFake) IsStandby() bool { return f.standby }
func (f *standbyFake) EnterStandby(context.Context) error {
	f.entered, f.standby = true, true

	return nil
}

// An install puts a playing speaker in standby first, so the music fades out before the
// install's work can starve the DAC; a speaker already in standby is left alone.
func TestAnInstallQuietsAPlayingSpeaker(t *testing.T) {
	t.Parallel()

	playing := &standbyFake{standby: false, entered: false}
	quietForInstall(playing)

	if !playing.entered {
		t.Fatal("a playing speaker was not put in standby")
	}

	idle := &standbyFake{standby: true, entered: false}
	start := time.Now()

	quietForInstall(idle)

	if idle.entered || time.Since(start) > time.Second {
		t.Fatal("a speaker in standby was touched or waited for")
	}
}

// Where SoundTap applies the volume, a clip takes its own volume's gain, as before.
func TestAnnounceGainWhereSoundTapOwnsTheVolume(t *testing.T) {
	t.Parallel()

	if got, want := announceGain(5, 30, false), audio.VolumeGain(5); got != want {
		t.Fatalf("gain %v, want %v", got, want)
	}
}

// On the soundbar the processor applies the volume after the bus: a chime at the listening
// volume plays at unity, as loud as the music. It got the volume's gain on top, 0.027 at 5,
// and the chime could not be heard.
func TestAnnounceGainAtTheListeningVolumeWhereTheVolumeIsAppliedPastTheBus(t *testing.T) {
	t.Parallel()

	if got := announceGain(5, 5, true); got != 1 {
		t.Fatalf("gain %v, want 1", got)
	}
}

// A clip asked below the listening volume takes the step down to it, so that after the
// processor's volume it is as loud as asked.
func TestAnnounceGainBelowTheListeningVolumeWhereTheVolumeIsAppliedPastTheBus(t *testing.T) {
	t.Parallel()

	got := announceGain(5, 30, true)
	if heard, want := got*audio.VolumeGain(30), audio.VolumeGain(5); math.Abs(heard-want) > 1e-12 {
		t.Fatalf("heard at %v, want %v", heard, want)
	}
}

// A clip asked above the listening volume (the alarm's tone, the web floor) stays at unity:
// the mixer cannot raise it past the processor's volume, and a clip is never louder than asked.
func TestAnnounceGainAboveTheListeningVolumeWhereTheVolumeIsAppliedPastTheBus(t *testing.T) {
	t.Parallel()

	if got := announceGain(70, 10, true); got != 1 {
		t.Fatalf("gain %v, want 1", got)
	}
}

// A muted or silent output gives no division by zero: unity, which the output silences.
func TestAnnounceGainAtASilentOutputWhereTheVolumeIsAppliedPastTheBus(t *testing.T) {
	t.Parallel()

	if got := announceGain(10, 0, true); got != 1 {
		t.Fatalf("gain %v, want 1", got)
	}
}
