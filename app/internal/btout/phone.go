// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package btout

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"golang.org/x/sys/unix"

	"github.com/stein155/soundtap/app/internal/sysbus"
)

const (
	// sinkProfile is bluealsa's name for the role in which a phone plays to this speaker.
	sinkProfile = "A2DP-sink"
	// SoundLevel is the sample level a phone's stream must pass to carry sound: -60 dBFS,
	// 32 of 32767. SBC, the only codec the image's bluealsa decodes, turns encoded silence
	// back into exact zeros (Werkkamer, 2026-12-30: the silent stream left the Mixer's
	// nonzero block count where it was). Dither, a phone's own or an AAC decoder's, stays
	// within a few steps, some 24 dB below this; a track that starts quietly passes it
	// within its first tenths of a second.
	SoundLevel = 32
	// soundFor is how much of the stream must pass SoundLevel: a click is not sound.
	soundFor = 50 * time.Millisecond
	// listenStep bounds how long a listen waits for the stream before it looks whether it
	// is still wanted.
	listenStep = 50 * time.Millisecond
	// listenRead is one read of the stream: an even number of bytes, a whole sample each.
	listenRead = 4096
	// sampleBytes is one S16LE sample.
	sampleBytes = 2
)

var errNoPhone = errors.New("no phone stream")

// HearPhone listens to the stream of the phone that plays to this speaker, without playing
// it: bluealsa decodes it into a pipe of soundtapd's that nothing reads but this. That pipe is
// the PCM bluealsa-aplay opens once Bluetooth is selected, and bluealsa gives it to one
// client at a time, so the caller ends a listen before bt.sh routes the phone. It returns true
// once the stream carries sound, false once want says to stop or ctx ends, and an error when
// it could not listen. bluealsa decodes only while the PCM is open, so a listen costs the
// decoding of a phone playing for as long as it runs, and nothing after.
func (s *Stack) HearPhone(ctx context.Context, want func() bool) (bool, error) {
	// The connection outlives ctx: closed under a running Open, it would drop the answer and the
	// PCM's descriptors in it, which then hold the PCM, so that bluealsa-aplay could not open it.
	conn, err := s.Bus(context.WithoutCancel(ctx))
	if err != nil {
		return false, err
	}
	defer func() { _ = conn.Close() }()

	if !want() {
		return false, nil
	}

	target, found := phonePCM(ctx, conn)
	if !found {
		return false, errNoPhone
	}

	if target.format != formatS16LE || target.channels == 0 || target.rate == 0 {
		return false, fmt.Errorf("%w: %#x %d ch %d Hz", errBadPCM, target.format, target.channels, target.rate)
	}

	open := s.open
	if open == nil {
		open = openPCM
	}

	// Not cut off by ctx either: Stop returns once the answer is in and its descriptors closed.
	stream, control, err := open(context.WithoutCancel(ctx), conn, target.path)
	if err != nil {
		return false, err
	}

	defer func() {
		// Closed on return, never left to a finalizer: bluealsa frees the PCM for
		// bluealsa-aplay once it sees the controller socket close.
		_ = stream.Close()
		_ = control.Close()
	}()

	need := int(time.Duration(target.rate) * time.Duration(target.channels) * soundFor / time.Second)

	return listen(ctx, int(stream.Fd()), need, want)
}

// phonePCM is bluealsa's PCM of the phone whose stream runs, if one does.
func phonePCM(ctx context.Context, conn *sysbus.Conn) (pcm, bool) {
	ctx, cancel := context.WithTimeout(ctx, callTimeout)
	defer cancel()

	var objs objects

	err := conn.Object(bluealsa, managerPath).CallWithContext(ctx, objectsCall, 0).Store(&objs)
	if err != nil {
		return pcm{}, false
	}

	for path, ifaces := range objs {
		props, ok := ifaces[pcmIface]
		if !ok {
			continue
		}

		transport, _ := props["Transport"].Value().(string)
		mode, _ := props["Mode"].Value().(string)

		if strings.HasPrefix(transport, sinkProfile) && mode == "source" && flag(props, "Running") {
			found := pcm{path: path}
			found.format, _ = props["Format"].Value().(uint16)
			found.channels, _ = props["Channels"].Value().(byte)
			found.rate, _ = props["Sampling"].Value().(uint32)

			return found, true
		}
	}

	return pcm{}, false
}

// listen reads S16LE samples from fd until need of them have passed SoundLevel (true), or
// until ctx ends or want says to stop (false). It never blocks longer than listenStep, so a
// stream that stalls is let go of as quickly as one that runs.
func listen(ctx context.Context, descriptor, need int, want func() bool) (bool, error) {
	err := unix.SetNonblock(descriptor, true)
	if err != nil {
		return false, fmt.Errorf("pcm pipe: %w", err)
	}

	buf := make([]byte, listenRead+1)
	held, loud := 0, 0 // held: an odd byte left from the last read

	for ctx.Err() == nil && want() {
		ready := []unix.PollFd{{Fd: int32(descriptor), Events: unix.POLLIN}} //nolint:gosec // G115: a descriptor fits

		_, err = unix.Poll(ready, int(listenStep/time.Millisecond))
		if err != nil && !errors.Is(err, unix.EINTR) {
			return false, fmt.Errorf("pcm pipe: %w", err)
		}

		got, err := unix.Read(descriptor, buf[held:])

		switch {
		case errors.Is(err, unix.EAGAIN), errors.Is(err, unix.EINTR):
			continue
		case err != nil:
			return false, fmt.Errorf("pcm pipe: %w", err)
		case got == 0:
			return false, fmt.Errorf("pcm pipe: %w", os.ErrClosed) // bluealsa let go of the PCM
		default:
		}

		got += held
		loud += countLoud(buf[:got-got%sampleBytes])

		if loud >= need {
			return true, nil
		}

		held = got % sampleBytes
		if held > 0 {
			buf[0] = buf[got-1]
		}
	}

	return false, nil
}

// countLoud counts the S16LE samples in pcm whose level passes SoundLevel.
func countLoud(pcm []byte) int {
	loud := 0

	for i := 0; i+1 < len(pcm); i += sampleBytes {
		v := int16(uint16(pcm[i]) | uint16(pcm[i+1])<<8) //nolint:gosec // G115: the sample's own bits
		if v > SoundLevel || v < -SoundLevel {
			loud++
		}
	}

	return loud
}
