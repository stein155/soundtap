// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

// Package lpm is the SoundTouch 300 module's side of its link to the soundbar processor
// (the LPM) on UART0 (ADR 0109): the frame format, the processor's source, volume, keys,
// tone and speakers, and the settings the bar keeps.
package lpm

import (
	"bytes"
	"cmp"
	"context"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"slices"
	"strings"
	"sync/atomic"
	"time"

	"github.com/stein155/soundtap/app/internal/hw"
	"github.com/stein155/soundtap/app/internal/safego"
	"github.com/stein155/soundtap/app/internal/speaker"
	"github.com/stein155/soundtap/app/internal/speakerstate"
)

// The SoundTouch 300's module talks to the soundbar processor (the LPM: DSP, HDMI, the
// bass module, rears, ADAPTiQ, buttons and IR) over UART0. Behaviour read from stock
// A4VServer 27.0.6 and the running bar's stty, never its code:
//
//   - 921600 baud raw, fixed 128-byte frames in both directions.
//
//   - byte 0 = sender<<4 | receiver (the module is 6, the processor 2), byte 1 the
//     opcode, bytes 2-3 two argument bytes, 4..123 the payload zero-padded, and
//     124..127 the XOR of the 31 little-endian words before it.
//
//   - Payload fields are big-endian u32.
//
//   - The processor pings with op 0x01 {_, _, n}; stock answers op 0x02 {0, n+1} to the
//     sender (A4V_IpcServerTask::HandleEchoCmd).
//
//   - The processor also asks for health and status with op 0x11 every ~5 s; stock
//     answers op 0x13 with its version string (SendHealthAndStatusMessage) and sends one
//     unasked at start. The processor's own image counts the requests that go unanswered:
//     after 60 more, one a second, it logs "Pings failed, turning on LEDs of death" and
//     shows the error on the bar's lights, ~1 minute after the first miss (recovery.go).
//     It does not reset the module.
//
//   - Its first op 0x14 is its status (version, uptime, volume at byte 0x30, source at
//     0x2c); stock then asks for tone (0x8b), CEC, HDMI, speakers (0xb3) and timeouts.
//
//   - Op 0xb0 is the processor's volume {level, muted, latency}: the remote and the TV
//     change the volume there, and stock takes it over (SendVolumeMuteToAPServer). The
//     latency is the processor's own, from the module's audio to the speakers (55 ms);
//     the chain meter adds it to the sink (OutputLatency).
//
//   - Op 0x50 from the processor is a source picked on the bar, its remote or the TV
//     ({source}). Stock answers 0x51 {source, 0, 1} and follows it: standby, its own
//     input, or another input it then shows as the product's source.
//
//   - Op 0x05 is a key from the bar's buttons or remote: key at byte 0x10, state at
//     0x14, producer at 0x08 (the remote is 2). The ST300's remote sends one per key, state
//     1, when the key is let go, also after a hold of three seconds, and never a press or a
//     held state (2026-12-30). Stock only counts these for its usage data; what a key does
//     comes as a 0x85 or a 0x50, except in standby (Remote.key). Volume never comes this
//     way either: the processor applies it and reports 0xb0.
//
//   - Op 0x85 is a content request: argument byte 2 says what, the u32 at 4 which one.
//     0 plays preset n, 1 stores the current item as preset n, 3 is transport.
//
//   - Ops 0xd7 (CEC mode) and 0xe9 (auto power down, screensaver) are answers to
//     stock's settings queries. The processor acts on them itself; stock only shows
//     them in its app, so soundtapd only logs them.
//
//   - Op 0xb4 is the speaker list: the bass module at bytes 6-7 (paired, state), the
//     rears at 0x2a-0x2b and 0x4e-0x4f. State 0 or 2 is not connected.
//
//   - Op 0x14 was seen when the source changed, not when soundtapd started, and none of
//     the commands read in stock asks for the source (op 0x08 is a reboot, never a
//     probe). The processor keeps playing while the module restarts, so soundtapd
//     remembers the last source itself. 0xb0 too comes only on a change.
//
// SoundTap selects the module's input when it starts playing, hands the volume to the
// processor the way stock does (0..100, 0 while muted), asks for its speaker list, and
// logs what the processor says. Stock has no power opcode: standby is source 0 through 0x50. SoundTap's own standby
// selects it and waking selects the module's input again; merely going idle does not, as
// that must not switch off a bar that is playing the TV.
const (
	lpmDevice          = "/dev/ttyS0"
	lpmFrameLen        = 128
	lpmModule          = 6
	lpmProcessor       = 2
	lpmEcho            = 0x01
	lpmEchoReply       = 0x02
	lpmHealthAsk       = 0x11
	lpmHealth          = 0x13 // {version string, 23 bytes and a NUL}
	lpmStatus          = 0x14
	lpmVolumeInfo      = 0xb0
	lpmSpeakerList     = 0xb4
	lpmTone            = 0x8a // tone: bass, treble, centre, rear as BE int16
	lpmToneQuery       = 0x8b // answered with 0x8a
	lpmActivate        = 0x50
	lpmActivated       = 0x51 // stock's answer to the processor's 0x50: {source, 0, 1}
	lpmKey             = 0x05
	lpmUpdateDone      = 0x0c // stock U-Boot's `gingeripc 1`: the update attempt is over
	lpmContent         = 0x85
	lpmVolume          = 0xb2 // stock's VolumeCallbackAction: {level 0..100}
	lpmKeyMute         = 0xfe // key stock's SendMute sends in a 0x05 frame to mute the processor
	lpmKeyUnmute       = 0xcd // ... and to lift that mute
	lpmSpeakerQuery    = 0xb3 // answered with the speaker list (0xb4): bass module, rears
	lpmRadioStatus     = 0x86 // the module's network state, which the bar's lamps show
	lpmAudioMode       = 0x8d // stock's SendDSPAudioControls: {mode as BE u16}; the 0x14 status carries it at 0x3f
	lpmCECModeSet      = 0xd8 // stock's SendCECMode: {mode u8}
	lpmCECModeReport   = 0xd7 // the processor's CEC mode at byte 4
	lpmHDMIInputSet    = 0xdb // stock's SendHDMIInputSelection: {button u8}
	lpmHDMIInputReport = 0xda // the processor's HDMI input button at byte 4
	lpmLipSyncSet      = 0x88 // stock's SendAVSyncDelay: {delay in ms as BE u32}; the 0x14 status carries it at 0x48
	// Sources are one enum in both firmwares: 0 STANDBY, 1-6 HDMI_1-6, 7 SIDE_AUX, 8 TV,
	// 9 SHELBY (this module), 10 BLUETOOTH, ... 28 FACTORY_DEFAULT. Stock activates 9 and
	// 0 (A4VServer's network handler), and the processor's HandleSourceActivateFromST
	// treats 0 as standby and refuses 29 and up.
	lpmSourceModule  = 9
	lpmSourceBT      = 10
	lpmSourceStandby = 0
	lpmSourceTV      = 8
	lpmSourceHDMI1   = 1
	lpmSourceADAPTiQ = 11
	lpmSourceCount   = 29
	lpmPayloadMaxLen = lpmFrameLen - 8
	// lpmAddrBits is the width of the receiver in byte 0; the sender is above it.
	lpmAddrBits = 4
	lpmAddrMask = 1<<lpmAddrBits - 1
	// lpmLogHead is how much of an op's first frame is logged.
	lpmLogHead = 24
	// lpmFollowQuiet is how long the playback loop holds back after soundtapd follows a
	// change the processor made.
	lpmFollowQuiet = 2 * time.Second
	// lpmWakeHold is how long after a wake of SoundTap's own an unmuted level from the
	// processor is not taken over: it answers the wake with a level of its own (10 on the
	// ST300, 2026-12-04, within 0-3 s) and that unmuted a speaker left muted at 0.
	// ponytail: a fixed window, the bar's own remote volume within it is missed.
	lpmWakeHold = 5 * time.Second
	// lpmPowerOffUndo is how close before a standby pick a level taken over from the
	// processor is put back: at the remote's power-off the ST300's processor reported 3,
	// then 10, and picked standby a few ms later, and SoundTap kept 10 (2026-12-30).
	// ponytail: a fixed window, a real change this close before a power-off is undone too.
	lpmPowerOffUndo = 100 * time.Millisecond
	// lpmRadioTick is how often radioLoop looks at the radio status, and silenceLoop at the silence.
	lpmRadioTick  = 5 * time.Second
	playPlaying   = "PLAY_STATE"
	playBuffering = "BUFFERING_STATE"
	playStopped   = "STOP_STATE"
)

