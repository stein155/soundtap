// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package main

import (
	"encoding/binary"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"os"
	"sync"
	"sync/atomic"
	"time"
	"unsafe"

	"golang.org/x/sys/unix"

	"github.com/stein155/soundtap/app/internal/counters"
	"github.com/stein155/soundtap/app/internal/hw/model"
)

// alsaPCM plays S32_LE stereo on an ALSA hw device that soundtapd opens itself, instead of
// through aplay. It exists for Cut: a source switch takes back what is already in the DAC
// ring (REWIND) and fades the last few ms out, where aplay's ring and pipe played up to
// 0.4 s of the old source to the end. The ST10 and ST20 mute the codec's DAC for that; the
// Wireless Link has no codec on a control bus. A cut never stops the stream, so the McASP
// clocks keep running (keep_tx_clocks).
type alsaPCM struct {
	mu     sync.Mutex
	fd     int
	closed bool
	log    *slog.Logger

	rate       int
	ringFrames uint64
	// keep is what a cut leaves ahead of the hardware pointer, in frames.
	keep uintptr
	// hist holds the last ringFrames frames written, each at its ring position (frame
	// number modulo ringFrames), so a cut can fade out what it takes back.
	hist    []byte
	written uint64
	// gain is the output gain, ramping toward 1, or toward 0 until mutedUntil. scratch is
	// the frames of one write with the gain applied.
	gain       float64
	mutedUntil time.Time
	scratch    []byte
}

const (
	// pcmChannels and pcmFrameBytes: stereo S32_LE.
	pcmChannels   = 2
	pcmFrameBytes = 8
	// pcmFade is how long a cut fades the sound out, and the sound after it in: short
	// enough to be no tail, long enough to be no click.
	pcmFade = 10 * time.Millisecond
	// pcmKeep is what a cut leaves in the ring past the period the DMA is in. The WLA has
	// one core, busy at a source switch: between the delay read and the refill soundtapd
	// can wait 40 ms for it, and cuts that left 5 ms all ran the ring dry.
	pcmKeep = 50 * time.Millisecond
	// pcmPeriodMicros is the period soundtapd asks for at most. A cut leaves a period of the
	// old source to play, so it is short; AUX plays on the same period through aplay.
	pcmPeriodMicros = 10_000
	// pcmPollMillis bounds one wait for room in the ring, so a Close is seen.
	pcmPollMillis = 200
	// pcmCloseWaitMax bounds how long Close lets the faded ring play.
	pcmCloseWaitMax = time.Second
)

// ALSA's ioctl ABI (include/uapi/sound/asound.h). C long is uintptr on Linux.
type sndInterval struct {
	minV, maxV uint32
	flags      uint32 // openmin:1 openmax:1 integer:1 empty:1
}

const maskWordBits = 32

type sndMask struct{ bits [8]uint32 }

type sndHWParams struct {
	flags     uint32
	masks     [3]sndMask
	mres      [5]sndMask
	intervals [12]sndInterval
	ires      [9]sndInterval
	rmask     uint32
	cmask     uint32
	info      uint32
	msbits    uint32
	rateNum   uint32
	rateDen   uint32
	fifoSize  uintptr
	sync      [16]byte
	reserved  [48]byte
}

type sndSWParams struct {
	tstampMode       int32
	periodStep       uint32
	sleepMin         uint32
	availMin         uintptr
	xferAlign        uintptr
	startThreshold   uintptr
	stopThreshold    uintptr
	silenceThreshold uintptr
	silenceSize      uintptr
	boundary         uintptr
	proto            uint32
	tstampType       uint32
	reserved         [56]byte
}

type sndXferi struct {
	result uintptr
	buf    unsafe.Pointer
	frames uintptr
}

const (
	paramAccess     = 0
	paramFormat     = 1
	paramSubformat  = 2
	paramChannels   = 10
	paramRate       = 11
	paramPeriodTime = 12
	paramPeriodSize = 13
	paramBufferTime = 16
	paramBufferSize = 17
	firstInterval   = 8

	accessRWInterleaved = 3
	formatS32LE         = 10
	subformatStd        = 0

	iocNone, iocWrite, iocRead, iocReadWrite = 0, 1, 2, 3

	nrHWParams = 0x11
	nrSWParams = 0x13
	nrDelay    = 0x21
	nrPrepare  = 0x40
	nrRewind   = 0x46
	nrWritei   = 0x50
)

