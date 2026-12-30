// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package lpm

import (
	"bytes"
	"context"
	"encoding/binary"
	"fmt"
	"io"
	"log/slog"
	"net"
	"os"
	"path/filepath"
	"slices"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stein155/soundtap/app/internal/hw"
	"github.com/stein155/soundtap/app/internal/speaker"
	"github.com/stein155/soundtap/app/internal/speakerstate"
)

func TestLPMActivateSourceFrame(t *testing.T) {
	t.Parallel()

	frame := lpmActivateSource(lpmSourceModule)
	if len(frame) != lpmFrameLen || frame[0] != 0x62 || frame[1] != 0x50 {
		t.Fatalf("header % x", frame[:4])
	}

	if binary.BigEndian.Uint32(frame[4:]) != 9 || !lpmValid(frame) {
		t.Fatalf("payload or checksum wrong: % x", frame)
	}

	frame[10] ^= 1
	if lpmValid(frame) {
		t.Fatal("corrupt frame passed the checksum")
	}
}

func TestLPMFramesResync(t *testing.T) {
	t.Parallel()

	a, b := lpmFrame(lpmModule, 0xb4, []byte{1, 2, 3}), lpmFrame(lpmModule, 0x05, nil)
	stream := append(append([]byte{0xde, 0xad, 0xbe}, a...), b...)

	var (
		ops     []byte
		skipped []int
	)

	_ = lpmFrames(bytes.NewReader(stream), noPause, func(frame []byte) { ops = append(ops, frame[1]) },
		func(n int) { skipped = append(skipped, n) })

	if !bytes.Equal(ops, []byte{0xb4, 0x05}) || !slices.Equal(skipped, []int{3}) {
		t.Fatalf("ops % x, skipped %v, want b4 05 after 3 bytes", ops, skipped)
	}
}

// A valid frame for the processor is the module's own, echoed or misrouted: never read.
func TestLPMFramesSkipsFramesForTheProcessor(t *testing.T) {
	t.Parallel()

	stream := slices.Concat(lpmFrame(lpmProcessor, lpmVolume, []byte{0, 0, 0, 9}), lpmFrame(lpmModule, 0x05, nil))

	var (
		ops     []byte
		skipped []int
	)

	_ = lpmFrames(bytes.NewReader(stream), noPause, func(frame []byte) { ops = append(ops, frame[1]) },
		func(n int) { skipped = append(skipped, n) })

	if !bytes.Equal(ops, []byte{0x05}) || !slices.Equal(skipped, []int{lpmFrameLen}) {
		t.Fatalf("ops % x, skipped %v, want 05 after %d bytes", ops, skipped, lpmFrameLen)
	}
}

// noPause is the clock of a line that never goes idle.
func noPause() time.Time { return time.Time{} }

// pausedLine gives one chunk per Read, its clock gap on before each.
type pausedLine struct {
	chunks [][]byte
	clock  time.Time
	gap    time.Duration
}

func (l *pausedLine) Read(dst []byte) (int, error) {
	if len(l.chunks) == 0 {
		return 0, io.EOF
	}

	l.clock = l.clock.Add(l.gap)
	n := copy(dst, l.chunks[0])

	l.chunks = l.chunks[1:]

	return n, nil
}

func (l *pausedLine) now() time.Time { return l.clock }

// healthAsk is a health ask as the ST300's processor sends it.
func healthAsk() []byte {
	ask := make([]byte, 4)
	binary.BigEndian.PutUint32(ask, 7)

	health := lpmFrame(lpmModule, lpmHealthAsk, ask)
	health[0] = lpmProcessor<<lpmAddrBits | lpmModule
	binary.LittleEndian.PutUint32(health[lpmFrameLen-4:], lpmChecksum(health))

	return health
}

// A frame the reader got in two reads, held up between them, is still read.
func TestLPMFramesKeepsAFrameSplitByAPause(t *testing.T) {
	t.Parallel()

	health := healthAsk()
	line := &pausedLine{chunks: [][]byte{health[:60], health[60:], health}, gap: time.Second}

	var (
		frames  int
		skipped int
	)

	_ = lpmFrames(line, line.now, func(frame []byte) {
		if bytes.Equal(frame, health) {
			frames++
		}
	}, func(n int) { skipped += n })

	if frames != 2 || skipped != 0 {
		t.Fatalf("%d health asks read, %d bytes skipped; want 2 and none", frames, skipped)
	}
}

// The checksum, a XOR of words, holds for every rotation of a frame, so a byte lost between
// two equal frames (the processor's health asks, one every few seconds or every second
// once it misses answers) once left the reader on a rotation of them for as long as they
// came: on 2026-12-23 it read them as op 0x07 from 0x00, answered none, and the processor
// gave the module up (ST300 bar reboots while leading multiroom). Wherever the byte goes
// missing, every frame read after it must still be a health ask from the processor; with
// the pauses between the asks the line has, the very asks, read as they come.
func TestLPMFramesAfterALostByte(t *testing.T) {
	t.Parallel()

	health := healthAsk()

	for lost := range lpmFrameLen {
		line := &pausedLine{
			chunks: [][]byte{health, slices.Concat(health[:lost], health[lost+1:]), health, health, health},
			gap:    time.Second,
		}

		var (
			frames  [][]byte
			skipped []int
		)

		_ = lpmFrames(line, line.now, func(frame []byte) { frames = append(frames, frame) },
			func(n int) { skipped = append(skipped, n) })

		if len(frames) != 4 || !slices.Equal(skipped, []int{lpmFrameLen - 1}) {
			t.Errorf("byte %d lost, pauses between the asks: %d frames read after skipping %v, want 4 after %d",
				lost, len(frames), skipped, lpmFrameLen-1)
		}

		for _, frame := range frames {
			if !bytes.Equal(frame, health) {
				t.Fatalf("byte %d lost, pauses between the asks: read % x, want the health ask", lost, frame[:8])
			}
		}

		stream := slices.Concat(health, health[:lost], health[lost+1:], health, health, health)

		frames, skipped = nil, nil

		_ = lpmFrames(bytes.NewReader(stream), noPause, func(frame []byte) { frames = append(frames, frame) },
			func(n int) { skipped = append(skipped, n) })

		if len(skipped) == 0 {
			t.Errorf("byte %d lost: no bytes skipped", lost)
		}

		for _, frame := range frames {
			if frame[1] != lpmHealthAsk || lpmSender(frame) != lpmProcessor {
				t.Fatalf("byte %d lost: read op %#x from %d, want health asks from the processor",
					lost, frame[1], lpmSender(frame))
			}
		}

		if len(frames) < 4 {
			t.Fatalf("byte %d lost: %d frames read, want the first and at least the last three", lost, len(frames))
		}

		// The reader held up while the cut ask and the next one came: it may read a rotation
		// once, and is back on the asks after the next pause.
		line = &pausedLine{
			chunks: [][]byte{health, slices.Concat(health[:lost], health[lost+1:], health), health, health},
			gap:    time.Second,
		}
		frames = nil

		_ = lpmFrames(line, line.now, func(frame []byte) { frames = append(frames, frame) }, func(int) {})

		if len(frames) < 2 || !bytes.Equal(frames[len(frames)-2], health) ||
			!bytes.Equal(frames[len(frames)-1], health) {
			t.Fatalf("byte %d lost, reader held up: the last two asks were not read as they came", lost)
		}
	}
}