// SourceProduct is stock's name for an input the processor plays, as the speaker's source.
const SourceProduct = "PRODUCT"

// SourceTV is the processor's TV input, the one a bar that was never told otherwise plays.
const SourceTV = lpmSourceTV

// The speaker's source names the link maps to the processor's inputs, as in the API.
const (
	sourceBluetooth = "BLUETOOTH"
	sourceTV        = "TV"
	sourceHDMI      = "HDMI"
)

func lpmChecksum(f []byte) uint32 {
	var x uint32
	for i := 0; i < lpmFrameLen-4; i += 4 {
		x ^= binary.LittleEndian.Uint32(f[i:])
	}

	return x
}

// lpmAfterRecovery says whether U-Boot ran the power-on recovery (soundtap.recovery=<rc>).
func lpmAfterRecovery(cmdline string) bool {
	return slices.ContainsFunc(strings.Fields(cmdline), func(a string) bool {
		return strings.HasPrefix(a, "soundtap.recovery=")
	})
}

func lpmFrame(dst, op byte, payload []byte) []byte {
	frame := make([]byte, lpmFrameLen)
	frame[0] = lpmModule<<lpmAddrBits | dst&lpmAddrMask
	frame[1] = op
	copy(frame[lpmPayloadAt:lpmPayloadAt+lpmPayloadMaxLen], payload)
	binary.LittleEndian.PutUint32(frame[lpmFrameLen-4:], lpmChecksum(frame))

	return frame
}