// The ioctl numbers, sized for this architecture: the kernel's _IOC(dir, 'A', nr, size),
// dir<<30 | size<<16 | 'A'<<8 | nr.
const (
	iocDir, iocSize, iocType = 30, 16, 'A' << 8

	ioctlHWParams = iocReadWrite<<iocDir | unsafe.Sizeof(*(*sndHWParams)(nil))<<iocSize | iocType | nrHWParams
	ioctlSWParams = iocReadWrite<<iocDir | unsafe.Sizeof(*(*sndSWParams)(nil))<<iocSize | iocType | nrSWParams
	ioctlDelay    = iocRead<<iocDir | unsafe.Sizeof(uintptr(0))<<iocSize | iocType | nrDelay
	ioctlPrepare  = uintptr(iocNone<<iocDir | iocType | nrPrepare)
	ioctlRewind   = iocWrite<<iocDir | unsafe.Sizeof(uintptr(0))<<iocSize | iocType | nrRewind
	ioctlWritei   = iocWrite<<iocDir | unsafe.Sizeof(*(*sndXferi)(nil))<<iocSize | iocType | nrWritei
)

// hwDevice is the /dev/snd node of an "hw:C,D" name.
func hwDevice(name string) (string, bool) {
	var card, dev int

	_, err := fmt.Sscanf(name, "hw:%d,%d", &card, &dev)
	if err != nil {
		return "", false
	}

	return fmt.Sprintf("/dev/snd/pcmC%dD%dp", card, dev), true
}

// errNotHW refuses a device that is not "hw:C,D".
var errNotHW = errors.New("not an hw device")

// openALSAPCM opens device for S32_LE stereo at rate, with a ring of at most bufferMicros
// and periods of at least periodMicros, or pcmPeriodMicros if that is shorter.
func openALSAPCM(device string, rate, bufferMicros, periodMicros int, log *slog.Logger) (*alsaPCM, error) {
	node, ok := hwDevice(device)
	if !ok {
		return nil, fmt.Errorf("%w: %s", errNotHW, device)
	}

	pcmFD, err := unix.Open(node, unix.O_RDWR|unix.O_NONBLOCK|unix.O_CLOEXEC, 0)
	if err != nil {
		return nil, fmt.Errorf("open %s: %w", node, err)
	}

	params := anyHWParams()
	params.masks[paramAccess] = maskOf(accessRWInterleaved)
	params.masks[paramFormat] = maskOf(formatS32LE)
	params.masks[paramSubformat] = maskOf(subformatStd)
	params.intervals[paramChannels-firstInterval] = sndInterval{minV: pcmChannels, maxV: pcmChannels}
	//nolint:gosec // a sample rate and two microsecond counts
	rate32, period32, buffer32 := uint32(rate), uint32(min(periodMicros, pcmPeriodMicros)), uint32(bufferMicros)
	params.intervals[paramRate-firstInterval] = sndInterval{minV: rate32, maxV: rate32}
	// The kernel picks the shortest period, then the longest ring, inside these bounds.
	params.intervals[paramPeriodTime-firstInterval].minV = period32
	params.intervals[paramBufferTime-firstInterval].maxV = buffer32

	err = pcmIoctl(pcmFD, ioctlHWParams, unsafe.Pointer(&params))
	if err != nil {
		_ = unix.Close(pcmFD)

		return nil, fmt.Errorf("hw params %s: %w", node, err)
	}

	period := params.intervals[paramPeriodSize-firstInterval].minV
	ring := params.intervals[paramBufferSize-firstInterval].minV
	// Like aplay: start once the ring is full, stop when it runs dry.
	swp := sndSWParams{
		periodStep: 1, availMin: uintptr(period), xferAlign: 1,
		startThreshold: uintptr(ring), stopThreshold: uintptr(ring),
	}

	err = pcmIoctl(pcmFD, ioctlSWParams, unsafe.Pointer(&swp))
	if err == nil {
		err = pcmIoctl(pcmFD, ioctlPrepare, nil)
	}

	if err != nil {
		_ = unix.Close(pcmFD)

		return nil, fmt.Errorf("sw params %s: %w", node, err)
	}

	log.Info("DAC opened by soundtapd", "device", device, "rate", rate,
		"period_frames", period, "buffer_frames", ring, "info", fmt.Sprintf("%#x", params.info),
		"fifo_frames", params.fifoSize)

	return &alsaPCM{
		fd: pcmFD, log: log,
		rate: rate, ringFrames: uint64(ring), keep: uintptr(period) + uintptr(pcmKeep.Seconds()*float64(rate)),
		hist: make([]byte, int(ring)*pcmFrameBytes),
		gain: 1,
	}, nil
}

func anyHWParams() sndHWParams {
	var params sndHWParams
	for i := range params.masks {
		for j := range params.masks[i].bits {
			params.masks[i].bits[j] = math.MaxUint32
		}
	}

	for i := range params.intervals {
		params.intervals[i] = sndInterval{maxV: math.MaxUint32}
	}

	params.rmask = math.MaxUint32

	return params
}