// A reader on the rotation that starts at the checksum, a valid health ask, leaves it at
// the next pause.
func TestLPMFramesLeavesARotation(t *testing.T) {
	t.Parallel()

	health := healthAsk()
	line := &pausedLine{chunks: [][]byte{health[lpmFrameLen-4:], health, health, health}, gap: time.Second}

	var (
		frames  [][]byte
		skipped []int
	)

	_ = lpmFrames(line, line.now, func(frame []byte) { frames = append(frames, frame) },
		func(n int) { skipped = append(skipped, n) })

	if len(frames) != 3 || !bytes.Equal(frames[1], health) || !bytes.Equal(frames[2], health) ||
		!slices.Equal(skipped, []int{4}) {
		t.Fatalf("%d frames read, skipped %v; want the rotation, then 2 health asks after 4 bytes",
			len(frames), skipped)
	}
}

func TestLPMVolumeFrameAndMixerHandOver(t *testing.T) {
	t.Parallel()

	frame := lpmSetVolume(130)
	if frame[1] != lpmVolume || binary.BigEndian.Uint32(frame[4:]) != 100 || !lpmValid(frame) {
		t.Fatalf("volume frame % x", frame[:8])
	}

	link := New(t.TempDir(), "test")
	if link.MixerLevel(30) != 30 {
		t.Fatal("the mixer gave up the volume before the processor answered")
	}

	link.ownsVolume.Store(true)

	if link.MixerLevel(30) != 100 {
		t.Fatal("the mixer still attenuates once the processor owns the volume")
	}
}

func TestLPMEchoAnswer(t *testing.T) {
	t.Parallel()

	p := make([]byte, 8)
	binary.BigEndian.PutUint32(p[4:], 41)
	frame := lpmFrame(lpmProcessor, lpmEcho, p)
	frame[0] = lpmProcessor<<4 | lpmModule
	binary.LittleEndian.PutUint32(frame[lpmFrameLen-4:], lpmChecksum(frame))

	a := lpmEchoAnswer(frame)
	if a[0] != 0x62 || a[1] != lpmEchoReply || binary.BigEndian.Uint32(a[8:]) != 42 || !lpmValid(a) {
		t.Fatalf("answer % x", a[:12])
	}
}

func TestLPMVolumeAndSpeakers(t *testing.T) {
	t.Parallel()

	frame := make([]byte, lpmFrameLen)
	binary.BigEndian.PutUint32(frame[4:], 37)

	if level, muted := lpmVolumeOf(frame); level != 37 || muted {
		t.Fatalf("volume %d muted %v", level, muted)
	}

	// Past the scale stays past it, whatever the size of an int.
	past := make([]byte, lpmFrameLen)
	binary.BigEndian.PutUint32(past[4:], 0xffffff9c)

	if level, _ := lpmVolumeOf(past); level != lpmVolumeMax+1 {
		t.Fatalf("a level past the scale read as %d", level)
	}

	frame[6], frame[7] = 4, 2 // the ST300's bass module while it played

	frame[0x2a], frame[0x2b], frame[0x4e], frame[0x4f] = 1, 1, 1, 1 // both rears in a state stock calls down

	want := speaker.Soundbar{BassPaired: true, BassConnected: true, RearsPaired: true, RearsConnected: false}
	if got := lpmSpeakers(frame); got != want {
		t.Fatalf("speakers %+v", got)
	}

	frame[7], frame[0x4f] = 1, 2 // bass module down, right rear up

	want = speaker.Soundbar{BassPaired: true, BassConnected: false, RearsPaired: true, RearsConnected: true}
	if got := lpmSpeakers(frame); got != want {
		t.Fatalf("speakers %+v", got)
	}

	frame[6], frame[7] = 0, 0 // no bass module: state 0 is not up without a pairing
	if lpmSpeakers(frame).BassConnected {
		t.Fatal("unpaired bass module reported connected")
	}
}

func TestLPMPowerSource(t *testing.T) {
	t.Parallel()

	for _, test := range []struct {
		was, now bool
		src      uint32
		ok       bool
	}{{false, true, 0, true}, {true, false, 9, true}, {false, false, 0, false}, {true, true, 0, false}} {
		if s, ok := lpmPowerSource(test.was, test.now); s != test.src || ok != test.ok {
			t.Fatalf("%v->%v: %d %v", test.was, test.now, s, ok)
		}
	}
}