// lpmSender is the device that sent frame, from its first byte.
func lpmSender(frame []byte) byte {
	return frame[0] >> lpmAddrBits
}

func lpmValid(f []byte) bool {
	return len(f) == lpmFrameLen && binary.LittleEndian.Uint32(f[lpmFrameLen-4:]) == lpmChecksum(f)
}

// lpmActivateSource is stock's ActivateSource: {source, 0, 0} to the processor.
func lpmActivateSource(source uint32) []byte {
	payload := make([]byte, lpmActivateLen)
	binary.BigEndian.PutUint32(payload, source)

	return lpmFrame(lpmProcessor, lpmActivate, payload)
}

// lpmForModule says whether a frame is valid and addressed to the module. The checksum
// alone also holds for every rotation of a valid frame, and the processor sends equal
// frames one after another (its health asks): after a lost byte the reader took such a
// rotation for a frame, and kept to it while they lasted. A rotation rarely starts with
// a byte for the module; the one that does, at the checksum, reads a health ask as a
// health ask.
func lpmForModule(f []byte) bool {
	return lpmValid(f) && f[0]&lpmAddrMask == lpmModule
}

// lpmIdle is a pause on the line that no frame spans: at 921600 baud a frame takes 1.4 ms,
// and the processor's health asks come seconds apart. lpmReadLen is the most one read
// takes off the tty.
const (
	lpmIdle    = 20 * time.Millisecond
	lpmReadLen = 2 * lpmFrameLen
)

// lpmFrames reads frames off src, sliding one byte at a time past anything that is not a
// frame for the module (lpmForModule), so a start mid-frame resynchronises. A frame ends
// before a pause on the line (lpmIdle, by now when each read returned), so bytes that came
// before one go at once when they make no frame, or when they directly followed a frame:
// sliding into the next frame could stop on a rotation of it, and a rotation that starts
// at the checksum is a valid health ask that, read whole, keeps the reader on it, each ask
// read only when the next one came. A frame split by a held-up reader (or a late push of
// the tty) is kept, unless it came right after another frame: then it is lost, and a
// health ask comes again within a second. skipped gets how many bytes went before each
// frame found after such a loss: a lost or garbled byte on the line.
func lpmFrames(src io.Reader, now func() time.Time, frame func([]byte), skipped func(int)) error {
	line := lpmLine{store: make([]byte, 0, lpmReadLen+lpmFrameLen), frame: frame, skipped: skipped}
	line.buf = line.store
	chunk := make([]byte, lpmReadLen)

	for {
		got, err := src.Read(chunk)
		if got > 0 {
			line.add(chunk[:got], now())
		}

		if err != nil {
			return fmt.Errorf("lpm read: %w", err)
		}
	}
}

// lpmLine is lpmFrames' state between reads.
type lpmLine struct {
	store, buf []byte // buf holds what is not read yet, in store
	idle       []int  // offsets in buf of bytes that came after the line was idle
	afterFrame bool   // buf starts right after a frame, with no pause since
	last       time.Time
	skip       int
	frame      func([]byte)
	skipped    func(int)
}

// add takes the bytes of one read that returned at arrived, and reads the frames they
// complete.
func (l *lpmLine) add(chunk []byte, arrived time.Time) {
	if arrived.Sub(l.last) >= lpmIdle {
		if l.afterFrame {
			l.skip, l.buf = l.skip+len(l.buf), l.buf[:0]
		} else if len(l.buf) > 0 {
			l.idle = append(l.idle, len(l.buf))
		}

		l.afterFrame = false
	}

	l.last = arrived
	l.buf = append(l.buf, chunk...)

	for len(l.buf) >= lpmFrameLen {
		drop := l.next()
		l.buf, l.idle = l.buf[drop:], shiftOffsets(l.idle, drop)
	}

	l.buf = append(l.store[:0], l.buf...)
}

// next reads the frame at the start of buf, or counts what to skip, and says how many
// bytes to drop.
func (l *lpmLine) next() int {
	l.afterFrame = lpmForModule(l.buf[:lpmFrameLen])
	if !l.afterFrame {
		drop := 1
		if len(l.idle) > 0 && l.idle[0] < lpmFrameLen {
			drop = l.idle[0]
		}

		l.skip += drop

		return drop
	}

	if l.skip > 0 {
		l.skipped(l.skip)
	}

	l.frame(bytes.Clone(l.buf[:lpmFrameLen]))
	l.skip = 0

	return lpmFrameLen
}

// shiftOffsets moves offsets into a buffer that lost its first drop bytes, dropping those
// that are no longer past its start.
func shiftOffsets(offsets []int, drop int) []int {
	offsets = slices.DeleteFunc(offsets, func(i int) bool { return i <= drop })
	for i := range offsets {
		offsets[i] -= drop
	}

	return offsets
}

