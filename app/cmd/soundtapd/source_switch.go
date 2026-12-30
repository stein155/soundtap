// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package main

import (
	"context"
	"log/slog"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/stein155/soundtap/app/internal/audio"
	"github.com/stein155/soundtap/app/internal/speakerstate"
	"github.com/stein155/soundtap/app/internal/supervise"
)

// selectedSourceFile holds the selected source, one line. soundtapd's source switch is its
// only writer; scripts read it (bt.sh) instead of keeping markers of their own (ADR 0138).
const selectedSourceFile = "/run/soundtap/selected-source"

// selectedSourceMode lets the scripts that read the selected source, as other users, read it.
const selectedSourceMode = 0o644

// switchBusMax bounds how long a handoff waits for the bus to go quiet once the previous
// source's writer was stopped.
const switchBusMax = time.Second

// sourceSwitch is the one place a source change goes through (ADR 0138): it stops the
// previous source's writer, waits until nothing writes the bus, and only then lets the next
// source start. It is also the only writer of the selected source scripts read.
type sourceSwitch struct {
	mu        sync.Mutex
	processes *supervise.Processes
	busQuiet  func()              // waits, bounded, until nothing writes the bus; nil without a Mixer
	drop      func(begin bool)    // drops the old source's audio for the handoff; nil without a Mixer
	publish   func(source string) // tells the scripts the selected source; nil off the speaker
	handedTo  string              // the source the bus was last handed to
	current   func() string       // the speaker's source now (follow sets it); nil: unknown
}

// switcher is soundtapd's source switch, over the receivers' stop hooks.
//
//nolint:gochecknoglobals // process-wide state: one bus, one switch, as receivers
var switcher = &sourceSwitch{
	processes: receivers,
}

// Handoff hands the bus from previous to next and returns once next may write it. One
// handoff runs at a time, so a rapid second switch waits for the first to be over. The
// same change reaches it twice, from the claim and from the player loop or follow once
// the state changed; only the first stops anything, so the second cannot wait out the new
// source's own audio.
func (s *sourceSwitch) Handoff(previous, next string) {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.handoffLocked(previous, next)
}

// HandoffShown hands off a change read from the speaker's state, by follow or the player
// loop. One that waited behind another handoff while the state moved on is not handed off:
// the newer change has its own. Run late, the handoff of a power-off stopped the Spotify the
// user had started again half a second later, which then stayed paused (Woonkamer,
// 2026-12-29). It still stops what the state passed through and left, unless the speaker
// is back on it or a claim has handed it the bus: a Spotify that claimed before a power-off
// whose handoffs were skipped went on playing in standby.
func (s *sourceSwitch) HandoffShown(previous, next string) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.current == nil {
		s.handoffLocked(previous, next)

		return
	}

	now := s.current()
	if now == next {
		s.handoffLocked(previous, next)

		return
	}

	if previous != next && previous != now {
		s.processes.Preempt(previous, now)
	}

	if next != s.handedTo {
		s.processes.Preempt(next, now)
	}
}

func (s *sourceSwitch) handoffLocked(previous, next string) {
	if next == s.handedTo {
		return
	}

	s.handedTo = next
	// The previous source is over from here, and its cut comes before anything else: the DAC
	// mute over what already left the Mixer lands a codec write later. Then what it queued
	// for the DAC is dropped now, not after its daemon stopped: left in the jitter buffer it
	// played on through the stop and the wait below, 2-3 s of Spotify after a power-off or a
	// radio preset (2026-12-11). A flush fades to silence and keeps the McASP clocks running,
	// so the cut does not click. Until the handoff ends nothing off the bus plays: what the
	// stopping writer still puts on it (librespot, for half a second after its pause) is the
	// old stream's tail as well.
	if previous != next && s.drop != nil && !idleSource(previous) {
		s.drop(true)
		defer s.drop(false)
	}
	// A script woken by the preempt (bt.sh) reads it to see it must stop.
	if s.publish != nil {
		s.publish(next)
	}

	if previous == next {
		return
	}

	s.processes.Preempt(previous, next)

	if s.busQuiet != nil && !idleSource(previous) {
		s.busQuiet()
	}
}