func TestLPMTone(t *testing.T) {
	t.Parallel()

	frame := make([]byte, lpmFrameLen)
	for i, v := range []int16{2, -3, 0, 1, -10, -10, -6, -6, 10, 10, 6, 6, 1, 1, 1, 1} {
		binary.BigEndian.PutUint16(frame[4+2*i:], uint16(v))
	}

	tone := lpmToneOf(frame)
	treble := speaker.ToneControl{Value: -3, Min: -10, Max: 10, Step: 1}

	if tone.Treble != treble || tone.Centre.Max != 6 || tone.Rear.Value != 1 {
		t.Fatalf("tone %+v", tone)
	}

	toneFrame := lpmToneFrame([4]int{2, -3, 0, 1})
	if toneFrame[1] != lpmTone || toneFrame[0] != 0x62 || !lpmValid(toneFrame) ||
		!bytes.Equal(toneFrame[4:12], frame[4:12]) {
		t.Fatalf("frame % x", toneFrame[:16])
	}

	link := New(t.TempDir(), "test")

	var sent []byte

	send := func(_ string, frame []byte) { sent = frame }
	link.send.Store(&send)

	if link.SetTone(0, 0, 0, 0) == nil {
		t.Fatal("set before the processor answered")
	}

	link.now.Store(&tone)

	err := link.SetTone(11, 0, 0, 0)
	if err == nil || sent != nil {
		t.Fatalf("out of range level accepted: %v", err)
	}

	err = link.SetTone(2, -3, 0, 1)
	if err != nil || !bytes.Equal(sent, toneFrame) {
		t.Fatalf("set: %v", err)
	}
}

func TestLPMHealthAnswer(t *testing.T) {
	t.Parallel()

	frame := lpmHealthAnswer(lpmProcessor, "SoundTap 0123456789abcdefghijklmnop")
	if frame[0] != 0x62 || frame[1] != lpmHealth || !lpmValid(frame) {
		t.Fatalf("header % x", frame[:4])
	}

	if got := string(frame[4:27]); got != "SoundTap 0123456789abcd" || frame[27] != 0 {
		t.Fatalf("version %q, terminator %#x", got, frame[27])
	}
}

func TestLPMKeyAndContent(t *testing.T) {
	t.Parallel()

	key := func(code, state uint32) []byte {
		p := make([]byte, 0x14)
		binary.BigEndian.PutUint32(p[0x0c:], code)
		binary.BigEndian.PutUint32(p[0x10:], state)

		return lpmFrame(lpmModule, lpmKey, p)
	}
	for _, test := range []struct {
		code, state uint32
		key         string
		pressed, ok bool
	}{
		{0x43, 0, "PRESET_3", true, true},
		{0x43, 1, "PRESET_3", false, true},
		{0x4c, 0, "POWER", true, true},
		{0x55, 2, "PLAY", false, true},
		{0x43, 3, "", false, false}, // held: the handler times holds itself
		{0x43, 8, "", false, false}, // invalid to stock
		{0x30, 0, "", true, false},  // a key SoundTap has no use for
	} {
		k, pressed, ok := lpmKeyOf(key(test.code, test.state))
		if k != test.key || pressed != test.pressed || ok != test.ok {
			t.Errorf("key %#x state %d: %q %v %v", test.code, test.state, k, pressed, ok)
		}
	}

	content := func(what byte, n uint32) []byte {
		frame := lpmFrame(lpmModule, lpmContent, binary.BigEndian.AppendUint32(nil, n))
		frame[2] = what

		return frame
	}
	for _, test := range []struct {
		what  byte
		n     uint32
		key   string
		store bool
	}{
		{0, 2, "PRESET_2", false},
		{1, 6, "PRESET_6", true},
		{0, 7, "", false},
		{3, 0, "STOP", false},
		{3, 2, "PAUSE", false},
		{3, 4, "NEXT_TRACK", false},
		{3, 6, "", false},
		{2, 1, "", false},
	} {
		if k, store := lpmContentOf(content(test.what, test.n)); k != test.key || store != test.store {
			t.Errorf("0x85 %d/%d: %q %v", test.what, test.n, k, store)
		}
	}

	if lpmSourceName(lpmSourceModule) != "SoundTouch" || lpmSourceName(lpmSourceCount-1) != "Factory default" {
		t.Fatal("source names out of step with the processor's enum")
	}
}

func TestLPMRadioStatusFrame(t *testing.T) {
	t.Parallel()

	frame := lpmRadioStatusFrame(5200, lpmNetStatus(hw.LinkUp))
	if !lpmValid(frame) || frame[0] != 0x62 || frame[1] != lpmRadioStatus {
		t.Fatalf("header % x", frame[:2])
	}

	if got := frame[4:16]; !bytes.Equal(got, []byte{0, 0, 0x14, 0x50, 0, 0, 0, 0, 2, 0, 1, 0}) {
		t.Fatalf("payload % x", got)
	}

	for link, want := range map[hw.Link]byte{hw.LinkDown: 0, hw.LinkSetupAP: 1, hw.LinkConnecting: 3, hw.LinkUp: 2} {
		if got := lpmNetStatus(link); got != want {
			t.Errorf("lpmNetStatus(%d) = %d, want %d", link, got, want)
		}
	}
}

func TestLPMForwardVolumeSkipsOnlyTheTakeover(t *testing.T) {
	t.Parallel()

	var fromLPM atomic.Int64
	fromLPM.Store(30) // the remote set 30, and SoundTap takes it over

	for _, test := range []struct {
		level   int
		forward bool
	}{{30, false}, {40, true}, {30, true}} {
		if got := lpmForwardVolume(test.level, &fromLPM); got != test.forward {
			t.Errorf("level %d: forward = %v, want %v", test.level, got, test.forward)
		}
	}
}

func TestLPMSavedInputComesBackOnlyForTheBarsOwnInputs(t *testing.T) {
	t.Parallel()

	link := New(t.TempDir(), "test")
	if _, ok := link.SavedInput(); ok {
		t.Fatal("nothing saved yet")
	}

	for source, want := range map[uint32]bool{
		lpmSourceStandby: false, lpmSourceModule: false, lpmSourceBT: false, lpmSourceADAPTiQ: false,
		lpmSourceTV: true, 1: true,
	} {
		err := link.SaveSource(source)
		if err != nil {
			t.Fatal(err)
		}

		got, ok := link.SavedInput()
		if ok != want || (ok && got != source) {
			t.Errorf("source %d: got %d, %v, want %v", source, got, ok, want)
		}
	}
}