// Keys is the confirmation of a waiting request (ADR 0055) that the processor's keys can
// give: the SoundTouch 300 has no buttons of its own, so its remote is the only way there.
type Keys interface {
	// Waiting says whether a request waits for a confirmation. The processor's keys then
	// do nothing else.
	Waiting() bool
	// Confirm confirms the waiting request, and reports whether one waited: key was held
	// on the remote until the processor stored it as a preset (0x85), the one sign of a
	// hold the processor gives.
	Confirm(key string) bool
}

// Run opens the link and keeps it until ctx ends: it answers the processor, follows the
// source, volume and keys it reports into spk and keys, and selects the module's input
// when spk plays.
func (l *Link) Run(ctx context.Context, spk *speakerstate.Speaker, keys Keys, log *slog.Logger) {
	err := exec.CommandContext(ctx, "busybox", "stty", "-F", lpmDevice, "921600", "raw", "-echo").Run()
	if err != nil {
		log.Error("lpm serial setup", "err", err)

		return
	}

	tty, err := os.OpenFile(lpmDevice, os.O_RDWR, 0)
	if err != nil {
		log.Error("lpm open", "err", err)

		return
	}

	// The tty stays open after ctx ends: the reader answers the processor's health and echo
	// until the process exits, so a restart of soundtapd leaves it unanswered only for the
	// new one's start, not for the old one's shutdown too.
	sess := &session{
		l:      l,
		spk:    spk,
		log:    log,
		remote: NewRemote(spk, keys, log),
		base:   time.Now(),
		act:    newActivation(),
	}
	sess.send = func(what string, frame []byte) {
		log.Debug("lpm send", "what", what, "frame", hex.EncodeToString(frame))

		sess.writing.Store(sess.mono())

		_, err := tty.Write(frame)

		sess.writing.Store(0)

		if err != nil {
			log.Error("lpm "+what, "err", err)
		}
	}
	sess.start(ctx)

	queue := make(chan []byte, lpmQueue)
	keyQueue := make(chan []byte, lpmKeyQueue)

	safego.Go("lpmAlive", func() { keepAlive(lpmAlivePath, log, func() string { return sess.stuck(ctx) }) })
	safego.Go("lpmSilence", func() { sess.silenceLoop(ctx) })
	safego.Go("lpmRadio", func() { sess.radioLoop(ctx) })
	safego.Go("lpmHandler", func() { sess.handle(ctx, queue, keyQueue) })
	safego.Go("lpmReader", func() {
		err := lpmFrames(tty, time.Now, func(frame []byte) { sess.read(ctx, frame, queue, keyQueue) },
			func(n int) { log.Warn("lpm reader skipped bytes", "bytes", n) })

		sess.readerDone.Store(true)

		log.Error("lpm read", "err", err)
	})
	sess.followPlayback(ctx)
}

// session is one run of the link: what the module knows of the processor while it talks
// to it. Its methods take the run's context.
type session struct {
	l      *Link
	spk    *speakerstate.Speaker
	log    *slog.Logger
	remote *Remote // the key queue's frames; the handler's alone
	send   func(what string, frame []byte)

	// fromLPM is the level just taken over from the processor: that one change is not
	// sent back.
	fromLPM atomic.Int64
	// barMute is the processor's own mute, as far as the module knows it.
	barMute atomic.Int32

	// bar is the source the processor plays as far as we know (-1 unknown); external the
	// last input it picked itself, which waking into PRODUCT selects again. quiet holds the
	// playback loop back while soundtapd follows a change the processor made, so the
	// standby or wake it causes is not sent back as a new request.
	// a 2 s window, not a causal link; a per-change token if it ever misfires.
	bar, external atomic.Int64
	quiet         atomic.Int64
	wakeHold      atomic.Int64 // until when volumeInfo takes over no unmuted level (lpmWakeHold)
	radioResend   atomic.Bool
	// base is when this run began, with its monotonic reading: the times below are mono()
	// values against it (0 for never), so a step of the wall clock (restore_clock, then
	// NTP) cannot make a talking processor look silent. lastFrame is when the processor
	// last said anything, silenceBeat silenceLoop's last turn, writing the start of the write
	// to the tty in progress.
	base        time.Time
	lastFrame   atomic.Int64
	silenceBeat atomic.Int64
	writing     atomic.Int64
	// readerDone is set once the reader stopped: the silence is then the module's own.
	readerDone atomic.Bool
	// seen holds the ops whose first frame was logged; the handler's alone.
	seen map[byte]bool
	// followedAt is when volumeInfo last took over a level (a mono() value, 0 for none),
	// followedVolume and followedMuted the speaker's level and mute before it, put back by
	// a standby pick within lpmPowerOffUndo; the handler's alone.
	followedAt     int64
	followedVolume int
	followedMuted  bool
	// silent is whether the last check found the processor silent, and rebootTried whether
	// this run tried rebootBar; silenceLoop's alone.
	silent      bool
	rebootTried bool
	// refused is whether the last check found the processor refusing the module's source
	// (activation.refused); silenceLoop's alone.
	refused bool
	// act is the last activation and the processor's answers to it.
	act *activation
	// dropping is whether the reader is dropping frames for a busy handler; the reader's alone.
	dropping bool
}