// wire sets how the switch waits for the bus, drops the old source's audio and publishes the
// source. Call it before anything hands off.
func (s *sourceSwitch) wire(busQuiet func(), drop func(bool), publish func(string)) {
	s.mu.Lock()
	s.busQuiet, s.drop, s.publish = busQuiet, drop, publish
	s.mu.Unlock()
}

// follow hands off every source change the speaker's state shows, which covers the
// changes no claim announced (a preset, a key, a release to standby). At the start it only
// publishes the source as it is.
func (s *sourceSwitch) follow(ctx context.Context, speaker *speakerstate.Speaker) {
	last := speaker.StatusSnapshot().Source

	s.mu.Lock()
	s.handedTo = last
	s.current = func() string { return speaker.StatusSnapshot().Source }

	if s.publish != nil {
		s.publish(last)
	}
	s.mu.Unlock()

	for {
		changed := speaker.Changed()

		if now := speaker.StatusSnapshot().Source; now != last {
			s.HandoffShown(last, now)
			last = now
		}

		select {
		case <-ctx.Done():
			return
		case <-changed:
		}
	}
}

// writeSelectedSource replaces path with source, whole: a script never reads half of it.
func writeSelectedSource(path, source string) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), ".selected-source-")
	if err != nil {
		return err //nolint:wrapcheck // the caller logs it with the path
	}

	_, err = tmp.WriteString(source + "\n")
	if err == nil {
		err = tmp.Chmod(selectedSourceMode)
	}

	if cerr := tmp.Close(); err == nil {
		err = cerr
	}

	if err == nil {
		err = os.Rename(tmp.Name(), path)
	}

	if err != nil {
		_ = os.Remove(tmp.Name())
	}

	return err //nolint:wrapcheck // the caller logs it with the path
}

// msPerSecond turns the bus's bytes a second into its bytes a millisecond.
const msPerSecond = 1000

// wireSourceSwitch sets the switch up for this speaker and starts following its source.
// tap is the Mixer's, with a nil Health without one; the selected source is published on
// the speaker only, where bt.sh reads it, and every change wakes bt.sh.
func wireSourceSwitch(ctx context.Context, speaker *speakerstate.Speaker, tap *audioTap, log *slog.Logger) {
	var busQuiet func()
	if tap.Health != nil {
		busQuiet = func() { waitBusQuiet(tap.Health, spotifyDrainQuiet, switchBusMax) }
	}

	var publish func(string)
	if onFirmware() {
		publish = func(source string) {
			// bluealsa gives the phone's stream to one client: the ear lets go of it before
			// bt.sh starts bluealsa-aplay on it, and listens again only once another source
			// is published.
			if source == sourceBluetooth {
				btEar.Stop()
			} else {
				btEar.Open()
			}

			err := writeSelectedSource(selectedSourceFile, source)
			if err != nil {
				log.Warn("selected source", "path", selectedSourceFile, "err", err)
			}

			wakeBluetooth(btWakeFIFO)
		}
	}

	// At the switch: the DAC is muted over what already left the Mixer, the jitter buffer is
	// dropped and the bus is read unplayed. At the end: the bus plays again, and a block read
	// across that edge is dropped. One cut only: the Mixer plays nothing old after it, and a
	// second cut that came after the first one's unmute muted the new source as well.
	// Logged, so the cut can be timed from the log: the first line comes at the switch, the
	// second once the old writer went quiet; discarded_ms is what it wrote in between.
	var busAtCut uint64

	drop := func(begin bool) {
		dropped := time.Duration(tap.Queued()) * blockDuration

		if begin {
			tap.CutDAC()
			tap.Discard(true)
			tap.NewSource()

			if tap.Health != nil {
				busAtCut = tap.Health().BusBytes
			}

			log.Info("old source audio dropped", "dropped_ms", dropped.Milliseconds())

			return
		}

		var discardedMs uint64
		if tap.Health != nil {
			discardedMs = (tap.Health().BusBytes - busAtCut) * msPerSecond / audio.BytesPerSecond
		}

		tap.Discard(false)
		tap.NewSource()
		log.Info("old source audio dropped", "dropped_ms", dropped.Milliseconds(), "discarded_ms", discardedMs)
	}

	switcher.wire(busQuiet, drop, publish)
	goSafe("sourceSwitch", func() { switcher.follow(ctx, speaker) })
}