func TestLPMAudioMode(t *testing.T) {
	t.Parallel()

	link := New(t.TempDir(), "test")

	var sent []byte

	send := func(_ string, frame []byte) { sent = frame }
	link.send.Store(&send)

	if link.AudioModes.Get() != "" || link.AudioModes.Set("dialog") == nil {
		t.Fatal("mode known before the first status")
	}

	status := make([]byte, lpmFrameLen)
	status[0x3f] = 4
	link.statusMode(status)

	if m := link.AudioModes.Get(); m != "night" {
		t.Fatalf("status mode %q", m)
	}

	link.alive.Store(true) // the reader sets it on the processor's first frame

	if link.AudioModes.Set("loud") == nil || sent != nil {
		t.Fatal("unknown mode sent")
	}

	err := link.AudioModes.Set("dialog")
	if err != nil || sent[1] != lpmAudioMode || sent[0] != 0x62 ||
		!lpmValid(sent) || !bytes.Equal(sent[4:6], []byte{0, 3}) || link.AudioModes.Get() != "dialog" {
		t.Fatalf("set: %v % x", err, sent[:8])
	}

	status[0x3f] = 0
	link.statusMode(status)

	if link.AudioModes.Get() != "dialog" {
		t.Fatal("an unspecified mode in the status overwrote the known one")
	}
}

func TestLPMCECMode(t *testing.T) {
	t.Parallel()

	link := New(t.TempDir(), "test")

	var sent []byte

	send := func(_ string, frame []byte) { sent = frame }
	link.send.Store(&send)

	if link.CECModes.Set("on") == nil {
		t.Fatal("sent before the processor's first status")
	}

	link.alive.Store(true)
	link.CECModes.report(0) // off is a real value here, unlike the audio mode's 0

	if m := link.CECModes.Get(); m != "off" {
		t.Fatalf("reported %q", m)
	}

	link.CECModes.report(9)

	if link.CECModes.Get() != "off" {
		t.Fatal("an out-of-range report was kept")
	}

	err := link.CECModes.Set("alternate")
	if err != nil || sent[1] != lpmCECModeSet || sent[0] != 0x62 ||
		!lpmValid(sent) || sent[4] != 2 || sent[5] != 0 || link.CECModes.Get() != "alternate" {
		t.Fatalf("set: %v % x", err, sent[:8])
	}
}

func TestLPMHDMIInput(t *testing.T) {
	t.Parallel()

	link := New(t.TempDir(), "test")

	var sent []byte

	send := func(_ string, frame []byte) { sent = frame }
	link.send.Store(&send)
	link.alive.Store(true)
	link.HDMIInputs.report(0)
	link.HDMIInputs.report(4) // stock refuses 4 and up

	if m := link.HDMIInputs.Get(); m != "none" {
		t.Fatalf("reported %q", m)
	}

	err := link.HDMIInputs.Set("3")
	if err != nil || sent[1] != lpmHDMIInputSet || !lpmValid(sent) ||
		sent[4] != 3 || sent[5] != 0 || link.HDMIInputs.Get() != "3" {
		t.Fatalf("set: %v % x", err, sent[:8])
	}
}

// A bar in standby reports nothing, so a restarted module shows the last saved value.
func TestLPMChoiceSurvivesARestart(t *testing.T) {
	t.Parallel()

	link := New(t.TempDir(), "test")
	link.CECModes.Load()

	if link.CECModes.Get() != "" {
		t.Fatal("a value with nothing saved")
	}

	link.CECModes.report(2)
	link.CECModes.cur.Store(0)
	link.CECModes.Load()

	if m := link.CECModes.Get(); m != "alternate" {
		t.Fatalf("after a restart %q", m)
	}
}

// The processor reports its lip-sync delay only in a status, which a restart of the module
// does not bring: a new link shows the delay last reported.
func TestLPMLipSyncSurvivesARestart(t *testing.T) {
	t.Parallel()

	home := t.TempDir()
	link := New(home, "test")
	link.loadLipSync()

	if _, ok := link.LipSync(); ok {
		t.Fatal("a delay with nothing saved")
	}

	status := make([]byte, lpmFrameLen)
	status[0x48], status[0x49] = 0, 40
	link.statusMode(status)

	restarted := New(home, "test")
	restarted.loadLipSync()

	if ms, ok := restarted.LipSync(); !ok || ms != 40 {
		t.Fatalf("after a restart %d, %v; want 40", ms, ok)
	}
}

func TestLPMLipSync(t *testing.T) {
	t.Parallel()

	link := New(t.TempDir(), "test")

	var sent []byte

	send := func(_ string, frame []byte) { sent = frame }
	link.send.Store(&send)

	if _, ok := link.LipSync(); ok {
		t.Fatal("known before a status")
	}

	status := make([]byte, lpmFrameLen)
	status[0x48], status[0x49] = 0, 40
	link.statusMode(status)

	if ms, ok := link.LipSync(); !ok || ms != 40 {
		t.Fatalf("status said %d %v", ms, ok)
	}

	if link.SetLipSync(20) == nil {
		t.Fatal("sent before the processor answered")
	}

	link.alive.Store(true)

	if link.SetLipSync(LipSyncMax+1) == nil || link.SetLipSync(-1) == nil || sent != nil {
		t.Fatal("out of range sent")
	}

	err := link.SetLipSync(20)
	if err != nil || sent[1] != lpmLipSyncSet || !lpmValid(sent) ||
		!bytes.Equal(sent[4:8], []byte{0, 0, 0, 20}) {
		t.Fatalf("set: %v % x", err, sent[:8])
	}

	if ms, _ := link.LipSync(); ms != 20 {
		t.Fatalf("after set %d", ms)
	}
}

func TestLPMAfterRecovery(t *testing.T) {
	t.Parallel()

	for cmdline, want := range map[string]bool{
		"console=ttyGS0 variant=ginger soundtap.recovery=-19": true,
		"soundtap.recovery=0 root=ubi0:rootfs":                true,
		"variant=ginger soundtap.nandroot=1":                  false,
		"x.soundtap.recovery=1":                               false,
	} {
		if got := lpmAfterRecovery(cmdline); got != want {
			t.Errorf("lpmAfterRecovery(%q) = %v, want %v", cmdline, got, want)
		}
	}

	frame := lpmFrame(lpmProcessor, lpmUpdateDone, nil)
	if frame[0] != 0x62 || frame[1] != 0x0c || !bytes.Equal(frame[124:], []byte{0x62, 0x0c, 0, 0}) {
		t.Errorf("update-done frame = %x, want stock's gingeripc 1 (62 0c ... 62 0c 00 00)", frame)
	}
}

