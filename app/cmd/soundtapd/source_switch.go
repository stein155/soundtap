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
	flush     func()              // drops the audio queued for the DAC; nil without a Mixer
	publish   func(source string) // tells the scripts the selected source; nil off the speaker
	handedTo  string              // the source the bus was last handed to
}

// switcher is soundtapd's source switch, over the receivers' stop hooks.
//
//nolint:gochecknoglobals // process-wide state: one bus, one switch, as receivers
var switcher = &sourceSwitch{
	mu: sync.Mutex{}, processes: receivers, busQuiet: nil, flush: nil, publish: nil, handedTo: "",
}

// Handoff hands the bus from previous to next and returns once next may write it. One
// handoff runs at a time, so a rapid second switch waits for the first to be over. The
// same change reaches it twice, from the claim and from the player loop or follow once
// the state changed; only the first stops anything, so the second cannot wait out the new
// source's own audio.
func (s *sourceSwitch) Handoff(previous, next string) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if next == s.handedTo {
		return
	}

	s.handedTo = next
	// First: a script woken by the preempt (bt.sh) reads it to see it must stop.
	if s.publish != nil {
		s.publish(next)
	}

	if previous == next {
		return
	}
	// The previous source is over from here: drop what it has queued for the DAC now, not
	// after its daemon stopped. Left in the jitter buffer it played on through the stop and
	// the wait below, 2-3 s of Spotify after a power-off or a radio preset (2026-12-11).
	// A flush fades to silence and keeps the McASP clocks running, so the cut does not click.
	s.flushQueued(previous)
	s.processes.Preempt(previous, next)

	if s.busQuiet != nil && !idleSource(previous) {
		s.busQuiet()
	}
	// What the stopping writer still put on the bus is the old stream's tail as well.
	s.flushQueued(previous)
}

// flushQueued drops the queued audio of a previous source that played.
func (s *sourceSwitch) flushQueued(previous string) {
	if s.flush != nil && !idleSource(previous) {
		s.flush()
	}
}

// wire sets how the switch waits for the bus, drops queued audio and publishes the source. Call it before
// anything hands off.
func (s *sourceSwitch) wire(busQuiet, flush func(), publish func(string)) {
	s.mu.Lock()
	s.busQuiet, s.flush, s.publish = busQuiet, flush, publish
	s.mu.Unlock()
}

// follow hands off every source change the speaker's state shows, which covers the
// changes no claim announced (a preset, a key, a release to standby). At the start it only
// publishes the source as it is.
func (s *sourceSwitch) follow(ctx context.Context, speaker *speakerstate.Speaker) {
	last := speaker.StatusSnapshot().Source

	s.mu.Lock()
	s.handedTo = last

	if s.publish != nil {
		s.publish(last)
	}
	s.mu.Unlock()

	for {
		changed := speaker.Changed()

		if now := speaker.StatusSnapshot().Source; now != last {
			s.Handoff(last, now)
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
			err := writeSelectedSource(selectedSourceFile, source)
			if err != nil {
				log.Warn("selected source", "path", selectedSourceFile, "err", err)
			}

			wakeBluetooth(btWakeFIFO)
		}
	}

	// Logged, so the cut can be timed from the log: the first line comes at the switch, the
	// second once the old writer went quiet.
	flush := func() {
		dropped := time.Duration(tap.Queued()) * blockDuration
		tap.CutDAC()
		tap.NewSource()
		log.Info("old source audio dropped", "dropped_ms", dropped.Milliseconds())
	}

	switcher.wire(busQuiet, flush, publish)
	goSafe("sourceSwitch", func() { switcher.follow(ctx, speaker) })
}