// mono is now as a time against s.base; never 0.
func (s *session) mono() int64 {
	return int64(time.Since(s.base)) + 1
}

// since is how long ago t, a mono() value, was; 0 counts as s.base.
func (s *session) since(t int64) time.Duration {
	return time.Since(s.base) - time.Duration(max(t, 1)-1)
}

// start sets the session up before the reader runs: the volume hand-over, the saved
// choices and input, and the module's first messages to the processor.
func (s *session) start(ctx context.Context) {
	link, spk := s.l, s.spk
	s.fromLPM.Store(-1)
	spk.OnVolume(s.volumeChanged)

	for _, c := range []*Choice{link.AudioModes, link.CECModes, link.HDMIInputs} {
		c.Load()
	}

	link.loadLipSync()

	send := s.send
	link.send.Store(&send)
	// The recovery combo puts the processor in update mode and it says nothing until told
	// the attempt is over; stock U-Boot does that, ours does not.
	if b, _ := os.ReadFile("/proc/cmdline"); lpmAfterRecovery(string(b)) {
		s.send("update done", lpmFrame(lpmProcessor, lpmUpdateDone, nil))
	}

	s.send("health", lpmHealthAnswer(lpmProcessor, "SoundTap "+link.version))
	link.ask("speaker query", lpmSpeakerQuery)
	// Tone too: otherwise only a 0x14 status asks for it, and after a boot the processor
	// may send none, so the app's first tone read failed with "has not answered yet".
	link.ask("tone query", lpmToneQuery)

	s.bar.Store(-1)
	s.external.Store(lpmSourceTV)

	// The app's pick of an input: one the owner made on this speaker.
	pick := func(source uint32) { s.pick(speaker.WithOrigin(ctx, "web", ""), source) }
	link.pick.Store(&pick)
	// Before the reader starts, so nothing goes to the processor: it is already playing this.
	if source, ok := link.SavedInput(); ok {
		s.bar.Store(int64(source))
		s.external.Store(int64(source))
		_ = spk.Select(ctx, SourceProduct, "", "", lpmSourceName(source), "", "")
		s.log.Info("lpm input from before the restart", "source", source, "name", lpmSourceName(source))
	}
}

// volumeChanged hands a volume change on the speaker to the processor once it owns the
// volume.
func (s *session) volumeChanged(level int) {
	if !s.l.ownsVolume.Load() {
		return
	}

	if frame := lpmMuteFrame(s.spk.StatusSnapshot().Muted, &s.barMute); frame != nil {
		s.send("mute", frame)
	}

	if lpmForwardVolume(level, &s.fromLPM) {
		s.send("volume", lpmSetVolume(level))
	}
}

func (s *session) remember(source uint32) {
	err := s.l.SaveSource(source)
	if err != nil {
		s.log.Warn("lpm remember source", "err", err)
	}
}

// activate selects source on the processor, unless it plays it already.
func (s *session) activate(why string, source uint32) {
	if s.bar.Swap(int64(source)) != int64(source) {
		s.remember(source)
		s.send(why, lpmActivateSource(source))
		s.act.sent(source, s.mono())
		s.log.Info("lpm activate source", "why", why, "source", source)
	}
}

// follow makes the speaker follow a source the processor plays.
func (s *session) follow(ctx context.Context, source uint32) {
	spk := s.spk
	s.quiet.Store(time.Now().Add(lpmFollowQuiet).UnixNano())
	s.bar.Store(int64(source))
	s.remember(source)
	// The processor switched: an earlier refusal says nothing about the source it plays now.
	s.act.reset()

	status := spk.StatusSnapshot()

	switch source {
	case lpmSourceStandby:
		_ = spk.EnterStandby(ctx)
	case lpmSourceBT:
		// The bar's own Bluetooth input is the module's: SoundTap's Bluetooth plays it,
		// and selecting it wakes the speaker as the BLUETOOTH key does on the other models.
		if status.Source != sourceBluetooth {
			spk.ApplyKeyFrom(followOrigin(ctx), sourceBluetooth)
		}
	case lpmSourceModule:
		if status.Source == SourceProduct {
			_ = spk.ReleaseSource(ctx, SourceProduct)
			status.Standby = true
		}

		if status.Standby {
			spk.ApplyKeyFrom(followOrigin(ctx), "POWER")
		}
	default:
		if source != lpmSourceADAPTiQ { // waking must not start a calibration again
			s.external.Store(int64(source))
		}

		_ = spk.Select(ctx, SourceProduct, "", "", lpmSourceName(source), "", "")
	}
}

// followOrigin names what made the bar switch: the app's pick, or "lpm" for a switch the
// processor reports on its own (its remote, its buttons, the TV).
func followOrigin(ctx context.Context) string {
	return cmp.Or(speaker.OriginOf(ctx).Name, "lpm")
}

// pick switches the bar to one of the processor's own inputs, as its remote does.
func (s *session) pick(ctx context.Context, source uint32) {
	s.bar.Store(-1)
	s.activate("app", source)
	s.follow(ctx, source)
}

