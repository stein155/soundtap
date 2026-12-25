// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package main

import (
	"log/slog"
	"math/rand/v2"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stein155/soundtap/app/internal/audio"
	"github.com/stein155/soundtap/app/internal/speakerstate"
	"github.com/stein155/soundtap/app/internal/supervise"
)

// everySource is every source that can hold the bus.
//
//nolint:gochecknoglobals // a test table
var everySource = []string{
	sourceTuneIn, sourceUPnP, sourceAirPlay, sourceBluetooth, sourceSpotify, sourceAux,
	sourceMultiroom, sourceTV, sourceHDMI,
}

// published is what a test switch told the scripts, last first.
type published struct {
	mu      sync.Mutex
	sources []string
}

func (p *published) add(source string) {
	p.mu.Lock()
	p.sources = append(p.sources, source)
	p.mu.Unlock()
}

func (p *published) last() string {
	p.mu.Lock()
	defer p.mu.Unlock()

	if len(p.sources) == 0 {
		return ""
	}

	return p.sources[len(p.sources)-1]
}

func newTestSwitch(processes *supervise.Processes, busQuiet func(), pub *published) *sourceSwitch {
	return &sourceSwitch{
		mu: sync.Mutex{}, processes: processes, busQuiet: busQuiet, drop: nil, publish: pub.add, handedTo: "",
	}
}

// Every source, however it is left, is stopped by the switch: by a claim, and by a change
// only the speaker's state shows. The same change arriving twice stops it once.
func TestEverySourceGoesThroughTheSwitch(t *testing.T) {
	t.Parallel()

	for _, source := range everySource {
		next := sourceSpotify
		if source == sourceSpotify {
			next = sourceTuneIn
		}

		t.Run(source+" claimed away", func(t *testing.T) {
			t.Parallel()

			processes := supervise.NewProcesses()

			var stops atomic.Int32

			processes.Register(source, func() { stops.Add(1) }, nil)

			pub := &published{mu: sync.Mutex{}, sources: nil}
			testSwitch := newTestSwitch(processes, nil, pub)

			testSwitch.Handoff(source, next) // the claim
			testSwitch.Handoff(source, next) // the player loop, for the same change

			if stops.Load() != 1 {
				t.Fatalf("%s stopped %d times, want 1", source, stops.Load())
			}

			if pub.last() != next {
				t.Fatalf("published %q, want %q", pub.last(), next)
			}
		})

		t.Run(source+" left without a claim", func(t *testing.T) {
			t.Parallel()

			processes := supervise.NewProcesses()

			var stops atomic.Int32

			processes.Register(source, func() { stops.Add(1) }, nil)

			pub := &published{mu: sync.Mutex{}, sources: nil}
			testSwitch := newTestSwitch(processes, nil, pub)
			speaker := speakerstate.New()

			err := speaker.SetSource(t.Context(), source)
			if err != nil {
				t.Fatal(err)
			}

			go testSwitch.follow(t.Context(), speaker)

			waitFor(t, "the source published", func() bool { return pub.last() == source })

			err = speaker.SetSource(t.Context(), next)
			if err != nil {
				t.Fatal(err)
			}

			waitFor(t, source+" stopped", func() bool { return stops.Load() == 1 })
			waitFor(t, "the next source published", func() bool { return pub.last() == next })
		})
	}
}

// Rapid switches from claims and from the state run one handoff at a time, and the scripts
// end up reading the source the speaker has. Run with -race.
func TestRapidSwitchesRunOneAtATime(t *testing.T) {
	t.Parallel()

	processes := supervise.NewProcesses()

	var inside, overlaps atomic.Int32

	for _, source := range everySource {
		processes.Register(source, func() {
			if inside.Add(1) > 1 {
				overlaps.Add(1)
			}

			time.Sleep(time.Millisecond)
			inside.Add(-1)
		}, nil)
	}

	pub := &published{mu: sync.Mutex{}, sources: nil}
	testSwitch := newTestSwitch(processes, nil, pub)
	speaker := speakerstate.New()

	go testSwitch.follow(t.Context(), speaker)
	go testSwitch.follow(t.Context(), speaker) // the player loop, which hands off each change it sees too

	// Claims are serialized, as the web API's are.
	var claim sync.Mutex

	var wg sync.WaitGroup

	for range 8 {
		wg.Go(func() {
			for range 50 {
				next := everySource[rand.IntN(len(everySource))]

				claim.Lock()
				testSwitch.Handoff(speaker.StatusSnapshot().Source, next)

				err := speaker.SetSource(t.Context(), next)

				claim.Unlock()

				if err != nil {
					t.Error(err)

					return
				}
			}
		})
	}

	wg.Wait()

	if overlaps.Load() != 0 {
		t.Fatalf("%d stops ran next to another one", overlaps.Load())
	}

	final := speaker.StatusSnapshot().Source

	waitFor(t, "the final source published", func() bool { return pub.last() == final })
}

// busWriter stands in for a source's writer on the bus: it keeps writing for drain after
// it was told to stop, as a writer empties its pipe. It writes a block each time the bus is
// looked at while it writes, so a check can never see a quiet bus before it stopped, however
// late the runner schedules a goroutine.
type busWriter struct {
	bytes   atomic.Uint64
	writing atomic.Bool
}

