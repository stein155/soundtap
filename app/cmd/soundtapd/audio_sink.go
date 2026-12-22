// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"

	"github.com/stein155/soundtap/app/internal/audio"
	"github.com/stein155/soundtap/app/internal/counters"
	"github.com/stein155/soundtap/app/internal/hw/model"
	"github.com/stein155/soundtap/app/internal/supervise"
)

// realtimePct reports bytes as a percentage of the PCM a real-time stream would have
// carried in elapsed. 100 means keeping up; below that is audible.
func realtimePct(bytes uint64, elapsed time.Duration, bytesPerSecond int) int {
	want := float64(bytesPerSecond) * elapsed.Seconds()
	if want <= 0 {
		return 0
	}

	return int(float64(bytes) / want * realtimePercentScale)
}

// realtimePercentScale scales realtimePct's fraction to a percentage.
const realtimePercentScale = 100

// formatS32 is the sample format the McASP cards take.
const formatS32 = "S32_LE"

// alsaSinkFormat is the device, sample format and rate aplay plays the card of model name at.
func alsaSinkFormat(name, target string) (string, string, int) {
	format, rate := "S16_LE", audio.SinkRate
	// The ST20's probe card takes S32_LE and nothing else, so there the raw device
	// is the right one. Its link clocks 46875 Hz like every other McASP here: aplay
	// asked for 48000 on hw:0,0 got 46875 without an error, played everything 2.3%
	// slow and drained the Mixer -- and with it the snapserver tap -- 23 ms a second
	// short, which is the onResync line snapserver logged every second.
	if os.Getenv("SOUNDTAP_FIRMWARE") == "1" && name == model.ST20 && target == "plughw:0,0" {
		target, format, rate = "hw:0,0", formatS32, mcaspCardRate
	}
	// The mainline ST10 and WLA analog cards take S32_LE at 46875 Hz. Handing them
	// exactly that makes plughw a pass-through: its rate converter works in 16 bits,
	// and at low volume 16 bits is where the crackle came from. The widen, the gain
	// and the resample all happen in S32Writer instead. The WLA was left on S16 and
	// rounded quiet passages at 2 % to digital zero: 50 of 500 blocks per 10 s.
	analogMcASP := name == model.ST10 || name == model.WLA
	if os.Getenv("SOUNDTAP_FIRMWARE") == "1" && analogMcASP && target == "plughw:0,0" {
		format, rate = formatS32, mcaspCardRate
	}

	return target, format, rate
}

// errEmptyALSADevice refuses an "alsa:" sink that names no device.
var errEmptyALSADevice = errors.New("empty ALSA device")

// openedSink is an open audio sink: where the PCM goes, whether the caller must pace its
// writes itself (paced: nothing downstream blocks at the sample rate), and how to close it.
type openedSink struct {
	w     io.Writer
	paced bool
	close func() error
}

// openAudioSink opens dev: "-" discards, "alsa:DEVICE" pipes into aplay, anything else is
// a device file written directly.
func openAudioSink(ctx context.Context, dev string, timing sinkTiming, log *slog.Logger) (openedSink, error) {
	if dev == "-" {
		return openedSink{w: io.Discard, paced: true, close: func() error { return nil }}, nil
	}

	if target, ok := strings.CutPrefix(dev, "alsa:"); ok { //nolint:nestif // moved unchanged
		if strings.TrimSpace(target) == "" {
			return openedSink{w: nil, paced: false, close: nil}, errEmptyALSADevice
		}

		device, format, rate := alsaSinkFormat(board.Name, target)
		if sink, ok := openOwnPCM(format, rate, timing, log); ok {
			return sink, nil
		}

		cmd := exec.CommandContext(ctx, "aplay", "-q", "-D", device, "-t", "raw",
			"-f", format, "-r", strconv.Itoa(rate), "-c", "2",
			fmt.Sprintf("--buffer-time=%d", timing.bufferMicros),
			fmt.Sprintf("--period-time=%d", timing.periodMicros))
		// aplay says "underrun!!!" for every xrun; /api/health counts them (ADR 0127).
		stderr := counters.Matches(supervise.ChildLog("aplay"), "underrun!!!", &counters.ALSAUnderruns)
		if mcaspXruns != nil {
			stderr = xrunSignal{w: stderr, count: &counters.ALSAUnderruns, ch: mcaspXruns}
		}

		cmd.Stderr = stderr

		stdin, err := cmd.StdinPipe()
		if err != nil {
			return openedSink{w: nil, paced: false, close: nil}, fmt.Errorf("aplay stdin: %w", err)
		}

		setPipeSize(stdin, timing.pipeBytes, "aplay stdin", log)

		err = cmd.Start()
		if err != nil {
			_ = stdin.Close()

			return openedSink{w: nil, paced: false, close: nil}, fmt.Errorf("start aplay: %w", err)
		}

		if pipe, ok := stdin.(interface{ Fd() uintptr }); ok {
			frameBytes := 4
			if format == formatS32 {
				frameBytes = 8
			}

			sinkPipe.Store(&pipeMeter{fd: pipe.Fd(), bytesPerSecond: frameBytes * rate})
		}
		// ALSA is the hardware clock. A second ticker drifts against it and inserts
		// periodic silence blocks, heard as crackling during buffered streams.
		var sink io.Writer = stdin
		if format == formatS32 {
			sink = audio.NewS32Writer(stdin, rate)
		}

		return openedSink{w: sink, paced: false, close: func() error {
			sinkPipe.Store(nil)

			_ = stdin.Close()

			return cmd.Wait()
		}}, nil
	}

	ensureDACStreaming(dev, log)

	file, err := os.OpenFile(dev, os.O_WRONLY, 0)
	if err != nil {
		return openedSink{w: nil, paced: false, close: nil}, fmt.Errorf("open audio device: %w", err)
	}

	return openedSink{w: file, paced: true, close: file.Close}, nil
}

// openOwnPCM opens card 0 for soundtapd to play itself (alsaPCM) where ownsPCM says so.
// It reports false otherwise and on a failure: aplay plays then.
func openOwnPCM(format string, rate int, timing sinkTiming, log *slog.Logger) (openedSink, bool) {
	if !ownsPCM(format) {
		return openedSink{w: nil, paced: false, close: nil}, false
	}

	pcm, err := openALSAPCM("hw:0,0", rate, timing.bufferMicros, timing.periodMicros, log)
	if err != nil {
		log.Warn("DAC not opened by soundtapd; aplay plays it", "err", err)

		return openedSink{w: nil, paced: false, close: nil}, false
	}

	sinkPCM.Store(pcm)

	return openedSink{w: audio.NewS32Writer(pcm, rate), paced: false, close: func() error {
		sinkPCM.CompareAndSwap(pcm, nil)

		return pcm.Close()
	}}, true
}

// mcaspCardRate is the rate the mainline ST10 and ST20 McASP links clock: 46875 Hz,
// measured from hw_ptr on both, and nothing else.
const mcaspCardRate = 46875
