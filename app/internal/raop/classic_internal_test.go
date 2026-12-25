// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package raop

import (
	"encoding/binary"
	"errors"
	"fmt"
	"log/slog"
	"net/netip"
	"os"
	"testing"
	"time"
)

// The receiver checks (tools/dev/raop-receiver/) run these tests next to an unpatched
// shairport-sync, built without AirPlay 2 for the classic test and with it (and its PTP clock
// daemon) for the AirPlay 2 test, whose stdout backend writes what it plays to a file.
const (
	envReceiver = "SOUNDTAP_RAOP_RECEIVER"
	envOutput   = "SOUNDTAP_RAOP_OUTPUT"
	// classicSeconds of audio are sent; at least classicKept of them must come out.
	classicSeconds = 3
	classicKept    = 2 * SampleRate
	// patternMark sets a pattern frame's right sample apart from silence and from noise.
	patternMark = 0x5a5a
)

// errNotAsSent is what checkClassicOutput reports.
var errNotAsSent = errors.New("not played as sent")

// patternFrame is frame i of the test stream: its left sample counts, its right sample
// carries the count's high bits, so every frame says where it belongs and none is silence.
func patternFrame(dst []byte, i int) {
	binary.LittleEndian.PutUint16(dst, uint16(i))
	binary.LittleEndian.PutUint16(dst[2:], uint16(i>>16)^patternMark)
}

// patternIndex reports whether frame is frame want of the test stream.
func patternIndex(frame []byte, want int) bool {
	return binary.LittleEndian.Uint16(frame) == uint16(want) &&
		binary.LittleEndian.Uint16(frame[2:]) == uint16(want>>16)^patternMark
}

// TestClassicReceiver plays a numbered stream into a real classic receiver and checks that
// every frame comes out of it unchanged and in order: the ALAC frames, the sequence of the
// packets and the session as a whole are what an independent receiver takes.
func TestClassicReceiver(t *testing.T) {
	t.Parallel()

	playIntoReceiver(t, false)
}

// TestAirPlay2Receiver is the same against an AirPlay 2 receiver: pairing, the encrypted
// dialogue and audio, and PTP timing are what an independent receiver takes too.
func TestAirPlay2Receiver(t *testing.T) {
	t.Parallel()

	playIntoReceiver(t, true)
}

// playIntoReceiver plays the numbered stream into the receiver the environment names and
// checks what it played.
func playIntoReceiver(t *testing.T, airplay2 bool) {
	t.Helper()

	at, output := os.Getenv(envReceiver), os.Getenv(envOutput)
	if at == "" || output == "" {
		t.Skip("needs a receiver: tools/dev/raop-receiver/check.sh")
	}

	addr, err := netip.ParseAddrPort(at)
	if err != nil {
		t.Fatal(err)
	}

	sender, err := Dial(t.Context(), Receiver{Addr: addr, AuthSetup: false, AirPlay2: airplay2}, slog.Default())
	if err != nil {
		t.Fatal(err)
	}
	defer sender.Close()

	err = sender.SetVolume(t.Context(), 50)
	if err != nil {
		t.Fatal(err)
	}

	const block = SampleRate / 50 // 20 ms, as the mix hands it over

	pcm := make([]byte, block*FrameBytes)
	tick := time.NewTicker(20 * time.Millisecond)

	defer tick.Stop()

	for n := range classicSeconds * 50 {
		for i := range block {
			patternFrame(pcm[i*FrameBytes:], n*block+i)
		}

		sender.Write(pcm, Latency)
		<-tick.C
	}

	// The last frame sounds Latency after it was written, an AirPlay 2 receiver's a quarter
	// second later still; the receiver then plays it out.
	time.Sleep(Latency + 2*time.Second)
	sender.Close()

	heard, err := os.ReadFile(output)
	if err != nil {
		t.Fatal(err)
	}

	run, from, err := checkClassicOutput(heard, classicSeconds*SampleRate)
	if err != nil {
		t.Fatal(err)
	}

	t.Logf("%d of %d frames came out unchanged and in order, from frame %d", run, classicSeconds*SampleRate, from)
}

// checkClassicOutput checks what the receiver played: silence, then one unbroken run of the
// stream from some frame on (a receiver may drop the start it got too late), then silence.
// It returns the run's length and its first frame.
func checkClassicOutput(heard []byte, sent int) (int, int, error) {
	frames := len(heard) / FrameBytes
	first := 0

	for first < frames && binary.LittleEndian.Uint32(heard[first*FrameBytes:]) == 0 {
		first++
	}

	if first == frames {
		return 0, 0, fmt.Errorf("%w: %d frames of silence only", errNotAsSent, frames)
	}

	start := heard[first*FrameBytes:]
	from := int(binary.LittleEndian.Uint16(start)) | int(binary.LittleEndian.Uint16(start[2:])^patternMark)<<16

	run := 0
	for first+run < frames && from+run < sent && patternIndex(heard[(first+run)*FrameBytes:], from+run) {
		run++
	}

	for at := first + run; at < frames; at++ {
		if binary.LittleEndian.Uint32(heard[at*FrameBytes:]) != 0 {
			return run, from, fmt.Errorf("%w: %d frames in order from frame %d, then % x where frame %d or "+
				"silence belongs", errNotAsSent, run, from, heard[at*FrameBytes:at*FrameBytes+FrameBytes], from+run)
		}
	}

	if run < classicKept {
		return run, from, fmt.Errorf("%w: %d frames of the stream came out, from frame %d; want at least %d",
			errNotAsSent, run, from, classicKept)
	}

	return run, from, nil
}

func TestCheckClassicOutput(t *testing.T) {
	t.Parallel()

	const sent = classicSeconds * SampleRate

	stream := func(from, to, silence int) []byte {
		out := make([]byte, (silence+to-from+silence)*FrameBytes)
		for i := from; i < to; i++ {
			patternFrame(out[(silence+i-from)*FrameBytes:], i)
		}

		return out
	}

	for name, good := range map[string][]byte{
		"whole":         stream(0, sent, 100),
		"start dropped": stream(500, sent, 0),
	} {
		_, _, err := checkClassicOutput(good, sent)
		if err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}

	for name, bad := range map[string][]byte{
		"silence only": make([]byte, 1000*FrameBytes),
		"too short":    stream(0, classicKept-1, 10),
		"a gap":        append(stream(0, sent/2, 0), stream(sent/2+1, sent, 0)...),
		"a changed sample": func() []byte {
			out := stream(0, sent, 0)
			out[sent/2*FrameBytes]++

			return out
		}(),
	} {
		_, _, err := checkClassicOutput(bad, sent)
		if err == nil {
			t.Errorf("%s: passed", name)
		}
	}
}