func (w *busWriter) start(stop <-chan struct{}, drain time.Duration) {
	w.writing.Store(true)

	go func() {
		<-stop
		time.Sleep(drain)
		w.writing.Store(false)
	}()
}

func (w *busWriter) health() audio.Health {
	if w.writing.Load() {
		w.bytes.Add(audio.BlockBytes)
	}

	return audioHealthOf(w.bytes.Load(), 0)
}

// No source starts while the one before it still holds the bus: the handoff returns once
// the bus went quiet, and a second switch right behind it waits for the first.
func TestNoSourceStartsWhileTheBusIsHeld(t *testing.T) {
	t.Parallel()

	var writer busWriter

	stop := make(chan struct{})
	writer.start(stop, 150*time.Millisecond)

	processes := supervise.NewProcesses()
	processes.Register(sourceBluetooth, func() { close(stop) }, nil) // returns before the writer is done

	pub := &published{mu: sync.Mutex{}, sources: nil}
	quiet := func() { waitBusQuiet(writer.health, 40*time.Millisecond, 5*time.Second) }
	testSwitch := newTestSwitch(processes, quiet, pub)

	second := make(chan bool)

	go func() {
		time.Sleep(20 * time.Millisecond)
		testSwitch.Handoff(sourceSpotify, sourceAirPlay)

		second <- writer.writing.Load()
	}()

	testSwitch.Handoff(sourceBluetooth, sourceSpotify)

	if writer.writing.Load() {
		t.Fatal("Spotify may start while Bluetooth still writes the bus")
	}

	if <-second {
		t.Fatal("a second switch went through while Bluetooth still wrote the bus")
	}
}

// Leaving a source drops what it queued for the DAC before its daemon is even told to
// stop: queued, it played on for 2-3 s after a power-off or a radio preset (2026-12-11).
// Coming out of standby has nothing to drop.
func TestHandoffDropsTheOldSourceAtOnce(t *testing.T) {
	t.Parallel()

	var (
		mu    sync.Mutex
		steps []string
	)

	step := func(name string) {
		mu.Lock()

		steps = append(steps, name)
		mu.Unlock()
	}

	processes := supervise.NewProcesses()
	processes.Register(sourceSpotify, func() { step("stop") }, nil)

	pub := &published{mu: sync.Mutex{}, sources: nil}
	testSwitch := newTestSwitch(processes, func() { step("quiet") }, pub)
	testSwitch.publish = func(string) { step("publish") }
	testSwitch.drop = func(begin bool) { step(map[bool]string{true: "cut", false: "play"}[begin]) }

	testSwitch.Handoff(sourceStandby, sourceSpotify)

	if got := strings.Join(steps, " "); got != "publish" {
		t.Fatalf("leaving standby: %q, want only %q", got, "publish")
	}

	steps = nil

	testSwitch.Handoff(sourceSpotify, sourceTuneIn)
	// The cut comes first, so the DAC mute lands as early as it can. The bus plays nothing
	// from the cut until the old writer went quiet: what librespot writes after its pause
	// reached the DAC after the cut's mute had ended (ST20, 2026-12-12).
	if got := strings.Join(steps, " "); got != "cut publish stop quiet play" {
		t.Fatalf("handoff steps %q, want %q", got, "cut publish stop quiet play")
	}
}

func TestWriteSelectedSourceReplacesTheFileWhole(t *testing.T) {
	t.Parallel()

	path := filepath.Join(t.TempDir(), "selected-source")

	for _, source := range []string{sourceBluetooth, sourceSpotify} {
		err := writeSelectedSource(path, source)
		if err != nil {
			t.Fatal(err)
		}

		raw, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}

		if strings.TrimSpace(string(raw)) != source {
			t.Fatalf("read %q, want %q", raw, source)
		}
	}

	entries, _ := os.ReadDir(filepath.Dir(path))
	if len(entries) != 1 {
		t.Fatalf("left %d files behind", len(entries)-1)
	}
}

func TestWireSourceSwitch(t *testing.T) {
	t.Setenv("SOUNDTAP_FIRMWARE", "0")

	original := switcher
	defer func() { switcher = original }()

	synctest.Test(t, func(t *testing.T) {
		switcher = newTestSwitch(supervise.NewProcesses(), nil, nil)
		speaker := speakerstate.New()

		err := speaker.SetSource(t.Context(), sourceSpotify)
		if err != nil {
			t.Fatal(err)
		}

		var steps []string

		var tap audioTap

		tap.Queued = func() int { return 0 }
		tap.CutDAC = func() { steps = append(steps, "cut") }
		tap.Discard = func(on bool) { steps = append(steps, map[bool]string{true: "discard", false: "play"}[on]) }
		tap.NewSource = func() { steps = append(steps, "reset") }

		wireSourceSwitch(t.Context(), speaker, &tap, slog.New(slog.DiscardHandler))
		synctest.Wait()

		err = speaker.SetSource(t.Context(), sourceTuneIn)
		if err != nil {
			t.Fatal(err)
		}

		synctest.Wait()

		if got := strings.Join(steps, " "); got != "cut discard reset play reset" {
			t.Fatalf("switch steps = %q", got)
		}
	})
}
