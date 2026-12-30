// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package btout

import (
	"context"
	"errors"
	"os"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/godbus/dbus/v5"

	"github.com/stein155/soundtap/app/internal/sysbus"
)

// phonePCMProps is a phone's PCM as bluealsa 4.3 lists it while the phone streams.
func phonePCMProps(running bool) props {
	return props{
		"Transport": dbus.MakeVariant("A2DP-sink"),
		"Mode":      dbus.MakeVariant("source"),
		"Running":   dbus.MakeVariant(running),
		"Format":    dbus.MakeVariant(uint16(formatS16LE)),
		"Channels":  dbus.MakeVariant(byte(2)),
		"Sampling":  dbus.MakeVariant(uint32(sbcRate)),
	}
}

// hearing serves a phone's PCM and returns a Stack whose open hands HearPhone the read end of
// a pipe, and the write end, bluealsa's, for the test to feed.
func hearing(t *testing.T, running bool) (*Stack, *os.File) {
	t.Helper()

	stub := dialable()
	stub.pcm = phonePCMProps(running)
	stack, _ := serve(t, stub)

	read, write, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}

	control, controlEnd, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { _ = write.Close(); _ = controlEnd.Close() })

	stack.open = func(context.Context, *sysbus.Conn, dbus.ObjectPath) (*os.File, *os.File, error) {
		return read, control, nil
	}

	return stack, write
}

// tone is d of stereo samples at level, at the phone's rate.
func tone(level int16, d time.Duration) []byte {
	b := make([]byte, int(time.Duration(sbcRate)*d/time.Second)*frameBytes)
	for i := 0; i < len(b); i += sampleBytes {
		b[i], b[i+1] = byte(level), byte(level>>8)
	}

	return b
}

type heard struct {
	sound bool
	err   error
}

func hear(stack *Stack, want func() bool) <-chan heard {
	got := make(chan heard, 1)

	go func() {
		sound, err := stack.HearPhone(context.Background(), want)
		got <- heard{sound, err}
	}()

	return got
}

// A phone that streams digital silence, or dither around it, carries no sound however long it
// lasts; a quiet start that passes SoundLevel does, at once.
func TestHearPhoneHearsSoundNotSilence(t *testing.T) {
	t.Parallel()

	stack, write := hearing(t, true)
	got := hear(stack, func() bool { return true })

	for _, quiet := range [][]byte{tone(0, time.Second), tone(2, time.Second), tone(-SoundLevel, time.Second)} {
		_, err := write.Write(quiet)
		if err != nil {
			t.Fatal(err)
		}
	}

	select {
	case h := <-got:
		t.Fatalf("silence was heard: %+v", h)
	case <-time.After(200 * time.Millisecond):
	}

	_, err := write.Write(tone(SoundLevel+1, 2*soundFor))
	if err != nil {
		t.Fatal(err)
	}

	select {
	case h := <-got:
		if !h.sound || h.err != nil {
			t.Fatalf("a quiet start was not heard: %+v", h)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("a quiet start was not heard")
	}
}

// A click is no sound. Once want says to stop, the listen ends and lets go of the stream, so
// bluealsa can give it to bluealsa-aplay.
func TestHearPhoneLetsGoOnceNotWanted(t *testing.T) {
	t.Parallel()

	stack, write := hearing(t, true)

	var wanted atomic.Bool

	wanted.Store(true)

	got := hear(stack, wanted.Load)

	click := [][]byte{tone(0, 100*time.Millisecond), tone(20000, 10*time.Millisecond), tone(0, time.Second)}
	for _, part := range click {
		_, err := write.Write(part)
		if err != nil {
			t.Fatal(err)
		}
	}

	time.Sleep(200 * time.Millisecond)
	wanted.Store(false)

	select {
	case h := <-got:
		if h.sound || h.err != nil {
			t.Fatalf("got %+v, want no sound", h)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the listen did not end")
	}

	_, err := write.Write(tone(0, 10*time.Millisecond))
	if !errors.Is(err, syscall.EPIPE) {
		t.Fatalf("the stream is still held: write %v", err)
	}
}

// Without a phone whose stream runs there is nothing to listen to.
func TestHearPhoneNeedsAStream(t *testing.T) {
	t.Parallel()

	stack, _ := hearing(t, false)

	h := <-hear(stack, func() bool { return true })
	if h.sound || !errors.Is(h.err, errNoPhone) {
		t.Fatalf("got %+v, want %v", h, errNoPhone)
	}
}