// The app's unmute after a mute from the bar's remote has to lift the processor's mute.
func TestLPMMuteFrameOnlyOnChange(t *testing.T) {
	t.Parallel()

	var last atomic.Int32
	last.Store(1) // the remote muted the bar

	frame := lpmMuteFrame(false, &last)
	if len(frame) != lpmFrameLen || frame[1] != lpmKey || binary.BigEndian.Uint32(frame[8:]) != 4 ||
		binary.BigEndian.Uint32(frame[16:]) != lpmKeyUnmute {
		t.Fatalf("unmute frame = %x, want key frame {0, 4, 0, 0xcd, 0}", frame)
	}

	if lpmMuteFrame(false, &last) != nil {
		t.Fatal("a second unmute was sent again")
	}

	if frame := lpmMuteFrame(true, &last); frame == nil || binary.BigEndian.Uint32(frame[16:]) != lpmKeyMute {
		t.Fatalf("mute frame = %x, want key 0xfe", frame)
	}
}

// The app's HDMI pick follows the remote's HDMI button assignment, HDMI 1 while there is none.
func TestLPMPickInputHDMI(t *testing.T) {
	t.Parallel()

	var got []uint32

	pick := func(source uint32) { got = append(got, source) }
	link := New(t.TempDir(), "test")
	link.pick.Store(&pick)
	link.HDMIInputs.report(0)

	err := link.PickInput(sourceHDMI)
	if err != nil {
		t.Fatal(err)
	}

	link.HDMIInputs.report(2)

	err = link.PickInput(sourceHDMI)
	if err != nil {
		t.Fatal(err)
	}

	err = link.PickInput(sourceTV)
	if err != nil {
		t.Fatal(err)
	}

	err = link.PickInput(sourceBluetooth)
	if err != nil {
		t.Fatal(err)
	}

	if link.PickInput("AUX") == nil {
		t.Fatal("AUX picked")
	}

	if want := []uint32{lpmSourceHDMI1, 2, lpmSourceTV, lpmSourceBT}; !slices.Equal(got, want) {
		t.Fatalf("picked %v, want %v", got, want)
	}
}

// Bluetooth plays on the bar's Bluetooth input, everything else the module plays on its own.
func TestLPMModuleInput(t *testing.T) {
	t.Parallel()

	if lpmModuleInput(sourceBluetooth) != lpmSourceBT || lpmModuleInput("TUNEIN") != lpmSourceModule {
		t.Fatal("wrong module input")
	}
}

// fakeEth0 is the rear Ethernet as the kernel would report it.
type fakeEth0 struct {
	carrier bool
	addrs   []net.Addr
}

func (e *fakeEth0) state() (bool, []net.Addr) { return e.carrier, e.addrs }

// fakeLPMLink records the frames that would go over the processor link.
type fakeLPMLink struct{ frames [][]byte }

func (link *fakeLPMLink) send(what string, frame []byte) {
	if what != "radio status" || !lpmValid(frame) || frame[1] != lpmRadioStatus {
		panic("unexpected frame " + what)
	}

	link.frames = append(link.frames, frame)
}

// The bar is told it runs on its cable while eth0 has carrier and a lease, and goes back to
// the Wi-Fi status when the cable is pulled. Nothing goes out twice while nothing changes.
func TestLPMRadioReportsTheWiredLink(t *testing.T) {
	t.Parallel()

	eth0 := &fakeEth0{carrier: false, addrs: nil}
	link := &fakeLPMLink{frames: nil}
	wifi := hw.LinkUp
	radio := &lpmRadio{
		mhz:    func() int { return 5200 },
		wifi:   func() hw.Link { return wifi },
		eth0:   eth0.state,
		send:   link.send,
		last:   nil,
		sentAt: time.Time{},
	}
	now := time.Date(2026, 11, 20, 12, 0, 0, 0, time.UTC)
	step := func(want byte, sends bool) {
		t.Helper()

		before := len(link.frames)
		frame, _ := radio.tick(now, false)
		now = now.Add(5 * time.Second)

		if !sends {
			if frame != nil || len(link.frames) != before {
				t.Fatalf("sent % x with nothing changed", frame)
			}

			return
		}

		if len(link.frames) != before+1 || frame == nil {
			t.Fatalf("sent %d frames, want 1", len(link.frames)-before)
		}

		if frame[12] != want {
			t.Fatalf("net = %d, want %d", frame[12], want)
		}
	}
	lease := &net.IPNet{IP: net.IPv4(192, 0, 2, 120), Mask: net.CIDRMask(24, 32)}

	step(2, true)  // Wi-Fi connected, no cable
	step(0, false) // unchanged: nothing goes out

	eth0.carrier = true

	step(0, false) // cable in, no lease yet: still Wi-Fi, and nothing new to say

	eth0.addrs = []net.Addr{lease}

	step(lpmNetWired, true) // carrier and an address: wired
	step(0, false)
	step(0, false)

	eth0.carrier = false // cable pulled; the init script drops the address after

	step(2, true) // back to the Wi-Fi status

	eth0.addrs = nil

	step(0, false)

	wifi = hw.LinkConnecting

	step(3, true)

	// Unchanged, it goes out again once a minute, and at once when the processor asks.
	now = now.Add(lpmRadioRefresh)

	step(3, true)

	if frame, news := radio.tick(now, true); frame == nil || !news {
		t.Fatal("the processor asked and got nothing")
	}
}