// silenceLoop runs checkSilence every lpmRadioTick and stamps silenceBeat after each, apart
// from radioLoop, whose Wi-Fi reads (iw, the speaker's lock) may take a while without
// the link being hung.
func (s *session) silenceLoop(ctx context.Context) {
	for {
		s.checkSilence(ctx)
		s.silenceBeat.Store(s.mono())

		select {
		case <-ctx.Done():
			return
		case <-time.After(lpmRadioTick):
		}
	}
}

// radioLoop keeps the processor told what the module's network is.
func (s *session) radioLoop(ctx context.Context) {
	radio := &lpmRadio{
		mhz:  func() int { return wifiMHz(ctx) },
		wifi: func() hw.Link { return hw.ReadLink(func() bool { return s.spk.StatusSnapshot().IP != "" }) },
		eth0: speakerstate.Eth0,
		send: s.send,
	}

	for {
		if frame, news := radio.tick(time.Now(), s.radioResend.Swap(false)); news {
			s.log.Info("lpm radio status", "mhz", binary.BigEndian.Uint32(frame[4:]), "net", frame[12])
		}

		select {
		case <-ctx.Done():
			return
		case <-time.After(lpmRadioTick):
		}
	}
}

// checkSilence resends the health message while the processor is quiet and logs the
// silence once. A processor silent for lpmGiveUp since it last talked or this run began,
// health messages and all, gave the module up; then the bar is rebooted, as far as
// rebootBar's mark allows, once per run. It keeps in s.silent whether the processor was
// found silent.
func (s *session) checkSilence(ctx context.Context) {
	// After its own reset the processor waits for the module's health message and
	// asks for nothing; stock sends one at start, and a processor that rebooted
	// later never got another. So while it is quiet, tell it again.
	last := s.lastFrame.Load()
	quiet := s.since(last)

	if last == 0 || quiet > lpmSilence {
		s.send("health", lpmHealthAnswer(lpmProcessor, "SoundTap "+s.l.version))
	}

	if last != 0 && quiet > lpmSilence && !s.silent {
		s.log.Warn("lpm processor silent", "since", time.Now().Add(-quiet).UTC().Format(time.RFC3339))
	}

	s.silent = quiet > lpmSilence

	if quiet > lpmGiveUp && !s.rebootTried && !s.readerDone.Load() {
		s.rebootTried = true
		s.l.rebootBar(s.log, "processor gave up on the module", quiet, last != 0, s.send)
	}

	s.checkRefused(ctx)
}

// checkRefused flags in /api/health a processor that took the module's last source without
// switching to it (activation.refused), and while the speaker plays reboots the bar the
// way stock ends an update, within the once per run checkSilence keeps too.
func (s *session) checkRefused(ctx context.Context) {
	refused := s.act.refused(s.since)
	if refused != s.refused {
		s.refused = refused
		s.l.problem(refused)

		if refused {
			s.log.Warn("lpm processor refused the module's source: status 0 and no switch", "after", lpmSettle)
		}
	}

	if !refused || s.readerDone.Load() {
		return
	}

	status := s.spk.StatusSnapshot()
	if !mayRebootRefused(refused, lpmPlaysOwn(&status), s.l.bootConfirmed(), s.rebootTried) {
		return
	}

	s.rebootTried = true
	// What plays, for after the reboot (resume); synced before the frame goes out.
	if s.l.ResumeAfterReboot {
		s.l.saveResume(ctx, s.spk, s.act.trace(), s.act.unheard(s.since), s.log)
	}

	if s.l.rebootBar(s.log, lpmRefusedWhy, 0, true, s.send) {
		return
	}

	err := s.l.dropResume()
	if err != nil {
		s.log.Warn("lpm resume intent", "err", err)
	}
}

// lpmPlaysOwn says whether the speaker plays a source of its own, which the module's input
// carries: not in standby, not one of the processor's inputs (PRODUCT).
func lpmPlaysOwn(status *speakerstate.StatusSnapshot) bool {
	return !status.Standby && status.Source != SourceProduct &&
		(status.PlayStatus == playPlaying || status.PlayStatus == playBuffering)
}

// read is the reader's own part of a frame: it answers the processor's health and echo
// asks at once, behind nothing playback holds, and queues the frame for handle. A full
// queue drops it, as the processor must never wait for the module's other work. Key frames
// go to a queue of their own, lpmKeyQueue deep, so a release is not lost behind a busy
// handler; only a handler stuck through that many keys loses one. Content requests (0x85)
// share it, so a key and its request are handled in the order the processor sent them.
func (s *session) read(ctx context.Context, frame []byte, queue, keys chan<- []byte) {
	s.lastFrame.Store(s.mono())

	switch frame[1] {
	case lpmEcho:
		s.send("echo", lpmEchoAnswer(frame))
	case lpmHealthAsk:
		s.send("health", lpmHealthAnswer(lpmSender(frame), "SoundTap "+s.l.version))
	default:
	}

	if ctx.Err() != nil {
		return
	}

	target := queue
	if frame[1] == lpmKey || frame[1] == lpmContent {
		target = keys
	}

	select {
	case target <- frame:
		s.dropping = false
	default:
		if !s.dropping {
			s.log.Warn("lpm handler busy; dropping frames", "op", frame[1])
		}

		s.dropping = true
	}
}