func maskOf(bit uint) sndMask {
	var mask sndMask

	mask.bits[bit/maskWordBits] = 1 << (bit % maskWordBits)

	return mask
}

// errPCMClosed is a Write after Close.
var errPCMClosed = errors.New("DAC closed")

// Write plays pcm, whole S32_LE stereo frames, waiting for room in the ring.
func (a *alsaPCM) Write(pcm []byte) (int, error) {
	return writeWaiting(pcm, a.writeSome, a.waitForRoom)
}

// writeWaiting writes pcm with some, which takes what fits now, and waits for room whenever
// frames are left over: also after a write that took only part. Without that wait the loop
// followed the DMA a few frames at a time, thousands of writes a second with two clock reads
// each, which was most of soundtapd's CPU while it played.
func writeWaiting(pcm []byte, some func([]byte) (int, error), wait func()) (int, error) {
	done := 0
	for done+pcmFrameBytes <= len(pcm) {
		took, err := some(pcm[done:])
		if err != nil {
			return done, err
		}

		done += took
		if done+pcmFrameBytes <= len(pcm) {
			wait()
		}
	}

	return len(pcm), nil
}

// Cut takes the sound in the ring back, all but a period and pcmKeep ahead of the DMA,
// and puts there what was there faded out over pcmFade, then silence: the old source
// stops within about 70 ms. What is written until hold has passed is silenced too (a block the
// Mixer was writing, a leader's delay), and the sound after it fades in. The ring stays
// as full as it was, so the stream runs on as before. It reports what it took back.
func (a *alsaPCM) Cut(hold time.Duration) time.Duration {
	a.mu.Lock()
	defer a.mu.Unlock()

	if a.closed {
		return 0
	}

	a.mutedUntil = time.Now().Add(hold)

	var queued uintptr

	err := pcmIoctl(a.fd, ioctlDelay, unsafe.Pointer(&queued))
	if err != nil || queued <= a.keep || uint64(queued) > a.ringFrames {
		return 0 // nothing worth taking back, or a negative delay
	}

	asked := queued - a.keep
	// The refill is ready before the rewind: from the rewind on, only a.keep is left ahead
	// of the DMA, and building it after (40 ms on the WLA, with a log line) ran it dry.
	// It is what the frames taken back were, faded from the gain they were written at.
	refill := make([]byte, 0, int(asked)*pcmFrameBytes)
	for i := range uint64(asked) {
		at := (a.written - uint64(asked) + i) % a.ringFrames * pcmFrameBytes
		refill = append(refill, a.hist[at:at+pcmFrameBytes]...)
	}

	gain := a.gain
	a.ramp(refill, 0)

	back := asked

	err = pcmIoctl(a.fd, ioctlRewind, unsafe.Pointer(&back))
	if err != nil || back == 0 {
		a.gain = gain

		return 0
	}

	a.written -= uint64(back)
	// The kernel takes back less only when the DMA already passed: then the newest frames.
	refill = refill[(asked-back)*pcmFrameBytes:]

	short := a.writeAll(refill)
	if short != nil {
		a.log.Warn("DAC refill after a cut fell short", "err", short)
	}

	return time.Duration(back) * time.Second / time.Duration(a.rate)
}

// Close fades out what is in the ring, lets it play, and closes the device.
func (a *alsaPCM) Close() error {
	a.Cut(0)

	var queued uintptr

	a.mu.Lock()
	_ = pcmIoctl(a.fd, ioctlDelay, unsafe.Pointer(&queued))
	a.mu.Unlock()

	time.Sleep(min(time.Duration(queued)*time.Second/time.Duration(a.rate), pcmCloseWaitMax))

	a.mu.Lock()
	defer a.mu.Unlock()

	if a.closed {
		return nil
	}

	a.closed = true

	err := unix.Close(a.fd)
	if err != nil {
		return fmt.Errorf("close DAC: %w", err)
	}

	return nil
}

// waitForRoom waits until the ring has a period of room, or pcmPollMillis have passed. The
// period is the availMin of the software parameters set at open: a change there changes how
// long every write waits.
func (a *alsaPCM) waitForRoom() {
	fds := []unix.PollFd{{Fd: int32(a.fd), Events: unix.POLLOUT}} //nolint:gosec // an fd
	_, _ = unix.Poll(fds, pcmPollMillis)
}

