// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package main

import (
	"log/slog"
	"math/rand/v2"
	"net/http"
	"net/http/httptest"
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
	"github.com/stein155/soundtap/app/internal/spotify"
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
		current: nil,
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

// A power-off and Spotify started again half a second later: one loop hands the bus to
// standby and back, and the other loop's handoff of the power-off, which waited behind
// them, comes last. It must not stop the new Spotify: it paused librespot and marked the new
// load as left, so its start was refused and the speaker stayed paused (Woonkamer,
// 2026-12-29). A power-off while Spotify still loads still leaves it.
func TestALateHandoffLeavesTheSourceStartedAgain(t *testing.T) {
	t.Parallel()

	processes := supervise.NewProcesses()
	presets := newPresetLoad(nil)

	var yields atomic.Int32

	processes.Register(sourceSpotify, func() { t.Error("librespot stopped; it yields") }, nil)
	processes.SetYield(sourceSpotify, func() bool {
		presets.leave() // as wireSpotify's yield

		yields.Add(1)

		return true
	})

	pub := &published{mu: sync.Mutex{}, sources: nil}
	testSwitch := newTestSwitch(processes, nil, pub)
	speaker := speakerstate.New()
	testSwitch.current = func() string { return speaker.StatusSnapshot().Source }

	must(t, speaker.SetSource(t.Context(), sourceSpotify))
	testSwitch.HandoffShown(sourceStandby, sourceSpotify)

	// The power-off, handed off by one loop.
	must(t, speaker.EnterStandby(t.Context()))
	testSwitch.HandoffShown(sourceSpotify, sourceStandby)

	// Spotify again: a new load, and that loop hands the bus back.
	presets.start()
	must(t, speaker.SetSource(t.Context(), sourceSpotify))
	testSwitch.HandoffShown(sourceStandby, sourceSpotify)

	// The other loop's handoff of the power-off.
	testSwitch.HandoffShown(sourceSpotify, sourceStandby)

	if yields.Load() != 1 {
		t.Fatalf("Spotify yielded %d times, want once for the power-off", yields.Load())
	}

	if pub.last() != sourceSpotify {
		t.Fatalf("published %q, want %q", pub.last(), sourceSpotify)
	}

	if !claimed(presets) {
		t.Fatal("the new load's start was refused")
	}

	// A power-off while it loads leaves it: its late start is refused.
	presets.start()
	must(t, speaker.EnterStandby(t.Context()))
	testSwitch.HandoffShown(sourceSpotify, sourceStandby)

	if claimed(presets) {
		t.Fatal("a load left for standby took the amp")
	}

	// A Spotify preset, a radio preset and a power-off in quick succession: the late
	// handoff to the radio still stops Spotify, so its load is left.
	presets.start()
	must(t, speaker.SetSource(t.Context(), sourceSpotify))
	testSwitch.HandoffShown(sourceStandby, sourceSpotify)
	must(t, speaker.SetSource(t.Context(), sourceTuneIn))
	must(t, speaker.EnterStandby(t.Context()))
	testSwitch.HandoffShown(sourceSpotify, sourceTuneIn)
	testSwitch.HandoffShown(sourceTuneIn, sourceStandby)

	if pub.last() != sourceStandby {
		t.Fatalf("published %q, want %q", pub.last(), sourceStandby)
	}

	if claimed(presets) {
		t.Fatal("a Spotify preset left for the radio took the amp")
	}
}

// Spotify that librespot already started is stopped by a power-off whose handoffs were
// skipped: the handoff to Spotify ran only once the state was back on standby, so the bus
// stayed with standby and the power-off's handoff had nothing to do. Nothing paused
// librespot, which played on in standby. A claim that has the bus is left alone.
func TestSpotifyPassedOverIsStillStopped(t *testing.T) {
	t.Parallel()

	processes := supervise.NewProcesses()

	var yields atomic.Int32

	processes.Register(sourceSpotify, func() { t.Error("librespot stopped; it yields") }, nil)
	processes.SetYield(sourceSpotify, func() bool {
		yields.Add(1)

		return true
	})

	pub := &published{mu: sync.Mutex{}, sources: nil}
	testSwitch := newTestSwitch(processes, nil, pub)
	speaker := speakerstate.New()
	testSwitch.current = func() string { return speaker.StatusSnapshot().Source }
	testSwitch.handedTo = sourceStandby

	must(t, speaker.SetSource(t.Context(), sourceSpotify)) // librespot's claim, taken
	must(t, speaker.EnterStandby(t.Context()))
	testSwitch.HandoffShown(sourceStandby, sourceSpotify) // late: skipped
	testSwitch.HandoffShown(sourceSpotify, sourceStandby)

	if yields.Load() != 1 {
		t.Fatalf("Spotify yielded %d times, want once", yields.Load())
	}

	if pub.last() != "" {
		t.Fatalf("published %q, want nothing: the bus stayed with standby", pub.last())
	}

	// A claim hands Spotify the bus before it sets the state: a late handoff to Spotify
	// read from an older state does not stop it.
	testSwitch.Handoff(sourceStandby, sourceSpotify)
	testSwitch.HandoffShown(sourceStandby, sourceSpotify)

	if yields.Load() != 1 {
		t.Fatalf("a claimed Spotify yielded to a late handoff: %d yields", yields.Load())
	}
}

// A Spotify preset the user turned the speaker off on while it loaded never takes the
// speaker back, however the power-off and its handoffs fall around the preset's load and
// librespot's start. On Woonkamer (2026-12-29) a power-off a few ms before librespot's
// start let the preset play again: the claim came before any loop had run Spotify's yield.
func TestAPresetLeftForStandbyNeverComesBack(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name string
		run  func(t *testing.T, testSwitch *sourceSwitch, spk *speakerstate.Speaker, presets *presetLoad)
	}{
		{"power-off right before librespot's start, before any loop handed it off", func(
			t *testing.T, testSwitch *sourceSwitch, spk *speakerstate.Speaker, presets *presetLoad,
		) {
			t.Helper()

			must(t, spk.SetSource(t.Context(), sourceSpotify))
			presets.start()
			testSwitch.HandoffShown(sourceStandby, sourceSpotify)
			must(t, spk.EnterStandby(t.Context()))
		}},
		{"the handoff to Spotify runs only after the power-off", func(
			t *testing.T, testSwitch *sourceSwitch, spk *speakerstate.Speaker, presets *presetLoad,
		) {
			t.Helper()

			must(t, spk.SetSource(t.Context(), sourceSpotify))
			presets.start()
			must(t, spk.EnterStandby(t.Context()))
			testSwitch.HandoffShown(sourceStandby, sourceSpotify)
			testSwitch.HandoffShown(sourceSpotify, sourceStandby)
		}},
		{"power-off before the load is sent", func(
			t *testing.T, testSwitch *sourceSwitch, spk *speakerstate.Speaker, presets *presetLoad,
		) {
			t.Helper()

			must(t, spk.SetSource(t.Context(), sourceSpotify))
			testSwitch.HandoffShown(sourceStandby, sourceSpotify)
			must(t, spk.EnterStandby(t.Context()))
			testSwitch.HandoffShown(sourceSpotify, sourceStandby)
			presets.start()
		}},
		{"no loop sees the change at all", func(
			t *testing.T, _ *sourceSwitch, spk *speakerstate.Speaker, presets *presetLoad,
		) {
			t.Helper()

			must(t, spk.SetSource(t.Context(), sourceSpotify))
			presets.start()
			must(t, spk.EnterStandby(t.Context()))
		}},
	}

	for _, leaving := range cases {
		t.Run(leaving.name, func(t *testing.T) {
			t.Parallel()

			var pauses atomic.Int32

			ctl := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/pause" {
					pauses.Add(1)
				}

				_, _ = w.Write([]byte(`{"status":"ok"}`))
			}))
			t.Cleanup(ctl.Close)

			spot := &spotify.Client{Ctl: ctl.URL, HTTP: ctl.Client()}
			presets := newPresetLoad(nil)
			processes := supervise.NewProcesses()
			processes.Register(sourceSpotify, func() { t.Error("librespot stopped; it yields") }, nil)
			processes.SetYield(sourceSpotify, func() bool {
				presets.leave() // as wireSpotify's yield

				return true
			})

			pub := &published{mu: sync.Mutex{}, sources: nil}
			testSwitch := newTestSwitch(processes, nil, pub)
			spk := speakerstate.New()
			testSwitch.current = func() string { return spk.StatusSnapshot().Source }
			testSwitch.handedTo = sourceStandby

			leaving.run(t, testSwitch, spk, presets)

			claim := spotifyClaim(t.Context(), spk, spot, presets, slog.New(slog.DiscardHandler))
			if claim(sourceSpotify, "") {
				t.Fatal("librespot's start of the preset left for standby took the speaker")
			}

			waitFor(t, "librespot paused", func() bool { return pauses.Load() > 0 })

			if spk.StatusSnapshot().Source != sourceStandby {
				t.Fatalf("speaker on %s, want standby", spk.StatusSnapshot().Source)
			}
		})
	}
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