func TestLPMNetWiredValue(t *testing.T) {
	t.Parallel()

	lease := []net.Addr{&net.IPNet{IP: net.IPv4(10, 0, 0, 2), Mask: net.CIDRMask(8, 32)}}
	for _, test := range []struct {
		carrier bool
		addrs   []net.Addr
		wifi    hw.Link
		want    byte
	}{
		{true, lease, hw.LinkUp, 4},
		{true, lease, hw.LinkSetupAP, 4}, // a cable with a lease wins over the setup AP
		{true, nil, hw.LinkSetupAP, 1},
		{false, lease, hw.LinkDown, 0},
	} {
		if got := lpmNet(speakerstate.WiredIP(test.carrier, test.addrs), test.wifi); got != test.want {
			t.Errorf("lpmNet(%v, %v, %d) = %d, want %d", test.carrier, test.addrs, test.wifi, got, test.want)
		}
	}
}

// A choice whose save failed is saved again by the next report of the same value: the
// value in memory alone said it was kept, and the file stayed stale until the bar
// changed it.
func TestChoiceSaveRetriedAfterAFailedWrite(t *testing.T) {
	t.Parallel()

	home := filepath.Join(t.TempDir(), "home")
	link := New(home, "test") // home does not exist yet: the first save fails

	link.HDMIInputs.Keep("2")

	err := os.Mkdir(home, 0o700)
	if err != nil {
		t.Fatal(err)
	}

	link.HDMIInputs.Keep("2")

	restarted := New(home, "test")
	restarted.HDMIInputs.Load()

	if got := restarted.HDMIInputs.Get(); got != "2" {
		t.Errorf("after a restart the HDMI input button is %q, want 2", got)
	}
}

// A status is never a user action: it must not wake the speaker, as the first one or
// later, with or without a pick before it.
func TestStatusDoesNotWake(t *testing.T) {
	t.Parallel()

	for _, pickedFirst := range []bool{false, true} {
		spk := speakerstate.New()
		sess := newTestSession(t, spk, func(string, []byte) {})
		sess.bar.Store(-1)

		if pickedFirst {
			frame := lpmFrame(lpmProcessor, lpmActivate, nil)
			binary.BigEndian.PutUint32(frame[lpmPayloadAt:], lpmSourceStandby)
			sess.picked(context.Background(), frame)
		}

		frame := make([]byte, lpmFrameLen)
		binary.BigEndian.PutUint32(frame[0x2c:], lpmSourceModule)

		for range 2 {
			sess.status(frame)
		}

		if !spk.StatusSnapshot().Standby {
			t.Fatalf("pickedFirst=%v: a status woke the speaker", pickedFirst)
		}
	}
}

// A stale status saying the processor plays the module already must not keep a power key
// from selecting it.
func TestPowerWakeSelectsTheModuleAfterAStaleStatus(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		spk := speakerstate.New()

		var sent []string

		sess := newTestSession(t, spk, func(what string, _ []byte) { sent = append(sent, what) })
		sess.bar.Store(lpmSourceModule)

		ctx, cancel := context.WithCancel(t.Context())
		go sess.followPlayback(ctx)

		synctest.Wait()
		spk.ApplyKey("POWER")
		synctest.Wait()
		cancel()
		synctest.Wait()

		if !slices.Contains(sent, "power") {
			t.Fatalf("sent %q, want the module's input selected", sent)
		}
	})
}

// The level the processor reports after SoundTap's own standby is not taken over: the
// ST300 read 10, unmuted, in standby. The wake hands SoundTap's level back to the bar.
func TestStandbyKeepsTheSpeakersVolume(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		ctx := t.Context()
		spk := speakerstate.New()

		var volumes []uint32

		sess := newTestSession(t, spk, func(what string, frame []byte) {
			if what == "volume" {
				volumes = append(volumes, binary.BigEndian.Uint32(frame[lpmPayloadAt:]))
			}
		})
		sess.l.ownsVolume.Store(true)

		_ = spk.SetVolume(ctx, 3)
		spk.MarkMuted("lpm")

		report := make([]byte, lpmFrameLen)
		binary.BigEndian.PutUint32(report[lpmPayloadAt:], 10)
		sess.volumeInfo(ctx, report)

		if v, _ := spk.Volume(ctx); v != 3 || !spk.Muted() {
			t.Fatalf("in standby: volume %d muted %v, want 3 muted", v, spk.Muted())
		}

		_ = spk.SetUnmutedVolume(ctx, 3)

		run, cancel := context.WithCancel(ctx)
		go sess.followPlayback(run)

		synctest.Wait()

		volumes = nil

		spk.ApplyKey("POWER")
		synctest.Wait()
		cancel()
		synctest.Wait()

		if !slices.Contains(volumes, 3) {
			t.Fatalf("volumes sent %v, want the speaker's 3 after the wake", volumes)
		}
	})
}

// The processor answers the wake with a level of its own, unmuted: a speaker the user left
// muted at 0 must stay muted at 0 (ST300, 2026-12-04: it read 10 unmuted within 0-3 s).
func TestWakeKeepsAMutedSpeakerMuted(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		ctx := t.Context()
		spk := speakerstate.New()
		sess := newTestSession(t, spk, func(string, []byte) {})
		sess.l.ownsVolume.Store(true)

		_ = spk.SetVolume(ctx, 0)
		spk.MarkMuted("lpm")

		run, cancel := context.WithCancel(ctx)
		go sess.followPlayback(run)

		synctest.Wait()
		spk.ApplyKey("POWER")
		synctest.Wait()

		report := make([]byte, lpmFrameLen)
		binary.BigEndian.PutUint32(report[lpmPayloadAt:], 10)
		sess.volumeInfo(ctx, report)

		cancel()
		synctest.Wait()

		if v, _ := spk.Volume(ctx); v != 0 || !spk.Muted() {
			t.Fatalf("after the wake: volume %d muted %v, want 0 muted", v, spk.Muted())
		}
	})
}

// The hold sends SoundTap's level back: the processor reported 10 unmuted after the wake
// and must hear muted 0 again, or the bar plays at 10 while SoundTap shows muted at 0.
func TestWakeHoldSendsTheSpeakersLevelBack(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		ctx := t.Context()
		spk := speakerstate.New()

		var sent [][]byte

		sess := newTestSession(t, spk, func(_ string, frame []byte) { sent = append(sent, frame) })
		sess.l.ownsVolume.Store(true)

		_ = spk.SetVolume(ctx, 0)
		spk.MarkMuted("lpm")

		run, cancel := context.WithCancel(ctx)
		go sess.followPlayback(run)

		synctest.Wait()
		spk.ApplyKey("POWER")
		synctest.Wait()

		sent = nil

		report := make([]byte, lpmFrameLen)
		binary.BigEndian.PutUint32(report[lpmPayloadAt:], 10)
		sess.volumeInfo(ctx, report)

		cancel()
		synctest.Wait()

		wantMute := lpmMuteFrame(true, new(atomic.Int32))
		if len(sent) != 2 || !bytes.Equal(sent[0], wantMute) || !bytes.Equal(sent[1], lpmSetVolume(0)) {
			t.Fatalf("sent % x, want the mute then volume 0", sent)
		}
	})
}