// handle takes the queued frames until ctx ends.
func (s *session) handle(ctx context.Context, queue, keys <-chan []byte) {
	for {
		select {
		case <-ctx.Done():
			return
		case frame := <-queue:
			s.frame(ctx, frame)
		case frame := <-keys:
			s.frame(ctx, frame)
		}
	}
}

// lpmStuckWrite is how long one write to the tty may take before the link counts as hung.
const lpmStuckWrite = 10 * time.Second

// stuck says why the link can no longer answer the processor, or "" while it can: its
// reader stopped after the processor talked, a write to the tty hangs, or silenceLoop
// stopped turning before ctx ended.
// keepAlive stops the heartbeat then, and init.d restarts soundtapd.
func (s *session) stuck(ctx context.Context) string {
	switch writing := s.writing.Load(); {
	case s.readerDone.Load() && s.lastFrame.Load() != 0:
		// Only a reader that heard the processor in this run: a tty that fails from the
		// start (EIO) would otherwise get every run killed, forever.
		return "reader stopped"
	case writing != 0 && s.since(writing) > lpmStuckWrite:
		return "tty write hangs"
	case ctx.Err() == nil && s.since(s.silenceBeat.Load()) > 3*lpmRadioTick:
		return "silence loop stopped"
	default:
		return ""
	}
}

// frame handles one frame from the processor.
func (s *session) frame(ctx context.Context, frame []byte) {
	link := s.l
	// The bar keeps the level it already plays at: SoundTap takes it over from the
	// next 0xb0 rather than pushing its own, which after an install or a reboot could
	// be far louder than what the room was listening to. Stock sends no 0xb2 here
	// either (strace 2026-11-06).
	back := lpmSender(frame) == lpmProcessor && !link.ownsVolume.Swap(true) && s.answered()

	// Echo and health were answered by read.
	switch frame[1] {
	case lpmStatus:
		s.status(frame)
	case lpmCECModeReport:
		link.CECModes.report(uint32(frame[4]))
	case lpmHDMIInputReport:
		link.HDMIInputs.report(uint32(frame[4]))
	case lpmActivate:
		s.picked(ctx, frame)
	case lpmActivated:
		s.activated(frame)
	case lpmKey, lpmContent:
		s.remote.Frame(frame)
	case lpmVolumeInfo:
		link.noteOutputLatency(frame, s.log)
		s.volumeInfo(ctx, frame)
	case lpmTone:
		tone := lpmToneOf(frame)
		link.now.Store(&tone)
		s.log.Info("lpm tone", "tone", tone)
	case lpmSpeakerList:
		bar := lpmSpeakers(frame)
		link.bar.Store(&bar)
		s.log.Info("lpm speakers", "bar", bar)
	default:
		// Logged below, as every op is.
	}

	s.logFrame(frame)

	// After the frame's own work: a key or a pick in the first frame comes first.
	if back {
		safego.Go("lpmResume", func() { s.resume(ctx) })
	}
}

// logFrame logs the first frame of each op, and every frame at debug.
func (s *session) logFrame(frame []byte) {
	if s.seen == nil {
		s.seen = map[byte]bool{}
	}

	if !s.seen[frame[1]] {
		s.seen[frame[1]] = true
		s.log.Info("lpm first frame", "op", frame[1], "hdr", frame[0], "head", hex.EncodeToString(frame[:lpmLogHead]))
	}

	s.log.Debug("lpm frame", "op", frame[1], "frame", hex.EncodeToString(frame))
}

// status takes a 0x14 status: the processor (re)started, or its source changed.
func (s *session) status(frame []byte) {
	s.radioResend.Store(true) // the processor (re)started: tell it again

	src := binary.BigEndian.Uint32(frame[0x2c:])
	s.log.Debug("lpm status source", "source", src)
	// Only remembered, never followed: a status is no user action, and it can be stale.
	// Following the first one woke the speaker into its preset (2026-11-30), and on
	// 2026-11-07 it put one back in standby. What a user picks comes as 0x50.
	if src < lpmSourceCount {
		s.bar.Store(int64(src))
	}

	s.l.statusMode(frame)
	s.send("tone query", lpmFrame(lpmProcessor, lpmToneQuery, nil))
}

// picked takes a 0x50: a source picked on the bar, its remote or the TV.
func (s *session) picked(ctx context.Context, frame []byte) {
	src := binary.BigEndian.Uint32(frame[lpmPayloadAt:])
	payload := make([]byte, lpmActivateLen)
	binary.BigEndian.PutUint32(payload, src)
	binary.BigEndian.PutUint32(payload[8:], 1)
	s.send("activated", lpmFrame(lpmSender(frame), lpmActivated, payload))

	if src < lpmSourceCount {
		s.log.Info("lpm picked a source", "source", src, "name", lpmSourceName(src))

		if src == lpmSourceStandby {
			s.undoFollow(ctx)
		}

		s.follow(ctx, src)
	}
}