// TestASpotifyStartTakesOnlyWhatTheSpeakerStillHas follows web's /api/source: spotifyClaim
// decides on librespot's start, and web applies a taken claim (SetSource) only after its
// handoff, which waits behind any handoff already running. On Zolder (2026-12-29) a preset's
// start was decided while Spotify was still selected, the speaker was turned off 29 ms later,
// and the claim's SetSource woke it 400 ms after that, once the power-off's handoff had run.
func TestASpotifyStartTakesOnlyWhatTheSpeakerStillHas(t *testing.T) {
	t.Parallel()

	type step func(t *testing.T, spk *speakerstate.Speaker, presets *presetLoad, claim func(string, string) bool)

	onSpotify := func(t *testing.T, spk *speakerstate.Speaker, _ *presetLoad, _ func(string, string) bool) {
		t.Helper()
		must(t, spk.SetSource(t.Context(), sourceSpotify))
	}
	loading := func(t *testing.T, spk *speakerstate.Speaker, presets *presetLoad, claim func(string, string) bool) {
		t.Helper()
		onSpotify(t, spk, presets, claim)
		presets.start()
	}
	powerOff := func(t *testing.T, spk *speakerstate.Speaker, _ *presetLoad, _ func(string, string) bool) {
		t.Helper()
		must(t, spk.EnterStandby(t.Context()))
	}

	cases := []struct {
		name            string
		before, between step
		takes           bool // whether web is told to apply the start
		want            string
	}{
		{"power-off from the app while the preset loads", loading, powerOff, false, sourceStandby},
		{"power-off from the key while the preset loads", loading, func(
			t *testing.T, spk *speakerstate.Speaker, _ *presetLoad, _ func(string, string) bool,
		) {
			t.Helper()
			must(t, spk.Key(t.Context(), "POWER"))
		}, false, sourceStandby},
		{"a radio preset while the preset loads", loading, func(
			t *testing.T, spk *speakerstate.Speaker, _ *presetLoad, _ func(string, string) bool,
		) {
			t.Helper()
			must(t, spk.Select(t.Context(), sourceTuneIn, "stationurl", "http://radio.invalid/s", "Radio", "", ""))
		}, false, sourceTuneIn},
		{"AirPlay takes over while the phone resumes Spotify", onSpotify, func(
			t *testing.T, spk *speakerstate.Speaker, _ *presetLoad, _ func(string, string) bool,
		) {
			t.Helper()
			must(t, spk.SetSource(t.Context(), sourceAirPlay))
		}, false, sourceAirPlay},
		{"power-off while the phone resumes Spotify", onSpotify, powerOff, false, sourceStandby},
		{"the phone resumes Spotify on a group leader", onSpotify, nil, false, sourceSpotify},
		{"a phone takes a follower over", func(
			t *testing.T, spk *speakerstate.Speaker, _ *presetLoad, _ func(string, string) bool,
		) {
			t.Helper()
			must(t, spk.SetSource(t.Context(), sourceMultiroom))
		}, nil, true, sourceSpotify},
		{"a phone starts Spotify seconds after the power-off", func(
			t *testing.T, spk *speakerstate.Speaker, presets *presetLoad, claim func(string, string) bool,
		) {
			t.Helper()
			loading(t, spk, presets, claim)
			claim(sourceSpotify, "") // the preset's own start, decided before the power-off
			powerOff(t, spk, presets, claim)
		}, nil, true, sourceSpotify},
		{"a phone starts the same again after the left preset was refused", func(
			t *testing.T, spk *speakerstate.Speaker, presets *presetLoad, claim func(string, string) bool,
		) {
			t.Helper()
			loading(t, spk, presets, claim)
			powerOff(t, spk, presets, claim)
			presets.leave() // the power-off's yield

			if claim(sourceSpotify, "") {
				t.Fatal("the left preset's late start was taken")
			}
		}, nil, true, sourceSpotify},
	}

	for _, order := range cases {
		t.Run(order.name, func(t *testing.T) {
			t.Parallel()

			ctl := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				_, _ = w.Write([]byte(`{"status":"ok"}`))
			}))
			t.Cleanup(ctl.Close)

			var logged strings.Builder

			spk := speakerstate.New()
			presets := newPresetLoad(nil)
			spot := &spotify.Client{Ctl: ctl.URL, HTTP: ctl.Client()}
			claim := spotifyClaim(t.Context(), spk, spot, presets, slog.New(slog.NewTextHandler(&logged, nil)))

			order.before(t, spk, presets, claim)
			logged.Reset()

			taken := claim(sourceSpotify, "")
			if taken != order.takes || strings.Contains(logged.String(), "pausing") {
				t.Fatalf("start taken %v, want %v; log: %s", taken, order.takes, logged.String())
			}

			if order.between != nil {
				order.between(t, spk, presets, claim)
			}

			if taken { // as web's claim, once the handoff it queued behind has run
				must(t, spk.SetSource(t.Context(), sourceSpotify))
			}

			if got := spk.StatusSnapshot().Source; got != order.want {
				t.Fatalf("speaker on %s, want %s", got, order.want)
			}
		})
	}
}

