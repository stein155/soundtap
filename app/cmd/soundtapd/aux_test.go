// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package main

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/stein155/soundtap/app/internal/audio"
	"github.com/stein155/soundtap/app/internal/speakerstate"
	"github.com/stein155/soundtap/app/internal/supervise"
)

// AUX under the mainline kernel is a capture into the bus while AUX is selected, and
// nothing once it is not.
func TestAuxCaptureFollowsTheSource(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()

	bus, pidFile := filepath.Join(dir, "bus"), filepath.Join(dir, "pid")

	err := os.WriteFile(bus, nil, 0o600)
	if err != nil {
		t.Fatal(err)
	}

	capture := func(ctx context.Context) *exec.Cmd {
		return exec.CommandContext(ctx, "sh", "-c", `echo $$ > "$0"; while :; do printf x; sleep 0.02; done`, pidFile)
	}

	size := func() int64 {
		fi, _ := os.Stat(bus)

		return fi.Size()
	}
	// A pause can only hide a capture here, never invent one: the checks that something
	// happened wait for it instead, so a busy machine does not fail them.
	grows := func() bool {
		before := size()

		time.Sleep(200 * time.Millisecond)

		return size() > before
	}

	speaker := speakerstate.New()

	ctx := t.Context()

	go runAuxCapture(ctx, speaker, bus, capture, supervise.NewProcesses(), slog.New(slog.DiscardHandler))

	if grows() {
		t.Fatal("captured before AUX was selected")
	}

	err = speaker.SetSource(ctx, sourceAux)
	if err != nil {
		t.Fatal(err)
	}
	// The pid is written before the first byte, so a non-empty bus means it is there.
	waitFor(t, "a capture into the bus", func() bool { return size() > 0 })

	pidText, err := os.ReadFile(pidFile)
	if err != nil {
		t.Fatal(err)
	}

	pid, err := strconv.Atoi(strings.TrimSpace(string(pidText)))
	if err != nil {
		t.Fatal(err)
	}

	err = speaker.SetSource(ctx, sourceBluetooth)
	if err != nil {
		t.Fatal(err)
	}
	// Gone, not just killed: once reaped it cannot write another byte.
	waitFor(t, "the capture to end", func() bool { return errors.Is(syscall.Kill(pid, 0), syscall.ESRCH) })

	if grows() {
		t.Fatal("the capture kept writing after AUX was left")
	}
}

// Another source's claim ends the capture before it returns, ahead of the state change:
// left to runAuxCapture, the capture wrote the bus next to the new source until it woke.
func TestAuxCaptureYieldsTheBusBeforeTheStateChanges(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	bus, pidFile := filepath.Join(dir, "bus"), filepath.Join(dir, "pid")

	err := os.WriteFile(bus, nil, 0o600)
	if err != nil {
		t.Fatal(err)
	}

	// The capture starts only when the test lets it: a preempt that comes while it starts
	// must wait for it and end it.
	entered, release := make(chan struct{}), make(chan struct{})
	capture := func(ctx context.Context) *exec.Cmd {
		close(entered)
		<-release

		return exec.CommandContext(ctx, "sh", "-c", `echo $$ > "$0"; exec sleep 30`, pidFile)
	}

	speaker := speakerstate.New()
	processes := supervise.NewProcesses()
	ctx := t.Context()

	err = speaker.SetSource(ctx, sourceAux)
	if err != nil {
		t.Fatal(err)
	}

	go runAuxCapture(ctx, speaker, bus, capture, processes, slog.New(slog.DiscardHandler))

	<-entered

	preempted := make(chan struct{})

	go func() {
		processes.Preempt(sourceAux, sourceSpotify)
		close(preempted)
	}()

	select {
	case <-preempted:
		t.Fatal("the preempt returned while the capture was starting")
	case <-time.After(50 * time.Millisecond):
	}

	close(release)
	<-preempted

	raw, _ := os.ReadFile(pidFile)

	pid, _ := strconv.Atoi(strings.TrimSpace(string(raw)))
	if pid > 0 && !errors.Is(syscall.Kill(pid, 0), syscall.ESRCH) {
		t.Fatal("the capture still runs after the preempt returned")
	}
}

// A capture runAuxCapture would start after a yield it had not yet seen is not started:
// the source change that yielded took the amp after AUX's state was read.
func TestAuxHoldRefusesAStartAfterAnUnseenYield(t *testing.T) {
	t.Parallel()

	var hold auxHold

	gen := hold.generation()
	hold.yield()

	stop, done := hold.start(gen, func() (context.CancelFunc, <-chan struct{}) {
		t.Fatal("started a capture after the yield")

		return nil, nil
	})
	if stop != nil || done != nil {
		t.Fatal("start after an unseen yield returned a capture")
	}

	stop, _ = hold.start(hold.generation(), func() (context.CancelFunc, <-chan struct{}) {
		return func() {}, make(chan struct{})
	})
	if stop == nil {
		t.Fatal("start after a seen yield refused")
	}
}

// AUX plays live on its own short buffer, a follower on the track-change buffer, the
// rest prebuffered.
func TestLiveBufferPerSource(t *testing.T) {
	t.Parallel()

	for source, want := range map[string]time.Duration{
		sourceAux:       auxLiveBuffer,
		sourceMultiroom: audio.FollowerBuffer,
		"TUNEIN":        0,
		sourceStandby:   0,
	} {
		if got := liveBuffer(source); got != want {
			t.Errorf("liveBuffer(%q) = %v, want %v", source, got, want)
		}
	}
}

// AUX's worst case from the line input to the DAC stays where it was put, and the
// other sources keep the deep sink they were proven on.
func TestAuxBudget(t *testing.T) {
	t.Parallel()

	if got := auxBudget(); got > 195*time.Millisecond {
		t.Errorf("AUX budget %v, want at most 195ms", got)
	}

	if defaultSinkTiming() != (sinkTiming{320_000, 80_000, 8192}) {
		t.Errorf("default sink timing changed: %+v", defaultSinkTiming())
	}
}

// The ALSA sink reopens on the AUX timing while AUX plays and back afterwards, closing
// the old aplay and flushing each time.
func TestTimedSinkFollowsAux(t *testing.T) {
	t.Parallel()

	var (
		opened   []sinkTiming
		auxOwned atomic.Bool
	)

	closes, flushes := 0, 0
	sink := &timedSink{
		log: quietLog(), mu: sync.Mutex{}, timing: defaultSinkTiming(), w: io.Discard, closed: false, buf: nil,
		close: func() error {
			closes++

			return nil
		},
		flush:    func() { flushes++ },
		auxOwned: &auxOwned,
		open: func(st sinkTiming) (io.Writer, func() error, error) {
			opened = append(opened, st)

			return io.Discard, func() error {
				closes++

				return nil
			}, nil
		},
	}
	write := func() {
		t.Helper()

		_, err := sink.Write(make([]byte, 8))
		if err != nil {
			t.Fatal(err)
		}
	}
	write()
	auxOwned.Store(true)
	write()
	write()
	auxOwned.Store(false)
	write()

	if len(opened) != 2 || opened[0] != auxSinkTiming() || opened[1] != defaultSinkTiming() ||
		closes != 2 || flushes != 2 {
		t.Fatalf("opened %+v, closes %d, flushes %d", opened, closes, flushes)
	}

	err := sink.Close()
	if err != nil || closes != 3 {
		t.Fatalf("close: %v, closes %d", err, closes)
	}
}