// After the hold a level from the bar is taken over again.
func TestBarLevelIsTakenOverAfterTheWakeHold(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		ctx := t.Context()
		spk := speakerstate.New()
		sess := newTestSession(t, spk, func(string, []byte) {})
		sess.l.ownsVolume.Store(true)

		_ = spk.SetVolume(ctx, 0)
		spk.MarkMuted("lpm")

		run, cancel := context.WithCancel(ctx)
		go sess.followPlayback(run)

		synctest.Wait()
		spk.ApplyKey("POWER")
		synctest.Wait()

		time.Sleep(lpmWakeHold + time.Second)

		report := make([]byte, lpmFrameLen)
		binary.BigEndian.PutUint32(report[lpmPayloadAt:], 10)
		sess.volumeInfo(ctx, report)

		cancel()
		synctest.Wait()

		if v, _ := spk.Volume(ctx); v != 10 || spk.Muted() {
			t.Fatalf("after the hold: volume %d muted %v, want 10 unmuted", v, spk.Muted())
		}
	})
}

// An input picked in the app is the owner's pick on this speaker, and says so: a follower
// in its group's standby leaves the group for it. A switch the processor reports on its own,
// such as the TV turning the bar on, is the bar's and keeps the group.
func TestLPMAppPickIsTheOwners(t *testing.T) {
	t.Parallel()

	for _, step := range []struct {
		name   string
		source uint32
		app    bool
		want   string
	}{
		{"the TV in the app", lpmSourceTV, true, "web"},
		{"Bluetooth in the app", lpmSourceBT, true, "web"},
		{"the TV on its own", lpmSourceTV, false, "wake"},
		{"Bluetooth on its own", lpmSourceBT, false, "lpm"},
	} {
		t.Run(step.name, func(t *testing.T) {
			t.Parallel()

			spk := speakerstate.New()
			sess := newTestSession(t, spk, func(string, []byte) {})

			err := spk.EnterStandby(context.Background())
			if err != nil {
				t.Fatal(err)
			}

			ctx := context.Background()
			if step.app {
				ctx = speaker.WithOrigin(ctx, "web", "")
			}

			sess.follow(ctx, step.source)

			if got := spk.StatusSnapshot(); got.Standby || got.SourceOrigin != step.want {
				t.Fatalf("on %s from %q, want from %q", got.Source, got.SourceOrigin, step.want)
			}
		})
	}
}

// newTestSession is a session on spk that sends through send.
func newTestSession(t *testing.T, spk *speakerstate.Speaker, send func(string, []byte)) *session {
	t.Helper()

	return &session{
		l: New(t.TempDir(), "test"), spk: spk, keys: nil, log: slog.New(slog.DiscardHandler), send: send,
		fromLPM: atomic.Int64{}, barMute: atomic.Int32{}, bar: atomic.Int64{}, external: atomic.Int64{},
		quiet: atomic.Int64{}, radioResend: atomic.Bool{}, wakeHold: atomic.Int64{},
		base: time.Now(), lastFrame: atomic.Int64{}, silenceBeat: atomic.Int64{}, writing: atomic.Int64{},
		readerDone: atomic.Bool{}, seen: nil, silent: false, rebootTried: false, refused: false,
		act: newActivation(), dropping: false,
	}
}

// The bar's remote unmutes at a level lower than SoundTap's: the processor plays it
// unmuted, so SoundTap follows the level and the unmute, though SetVolume alone keeps a
// mute on a lower level.
func TestBarUnmuteAtALowerLevelUnmutes(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	spk := speakerstate.New()
	sess := newTestSession(t, spk, func(string, []byte) {})

	spk.ApplyKey("POWER")

	if spk.IsStandby() {
		t.Fatal("still in standby after POWER")
	}

	_ = spk.SetVolume(ctx, 6)
	spk.MarkMuted("lpm")

	report := make([]byte, lpmFrameLen)
	binary.BigEndian.PutUint32(report[lpmPayloadAt:], 4)
	sess.volumeInfo(ctx, report)

	if v, _ := spk.Volume(ctx); v != 4 || spk.Muted() {
		t.Fatalf("after the bar's unmute at 4: volume %d muted %v, want 4 unmuted", v, spk.Muted())
	}
}

// The 0xb0 the ST300's processor sent at a start, 2026-12-11: level 0, muted, latency 55.
// Its answer to a standby carried latency 0, which is not taken.
func TestLPMOutputLatency(t *testing.T) {
	t.Parallel()

	link := New(t.TempDir(), "test")
	log := slog.New(slog.DiscardHandler)

	if got := link.OutputLatency(); got != 0 {
		t.Fatalf("no processor: %v, want 0", got)
	}

	link.alive.Store(true)

	if got := link.OutputLatency(); got != lpmLatencyDefault*time.Millisecond {
		t.Fatalf("processor alive, no report: %v, want the default", got)
	}

	report := func(ms uint32) {
		frame := make([]byte, lpmFrameLen)
		frame[0], frame[1] = 0x26, lpmVolumeInfo
		binary.BigEndian.PutUint32(frame[lpmPayloadAt+4:], 1)
		binary.BigEndian.PutUint32(frame[lpmPayloadAt+8:], ms)
		link.noteOutputLatency(frame, log)
	}

	report(0x37)

	if got := link.OutputLatency(); got != 55*time.Millisecond {
		t.Fatalf("after a report of 55: %v", got)
	}

	report(0)
	report(lpmLatencyMax + 1)
	report(70)

	if got := link.OutputLatency(); got != 70*time.Millisecond {
		t.Fatalf("0 and out-of-range reports must not count, a new one must: %v, want 70 ms", got)
	}
}