// writeAll writes buf to the ring at once, without waiting.
func (a *alsaPCM) writeAll(buf []byte) error {
	for len(buf) > 0 {
		frames, err := a.writei(buf)
		if err != nil {
			return err
		}

		if frames == 0 {
			return unix.EAGAIN
		}

		buf = buf[frames*pcmFrameBytes:]
	}

	return nil
}

// writeSome writes what fits now, with the gain applied, and reports the bytes of pcm it
// took.
func (a *alsaPCM) writeSome(pcm []byte) (int, error) {
	a.mu.Lock()
	defer a.mu.Unlock()

	if a.closed {
		return 0, errPCMClosed
	}

	a.scratch = append(a.scratch[:0], pcm[:len(pcm)/pcmFrameBytes*pcmFrameBytes]...)

	start, target := a.gain, 1.0
	if time.Now().Before(a.mutedUntil) {
		target = 0
	}

	a.ramp(a.scratch, target)

	frames, err := a.writei(a.scratch)
	// The gain is where the ramp got to after the frames that went out; the rest go again.
	a.gain = rampGain(start, target, frames, a.rate)

	switch {
	case errors.Is(err, unix.EAGAIN):
		return 0, nil
	case errors.Is(err, unix.EPIPE):
		a.underrun()

		return 0, a.prepare()
	case err != nil:
		return 0, fmt.Errorf("write DAC: %w", err)
	}

	return frames * pcmFrameBytes, nil
}

// underrun counts an xrun the way aplay's "underrun!!!" was counted (ADR 0127).
func (a *alsaPCM) underrun() {
	counters.ALSAUnderruns.Add(1)

	if mcaspXruns != nil {
		select {
		case mcaspXruns <- struct{}{}:
		default:
		}
	}

	a.log.Warn("DAC underrun")
}

// writei writes frames to the ring and to hist, and reports the frames written.
func (a *alsaPCM) writei(buf []byte) (int, error) {
	xfer := sndXferi{buf: unsafe.Pointer(&buf[0]), frames: uintptr(len(buf) / pcmFrameBytes)}

	err := pcmIoctl(a.fd, ioctlWritei, unsafe.Pointer(&xfer))
	if err != nil {
		return 0, err
	}

	frames := int(xfer.result)
	a.remember(buf[:frames*pcmFrameBytes])

	return frames, nil
}

// remember copies frames into hist at their ring positions.
func (a *alsaPCM) remember(frames []byte) {
	for len(frames) > 0 {
		at := a.written % a.ringFrames * pcmFrameBytes
		copied := copy(a.hist[at:], frames)
		frames = frames[copied:]
		a.written += uint64(copied / pcmFrameBytes) //nolint:gosec // a copy's length
	}
}

func (a *alsaPCM) prepare() error {
	err := pcmIoctl(a.fd, ioctlPrepare, nil)
	if err != nil {
		return fmt.Errorf("prepare DAC: %w", err)
	}

	return nil
}

// ramp applies the gain to frames in place, moving it toward target (0 or 1) by one step
// a frame, so a full swing takes pcmFade.
func (a *alsaPCM) ramp(frames []byte, target float64) {
	if a.gain == target && target == 1 {
		return
	}

	for i := 0; i+pcmFrameBytes <= len(frames); i += pcmFrameBytes {
		a.gain = rampGain(a.gain, target, 1, a.rate)
		scaleFrame(frames[i:i+pcmFrameBytes], a.gain)
	}
}

// rampGain is gain after frames steps of the ramp toward target at rate.
func rampGain(gain, target float64, frames, rate int) float64 {
	move := float64(frames) / (pcmFade.Seconds() * float64(rate))
	if target < gain {
		return max(gain-move, target)
	}

	return min(gain+move, target)
}

func scaleFrame(frame []byte, gain float64) {
	for s := 0; s < pcmFrameBytes; s += 4 {
		v := int32(binary.LittleEndian.Uint32(frame[s:])) //nolint:gosec // a sample's bits
		scaled := int32(math.Round(float64(v) * gain))
		binary.LittleEndian.PutUint32(frame[s:], uint32(scaled)) //nolint:gosec // a sample's bits
	}
}

// sinkPCM is the DAC soundtapd plays itself while that sink is open, for cutDAC.
//
//nolint:gochecknoglobals // process-wide state: the sink sets it, the source switch reads it
var sinkPCM atomic.Pointer[alsaPCM]

// ownsPCM reports whether this box plays its DAC itself rather than through aplay: the
// Wireless Link on its mainline card (format S32_LE), which has no codec to mute at a cut.
// SOUNDTAP_APLAY set in the environment puts aplay back.
func ownsPCM(format string) bool {
	return onFirmware() && board.Name == model.WLA && format == formatS32 && os.Getenv("SOUNDTAP_APLAY") == ""
}