// undoFollow puts back the level and mute from before a level volumeInfo took over within
// lpmPowerOffUndo: the processor's level on its way to standby, not the owner's.
func (s *session) undoFollow(ctx context.Context) {
	at := s.followedAt
	s.followedAt = 0

	if at == 0 || s.since(at) >= lpmPowerOffUndo {
		return
	}

	s.log.Info("lpm level undone before standby", "volume", s.followedVolume, "muted", s.followedMuted)
	s.fromLPM.Store(int64(s.followedVolume)) // not sent back: the processor goes to standby
	_ = s.spk.SetUnmutedVolume(speaker.WithOrigin(ctx, "lpm", ""), s.followedVolume)
	s.fromLPM.Store(-1)

	if s.followedMuted {
		s.spk.MarkMuted("lpm")
	}
}

// activated takes a 0x51: the processor's answer to an activation, with its status word.
func (s *session) activated(frame []byte) {
	src := binary.BigEndian.Uint32(frame[lpmPayloadAt:])
	status := binary.BigEndian.Uint32(frame[lpmPayloadAt+2*lpmWord:])
	s.act.answer(src, status)
	s.log.Info("lpm processor activated", "source", src, "status", status)
}

// volumeInfo takes a 0xb0: the bar's remote or the TV changed the volume or the mute, and
// SoundTap follows. The processor keeps the level while muted and does the muting itself.
//
// In standby SoundTap only notes the processor's mute. The processor answers SoundTap's
// own standby with a level of its own, unmuted: the ST300 read volume 10, unmuted, after
// every standby, its owner's 21 and its mute gone (2026-12-03). The wake hands SoundTap's
// level back to the processor (followPlayback).
func (s *session) volumeInfo(ctx context.Context, frame []byte) {
	level, muted := lpmVolumeOf(frame)
	status := s.spk.StatusSnapshot()

	switch {
	case muted:
		s.barMute.Store(barMuted)

		if !status.Standby {
			s.spk.MarkMuted("lpm")
		}
	case level <= lpmVolumeMax:
		s.barMute.Store(barUnmuted)

		if status.Standby || (level == status.Output() && !status.Muted) {
			break
		}

		if time.Now().UnixNano() < s.wakeHold.Load() {
			// The wake hold: SoundTap's level goes back to the processor, which would
			// play its own level while SoundTap shows another.
			s.volumeChanged(status.Output())

			break
		}

		// The window runs from the last level taken over; the level and mute to put back are
		// the ones from before the first level of the run.
		if s.followedAt == 0 || s.since(s.followedAt) >= lpmPowerOffUndo {
			s.followedVolume, s.followedMuted = status.Volume, status.Muted
		}

		s.followedAt = s.mono()

		s.fromLPM.Store(int64(level))
		// The processor plays it unmuted, also a lower level.
		_ = s.spk.SetUnmutedVolume(speaker.WithOrigin(ctx, "lpm", ""), level)
	default:
		// Outside the processor's scale: not a level to follow.
	}
}

// sendPower selects source on the processor for a power change of the speaker's own. On a
// wake the processor's answer must not take over its level (volumeInfo), and it is handed
// the speaker's own level and mute.
//
//nolint:revive // flag-parameter: standby is the speaker's state, the data this acts on
func (s *session) sendPower(source uint32, standby bool) {
	// Always sent, as for playback: a stale status may have left bar saying the processor
	// is there already.
	s.bar.Store(-1)

	if !standby {
		s.wakeHold.Store(time.Now().Add(lpmWakeHold).UnixNano())
	}

	s.activate("power", source)

	// The processor's level from its standby was not taken over (volumeInfo).
	if !standby {
		s.volumeChanged(s.spk.StatusSnapshot().Output())
	}
}

// followPlayback selects the processor's input for the speaker's standby, wake and
// playback until ctx ends.
func (s *session) followPlayback(ctx context.Context) {
	spk := s.spk
	playing := false

	wasStandby := spk.StatusSnapshot().Standby
	for {
		changed := spk.Changed()
		status := spk.StatusSnapshot()

		own := time.Now().UnixNano() >= s.quiet.Load()
		if source, ok := lpmPowerSource(wasStandby, status.Standby); ok && own {
			if source == lpmSourceModule && status.Source == SourceProduct {
				source = uint32(s.external.Load()) //nolint:gosec // a source below lpmSourceCount
			}

			s.sendPower(source, status.Standby)
		}

		wasStandby = status.Standby

		now := lpmPlaysOwn(&status)
		if now && !playing && own {
			// Always sent, not only when bar says another input plays. bar is a guess that
			// the processor's status frames also write, and on 2026-11-06 a radio started
			// while the bar played TV sent nothing, so the owner had to switch by remote.
			// Only the start of playback sends it, so a bar already on this input gets one
			// extra activation, which the processor answers with 0x51.
			s.bar.Store(-1)
			s.activate("play", lpmModuleInput(status.Source))
		}

		playing = now

		select {
		case <-ctx.Done():
			return
		case <-changed:
		}
	}
}