// confirmingKeys is a Keys whose keys belong to a confirmation while confirming is set.
type confirmingKeys struct{ confirming atomic.Bool }

func (*confirmingKeys) Key(int, bool, string, uint32) {}

func (k *confirmingKeys) Confirming() bool { return k.confirming.Load() }

// edgeKeys records the key edges handed to it.
type edgeKeys struct{ edges []string }

func (k *edgeKeys) Key(_ int, pressed bool, action string, _ uint32) {
	k.edges = append(k.edges, fmt.Sprint(action, " ", pressed))
}

func (*edgeKeys) Confirming() bool { return false }

// The state of a 0x05 key frame, as stock's A4VServer maps it onto Bose's key states: 0 is
// the press, 1 and 2 the release, 3 to 7 the hold, and above that invalid. SoundTap read 1
// as a second press and 3 as the release, so a tap of the bar's remote never let its key
// go: the hold stored the preset, and a confirming hold stayed down (2026-12-30).
func TestLPMKeyStates(t *testing.T) {
	t.Parallel()

	keys := &edgeKeys{edges: nil}

	for state := range uint32(9) {
		frame := make([]byte, lpmFrameLen)
		frame[1] = lpmKey
		binary.BigEndian.PutUint32(frame[0x08:], 2)
		binary.BigEndian.PutUint32(frame[0x10:], 0x42)
		binary.BigEndian.PutUint32(frame[0x14:], state)
		KeyFrames(nil, keys, slog.New(slog.DiscardHandler), frame)
	}

	if want := []string{"PRESET_2 true", "PRESET_2 false", "PRESET_2 false"}; !slices.Equal(keys.edges, want) {
		t.Fatalf("edges %q, want %q", keys.edges, want)
	}
}

// The ST300's processor sends a content request next to the key's 0x05: preset 2 held on the
// remote to confirm a request played preset 2 at once (2026-12-30). While the keys belong to
// a confirmation, a play, store or transport request does nothing; otherwise it acts as before.
func TestLPMContentWaitsForTheConfirmation(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	spk := speakerstate.New()
	keys := &confirmingKeys{confirming: atomic.Bool{}}
	log := slog.New(slog.DiscardHandler)

	_ = spk.Select(ctx, "TUNEIN", "", "/station/s6712", "Radio 2", "", "")

	stored, err := spk.StoreCurrentAsPreset("PRESET_2")
	if !stored || err != nil {
		t.Fatalf("stored=%v err=%v", stored, err)
	}

	_ = spk.Select(ctx, "TUNEIN", "", "/station/s6707", "Radio 1", "", "")

	request := func(what byte, n uint32) []byte {
		frame := lpmFrame(lpmModule, lpmContent, binary.BigEndian.AppendUint32(nil, n))
		frame[2] = what

		return frame
	}
	preset1 := func() string {
		presets, _ := spk.Presets(ctx)
		for _, p := range presets {
			if p.Slot == 1 {
				return p.Location
			}
		}

		return ""
	}

	keys.confirming.Store(true)

	before := spk.StatusSnapshot()

	KeyFrames(spk, keys, log, request(lpmContentPlay, 2))
	KeyFrames(spk, keys, log, request(lpmContentStore, 1))
	KeyFrames(spk, keys, log, request(lpmContentTransport, 0))

	if after := spk.StatusSnapshot(); after.Selection != before.Selection || after.PlayStatus != before.PlayStatus {
		t.Fatalf("while confirming: %+v, was %+v", after, before)
	}

	if loc := preset1(); loc != "" {
		t.Fatalf("while confirming, preset 1 stored %q", loc)
	}

	keys.confirming.Store(false)
	KeyFrames(spk, keys, log, request(lpmContentStore, 1))
	KeyFrames(spk, keys, log, request(lpmContentPlay, 2))

	if loc := preset1(); loc != "/station/s6707" {
		t.Fatalf("preset 1 %q, want the store to act with nothing to confirm", loc)
	}

	if after := spk.StatusSnapshot(); after.Selection == before.Selection {
		t.Fatal("preset 2 did not play with nothing to confirm")
	}

	playing := spk.StatusSnapshot().PlayStatus

	KeyFrames(spk, keys, log, request(lpmContentTransport, 0))

	if after := spk.StatusSnapshot(); after.PlayStatus == playing {
		t.Fatalf("STOP left %s with nothing to confirm", playing)
	}
}

// A read of the speaker list asks the processor only while it has none, or once a minute:
// every settings read asked, and with the bar leading a group each ask lined up with a
// stall of the tap that feeds the followers (2026-12-30). A bass module paired later shows
// up on a read after the next ask.
func TestSoundbarReadsAskOncePerMinute(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		link := New(t.TempDir(), "test")
		asks := 0
		send := func(_ string, frame []byte) {
			if frame[1] == lpmSpeakerQuery {
				asks++
			}
		}
		link.send.Store(&send)

		for range 3 {
			if link.Soundbar() != nil {
				t.Fatal("a list before the processor sent one")
			}
		}

		if asks != 3 {
			t.Fatalf("%d asks while no list is known, want one per read", asks)
		}

		none := speaker.Soundbar{BassPaired: false, BassConnected: false, RearsPaired: false, RearsConnected: false}
		link.bar.Store(&none)

		asks = 0

		for range 10 {
			link.Soundbar()
			time.Sleep(time.Second)
		}

		if asks != 0 {
			t.Fatalf("%d asks in ten reads within the minute of the last ask, want none", asks)
		}

		bass := speaker.Soundbar{BassPaired: true, BassConnected: true, RearsPaired: false, RearsConnected: false}
		link.bar.Store(&bass)
		time.Sleep(lpmSpeakerAsk)

		if bar := link.Soundbar(); asks != 1 || !bar.BassPaired {
			t.Fatalf("asks=%d bar=%+v a minute on, want one ask and the bass module", asks, bar)
		}

		for range 10 {
			link.Soundbar()
		}

		if asks != 1 {
			t.Fatalf("%d asks, want ten reads to give one", asks)
		}
	})
}