// TestAStartedPhoneTakesWhatPlays follows a phone's claims through web's /api/source filter:
// a phone that is started (BluetoothPlayed, its AVRCP status turning to playing) takes
// AirPlay, Spotify, the radio, AUX and a group's follower once its stream carries sound (the
// ear's BluetoothHeard, and its claim again), as Spotify does, its play before or after its
// stream. A started phone that streams only silence (Spotify's remote control, Werkkamer
// 2026-12-30), its stream alone (a notification sound) and a pairing take nothing that plays.
func TestAStartedPhoneTakesWhatPlays(t *testing.T) {
	t.Parallel()

	orders := []struct {
		name  string
		claim func(spk *speakerstate.Speaker, claim func(string, string) bool) bool
		takes bool
	}{
		{"the play, the stream, then sound", func(spk *speakerstate.Speaker, claim func(string, string) bool) bool {
			spk.BluetoothPlayed()

			return !claim(sourceBluetooth, "") && spk.BluetoothHeard() && claim(sourceBluetooth, "")
		}, true},
		{"the stream, the play, then sound", func(spk *speakerstate.Speaker, claim func(string, string) bool) bool {
			// bluetoothAgent's PhoneStarted listens when its stream runs, and the ear claims
			// again (bt-source.sh on) once it heard sound.
			return !claim(sourceBluetooth, "") && spk.BluetoothPlayed() && spk.BluetoothHeard() &&
				claim(sourceBluetooth, "")
		}, true},
		{"a started phone that streams silence", func(spk *speakerstate.Speaker, claim func(string, string) bool) bool {
			spk.BluetoothPlayed()

			return claim(sourceBluetooth, "")
		}, false},
		{"a stream without a play", func(_ *speakerstate.Speaker, claim func(string, string) bool) bool {
			return claim(sourceBluetooth, "")
		}, false},
		{"a pairing while the phone plays", func(spk *speakerstate.Speaker, claim func(string, string) bool) bool {
			spk.BluetoothPlayed()

			return claim(sourceBluetooth, "paired")
		}, false},
	}

	for _, playing := range []string{sourceAirPlay, sourceSpotify, sourceTuneIn, sourceAux, sourceMultiroom} {
		for _, order := range orders {
			t.Run(playing+"/"+order.name, func(t *testing.T) {
				t.Parallel()

				spk := speakerstate.New()
				if playing == sourceTuneIn {
					must(t, spk.Select(t.Context(), sourceTuneIn, "stationurl", "http://radio.invalid/s", "Radio", "",
						""))
					spk.ConfirmPlaying(spk.BeginBuffering(sourceTuneIn))
				} else {
					must(t, spk.SetSource(t.Context(), playing))
				}

				log := slog.New(slog.DiscardHandler)
				claim := spotifyClaim(t.Context(), spk, &spotify.Client{}, newPresetLoad(nil), log)

				taken := order.claim(spk, claim)
				if taken != order.takes {
					t.Fatalf("taken %v, want %v", taken, order.takes)
				}

				want := playing

				if taken { // as web's claim
					must(t, spk.SetSource(t.Context(), sourceBluetooth))

					want = sourceBluetooth
				}

				if got := spk.StatusSnapshot(); got.Source != want || got.PlayStatus != "PLAY_STATE" {
					t.Fatalf("speaker on %s %s, want %s playing", got.Source, got.PlayStatus, want)
				}
			})
		}
	}
}
