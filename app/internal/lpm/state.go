// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package lpm

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/stein155/soundtap/app/internal/atomicjson"
	"github.com/stein155/soundtap/app/internal/clocksync"
	"github.com/stein155/soundtap/app/internal/speaker"
)

// Link is the module's side of the link to the soundbar processor, and what it knows of
// the bar.
type Link struct {
	sourcePath string // the source the bar last played, across a restart of the module
	choiceDir  string // each choice's last value
	rebootPath string // the last bar reboot soundtapd sent (rebootMark)
	resumePath string // what played before the refusal path's bar reboot (resumeIntent)
	// clockSynced says whether NTP has set the clock in this boot (clocksync.Synced), and
	// removeFile removes a file (os.Remove): test seams.
	clockSynced func() bool
	removeFile  func(string) error
	// alarmClockWait is how long an alarm that rang waits for NTP (lpmAlarmClockWait).
	alarmClockWait time.Duration
	// quietUntil is until when MixerLevel keeps the mixer silent after a resume, in Unix ns.
	quietUntil atomic.Int64
	version    string // the app version the module reports to the processor
	// persistentPath is init.d's mark that /mnt/nv is the flash, not the tmpfs fallback.
	persistentPath string
	// ramLog is the log on tmpfs, and bootLog where init keeps its tail (saveLog).
	ramLog, bootLog string

	// The processor's latest speaker list and tone, nil until it has sent them. send,
	// once the link is open, writes a frame to it; the settings page asks for a fresh list
	// or tone and reads the one it has, so the next read sees the answer. barAsked is when
	// a read last asked for the list (Soundbar).
	bar      atomic.Pointer[speaker.Soundbar]
	now      atomic.Pointer[speaker.Tone]
	send     atomic.Pointer[func(what string, frame []byte)]
	barMu    sync.Mutex
	barAsked time.Time
	// pick switches the bar to one of the processor's own inputs, as its remote does.
	pick atomic.Pointer[func(source uint32)]
	// ownsVolume is set once the processor has answered (MixerLevel).
	ownsVolume atomic.Bool
	// alive is set by the processor's first frame: before that nothing is sent to it.
	alive atomic.Bool
	// outputLatency is how long the processor takes from the module's audio to the
	// speakers, in ms, as its 0xb0 reports it; 0 until one has.
	outputLatency atomic.Int32
	// lipSync is the delay the bar's audio waits for the picture, in ms plus one; 0 while
	// neither a status nor the saved file has said.
	lipSync atomic.Int32
	// lipSyncMu orders the saves of lipSync; lipSyncSaved is what the file holds, plus one.
	lipSyncMu    sync.Mutex
	lipSyncSaved int32

	// BootConfirmed says whether this boot is confirmed to U-Boot; nil counts as not. A
	// bar reboot for a refused source waits for it (checkRefused).
	BootConfirmed func() bool
	// Problem reports whether the processor refuses the module's source, for /api/health;
	// nil reports nothing.
	Problem func(refused bool)
	// ResumeAfterReboot plays what played again after the refusal path's bar reboot
	// (resume): the SoundTouch 300's alone, not the Lifestyle 600/650's, which shares
	// this link but was never tested with it.
	ResumeAfterReboot bool
	// Alarms is the alarm clock, which goes on across the refusal path's bar reboot; nil
	// for none.
	Alarms Alarms
	// Sleep is the sleep timer, which goes on across that reboot too; nil for none.
	Sleep SleepTimer

	// AudioModes: the 0x14 status carries it at 0x3f; 0 there is "unspecified".
	AudioModes *Choice
	// CECModes: stock's CECSelectModes, reported in 0xd7 at byte 4.
	CECModes *Choice
	// HDMIInputs: stock's HDMIInputSelection, the remote's source button that picks the
	// bar's HDMI input, reported in 0xda at byte 4.
	HDMIInputs *Choice
}

// Alarms is the alarm clock's side of the refusal path's bar reboot (web.Server). The run is
// the alarm clock's own: the link keeps it in the intent and hands it back unread.
type Alarms interface {
	// AlarmRun is the alarm that rings now, for the intent; nil when none does.
	AlarmRun(ctx context.Context) json.RawMessage
	// ResumeAlarm goes on with run after the reboot. replay starts what played again and
	// says whether it did; the alarm sets its volume before it and wakes with its tone
	// when replay could not.
	ResumeAlarm(ctx context.Context, run json.RawMessage, replay func() bool)
	// MissedAlarms lets the alarms go off whose time came since, while the bar rebooted.
	// rang is the run of the alarm that rang then, nil for none: it is not one of them.
	MissedAlarms(ctx context.Context, since time.Time, rang json.RawMessage)
}

// SleepTimer is the sleep timer's side of the refusal path's bar reboot (web.Server): the
// timer lives in memory, and what the reboot plays again would otherwise play on all night.
type SleepTimer interface {
	// SleepLeft is the timer that runs: the minutes it was set for and what is left of it;
	// 0 minutes when none runs.
	SleepLeft() (int, time.Duration)
	// ResumeSleep sets the timer of minutes again with left to go.
	ResumeSleep(minutes int, left time.Duration)
}

// New is the link of a module whose state lives in home (/mnt/nv/soundtap on a speaker):
// bar-source, the source the bar last played, and one file per choice. The processor
// reports a choice only when it changes or on a status, and a bar in standby sends neither,
// so after a restart of the module the app would otherwise have nothing to show until the
// bar woke.
func New(home, version string) *Link {
	link := &Link{
		sourcePath:  filepath.Join(home, "bar-source"),
		choiceDir:   home,
		rebootPath:  filepath.Join(home, "lpm-reboot"),
		resumePath:  filepath.Join(home, "lpm-resume"),
		clockSynced: clocksync.Synced,
		removeFile:  os.Remove,

		alarmClockWait: lpmAlarmClockWait,
		version:        version,

		persistentPath: "/run/soundtap/persistent-storage",
		ramLog:         "/tmp/soundtap.log",
		bootLog:        filepath.Join(home, "current-boot.log"),
	}
	link.AudioModes = &Choice{
		link: link, what: "audio mode", op: lpmAudioMode, wide: true, file: "bar-audio-mode",
		values: map[string]uint8{
			"direct": audioModeDirect, "normal": audioModeNormal, "dialog": audioModeDialog, "night": audioModeNight,
		},
	}
	link.CECModes = &Choice{
		link: link, what: "CEC mode", op: lpmCECModeSet, wide: false, file: "bar-cec-mode",
		values: map[string]uint8{
			"off": cecModeOff, "on": cecModeOn, "alternate": cecModeAlternate, "fine": cecModeFine,
		},
	}
	link.HDMIInputs = &Choice{
		link: link, what: "HDMI input button", op: lpmHDMIInputSet, wide: false, file: "bar-hdmi-input",
		values: map[string]uint8{"none": hdmiButtonNone, "1": hdmiButton1, "2": hdmiButton2, "3": hdmiButton3},
	}

	return link
}

// Stock's protobuf enum numbers for the choices.
const (
	audioModeDirect  = 1
	audioModeNormal  = 2
	audioModeDialog  = 3
	audioModeNight   = 4
	cecModeOff       = 0
	cecModeOn        = 1
	cecModeAlternate = 2
	cecModeFine      = 3
	hdmiButtonNone   = 0
	hdmiButton1      = 1
	hdmiButton2      = 2
	hdmiButton3      = 3
)

// stateFileMode is the mode of the files the link keeps its state in.
const stateFileMode = 0o644

// errNotAnswered is a setting asked for before the soundbar has answered.
var errNotAnswered = errors.New("the soundbar has not answered yet")

// errNotAnsweredLPM is errNotAnswered for an action that names the link.
var errNotAnsweredLPM = errors.New("lpm: the soundbar has not answered yet")

// errInputUnavailable is an input pick the link cannot make.
var errInputUnavailable = errors.New("lpm: input unavailable")

// errUnknown is a choice's value by a name it does not have; the message goes on to
// name the choice and the value.
var errUnknown = errors.New("unknown")

// errLipSyncRange is a lip-sync delay outside what the app offers.
var errLipSyncRange = fmt.Errorf("lip-sync delay must be 0 to %d ms", LipSyncMax)

// errLevel is a tone level outside the range the processor reported; the message goes on
// to name the level and the range.
var errLevel = errors.New("level")

// lpmSpeakerAsk is how often a read of the speaker list asks the processor for a fresh one.
// Every read of the settings asked: with the bar leading a group, each ask lined up with
// a stall of the multiroom tap of up to 736 ms, and the followers lost their sound
// (2026-12-30). A bass module or rears paired or switched on later show up on a read after
// the next ask, a minute after the last one at most.
const lpmSpeakerAsk = time.Minute

// Soundbar returns the speaker list the processor last sent, nil until it has, and asks
// for a fresh one when it has none or its last ask is lpmSpeakerAsk old.
func (l *Link) Soundbar() *speaker.Soundbar {
	bar := l.bar.Load()

	l.barMu.Lock()

	ask := bar == nil || time.Since(l.barAsked) >= lpmSpeakerAsk
	if ask {
		l.barAsked = time.Now()
	}
	l.barMu.Unlock()

	if ask {
		l.ask("speaker query", lpmSpeakerQuery)
	}

	return bar
}

// SaveSource remembers the bar's source. Only a change reaches the NAND.
func (l *Link) SaveSource(source uint32) error {
	value := []byte(strconv.Itoa(int(source)) + "\n")

	old, err := os.ReadFile(l.sourcePath)
	if err == nil && bytes.Equal(old, value) {
		return nil
	}

	err = atomicjson.WriteFile(l.sourcePath, value, stateFileMode)
	if err != nil {
		return fmt.Errorf("lpm save source: %w", err)
	}

	return nil
}

// SavedInput is the processor's own input the bar was playing before the module
// restarted. Standby and the module's input need nothing: SoundTap starts idle anyway.
// ADAPTiQ does not last, so it never comes back.
func (l *Link) SavedInput() (uint32, bool) {
	raw, err := os.ReadFile(l.sourcePath)
	if err != nil {
		return 0, false
	}

	saved, err := strconv.Atoi(strings.TrimSpace(string(raw)))
	if err != nil || saved <= lpmSourceStandby || saved >= lpmSourceCount ||
		saved == lpmSourceModule || saved == lpmSourceBT || saved == lpmSourceADAPTiQ {
		return 0, false
	}

	return uint32(saved), true
}

// lpmPowerSource is the source to select when SoundTap's standby changes: standby on
// entering it, the module's input on leaving it.
func lpmPowerSource(wasStandby, standby bool) (uint32, bool) {
	switch {
	case standby && !wasStandby:
		return lpmSourceStandby, true
	case !standby && wasStandby:
		return lpmSourceModule, true
	default:
		return 0, false
	}
}

// Choice is a soundbar setting the processor keeps as one small number: stock's audio
// mode, CEC mode and so on. Values are stock's protobuf enum numbers.
type Choice struct {
	link   *Link
	what   string
	op     byte // the frame that sets it
	wide   bool // the value goes out as a BE u16 (audio mode), else as one byte
	values map[string]uint8
	file   string        // under the link's home: the last value, for a restart in standby
	cur    atomic.Uint32 // value+1 as last reported or sent; 0 until then
	// saveMu orders the saves; saved is value+1 as the file holds it, 0 when unknown or
	// when its last save failed, so the next report of the value saves it again.
	saveMu sync.Mutex
	saved  uint32
}

// Keep makes the value called name current and saves it, as a report of the processor
// does. A name outside the choice's values is ignored.
func (c *Choice) Keep(name string) {
	if n, ok := c.values[name]; ok {
		c.setCurrent(uint32(n))
	}
}

// Load takes the saved value back after a restart, until the processor reports one.
func (c *Choice) Load() {
	raw, err := os.ReadFile(filepath.Join(c.link.choiceDir, c.file))
	if err != nil {
		return
	}

	saved, err := strconv.ParseUint(strings.TrimSpace(string(raw)), 10, 32)
	if err == nil {
		c.saveMu.Lock()
		c.saved = uint32(saved) + 1 // already on the NAND: no write back
		c.saveMu.Unlock()
		c.report(uint32(saved))
	}
}

// Get is the current value's name, or "" while unknown.
func (c *Choice) Get() string {
	cur := c.cur.Load()
	for name, n := range c.values {
		if uint32(n)+1 == cur {
			return name
		}
	}

	return ""
}

// Set sends one of values. The processor confirms it later; until then it reads as sent.
func (c *Choice) Set(name string) error {
	value, ok := c.values[name]
	if !ok {
		return fmt.Errorf("%w %s %q", errUnknown, c.what, name)
	}

	send := c.link.send.Load()
	if send == nil || !c.link.alive.Load() {
		return errNotAnswered
	}

	payload := []byte{value}
	if c.wide {
		payload = binary.BigEndian.AppendUint16(nil, uint16(value))
	}

	(*send)(c.what, lpmFrame(lpmProcessor, c.op, payload))
	c.setCurrent(uint32(value))

	return nil
}

// report keeps a value the processor sent; anything outside values is ignored.
func (c *Choice) report(v uint32) {
	for _, n := range c.values {
		if uint32(n) == v {
			c.setCurrent(v)

			return
		}
	}
}

// setCurrent makes v current and saves it; only a value the file does not hold yet
// reaches the NAND. A failed save is tried again on the next report of the value, and
// the saves run one at a time, so the file ends with the value set last.
func (c *Choice) setCurrent(value uint32) {
	c.saveMu.Lock()
	defer c.saveMu.Unlock()

	c.cur.Store(value + 1)

	if c.saved == value+1 {
		return
	}

	path, text := filepath.Join(c.link.choiceDir, c.file), []byte(strconv.Itoa(int(value))+"\n")

	err := atomicjson.WriteFile(path, text, stateFileMode)
	if err != nil {
		c.saved = 0
		slog.Warn("lpm save "+c.what, "comp", "lpm", "err", err)

		return
	}

	c.saved = value + 1
}

// LipSyncMax is the most the app offers. A4VServer holds no range (the processor
// clamps); widen it once the bar shows a larger delay taking effect.
const LipSyncMax = 300

// LipSync is the delay the bar's audio waits for the picture, in ms, and whether a status
// has said yet.
func (l *Link) LipSync() (int, bool) {
	v := l.lipSync.Load()

	return int(v) - 1, v > 0
}

// OutputLatency is how much later than the module's DAC the bar's speakers sound, as the
// processor last reported it: 55 ms on the ST300 (2026-12-11). The processor reports it
// only with a volume change and at its own start, so a module that restarted on its own
// takes lpmLatencyDefault until the next report. Zero on every speaker without a
// soundbar processor. Stock forwards the same report to its multiroom server as the
// product's output latency (A4VServer's APControlMsgOutputLatencyEvent).
func (l *Link) OutputLatency() time.Duration {
	ms := l.outputLatency.Load()
	if ms == 0 && l.alive.Load() {
		ms = lpmLatencyDefault
	}

	return time.Duration(ms) * time.Millisecond
}

// SetLipSync sends the delay the bar's audio waits for the picture.
func (l *Link) SetLipSync(delay int) error {
	if delay < 0 || delay > LipSyncMax {
		return errLipSyncRange
	}

	send := l.send.Load()
	if send == nil || !l.alive.Load() {
		return errNotAnswered
	}

	(*send)("lip-sync", lpmFrame(lpmProcessor, lpmLipSyncSet, binary.BigEndian.AppendUint32(nil, uint32(delay))))
	l.keepLipSync(int32(delay))

	return nil
}

// lipSyncFile is the lip-sync delay last known, in ms: the processor reports it only in a
// status, which comes when its source changes, not when the module starts.
const lipSyncFile = "bar-lip-sync"

// Tone asks the processor for its tone and returns the one it last sent, nil until it has.
func (l *Link) Tone() *speaker.Tone {
	l.ask("tone query", lpmToneQuery)

	return l.now.Load()
}

// SetTone sends the levels once each lies within the range the processor reported.
func (l *Link) SetTone(bass, treble, centre, rear int) error {
	now, send := l.now.Load(), l.send.Load()
	if now == nil || send == nil {
		return errNotAnswered
	}

	levels := [lpmToneControls]int{bass, treble, centre, rear}
	for i, c := range []speaker.ToneControl{now.Bass, now.Treble, now.Centre, now.Rear} {
		if c.Max <= c.Min || levels[i] < c.Min || levels[i] > c.Max {
			return fmt.Errorf("%w %d is outside what the soundbar allows (%d to %d)", errLevel, levels[i], c.Min, c.Max)
		}
	}

	(*send)("tone", lpmToneFrame(levels))

	return nil
}

// StartADAPTiQ switches the bar to its ADAPTiQ source. The processor runs the calibration
// itself and picks the previous source when it is done, as its own remote's start does.
func (l *Link) StartADAPTiQ() error {
	pick := l.pick.Load()
	if pick == nil {
		return errNotAnsweredLPM
	}

	(*pick)(lpmSourceADAPTiQ)

	return nil
}

// lpmModuleInput is the processor input the module's audio plays on: its Bluetooth input
// while SoundTap plays Bluetooth, so the bar shows that, the module's input otherwise.
func lpmModuleInput(source string) uint32 {
	if source == sourceBluetooth {
		return lpmSourceBT
	}

	return lpmSourceModule
}

// PickInput is the app's pick of a user source on the ST300: TV, Bluetooth, or HDMI, which
// picks the input the remote's HDMI button is assigned to (HDMI 1 while none is), as that button does.
func (l *Link) PickInput(source string) error {
	pick := l.pick.Load()
	if pick == nil {
		return errInputUnavailable
	}

	switch source {
	case sourceTV:
		(*pick)(lpmSourceTV)
	case sourceBluetooth:
		(*pick)(lpmSourceBT)
	case sourceHDMI:
		input := uint32(lpmSourceHDMI1)
		if v := l.HDMIInputs.values[l.HDMIInputs.Get()]; v > 0 {
			input = uint32(v)
		}

		(*pick)(input)
	default:
		return errInputUnavailable
	}

	return nil
}

// loadLipSync takes the saved delay back after a restart, until a status reports one.
func (l *Link) loadLipSync() {
	raw, err := os.ReadFile(filepath.Join(l.choiceDir, lipSyncFile))
	if err != nil {
		return
	}

	saved, err := strconv.ParseUint(strings.TrimSpace(string(raw)), 10, 16)
	if err != nil {
		return
	}

	l.lipSyncMu.Lock()
	defer l.lipSyncMu.Unlock()

	l.lipSyncSaved = int32(saved) + 1 // already on the NAND: no write back
	l.lipSync.CompareAndSwap(0, int32(saved)+1)
}

// keepLipSync makes delay current and saves it when the file holds another value.
func (l *Link) keepLipSync(delay int32) {
	l.lipSyncMu.Lock()
	defer l.lipSyncMu.Unlock()

	l.lipSync.Store(delay + 1)

	if l.lipSyncSaved == delay+1 {
		return
	}

	path, text := filepath.Join(l.choiceDir, lipSyncFile), []byte(strconv.Itoa(int(delay))+"\n")

	err := atomicjson.WriteFile(path, text, stateFileMode)
	if err != nil {
		l.lipSyncSaved = 0

		slog.Warn("lpm save lip-sync", "comp", "lpm", "err", err)

		return
	}

	l.lipSyncSaved = delay + 1
}

func (l *Link) ask(what string, op byte) {
	if send := l.send.Load(); send != nil {
		(*send)(what, lpmFrame(lpmProcessor, op, nil))
	}
}

// statusMode keeps the audio mode and lip-sync delay a 0x14 status reports.
func (l *Link) statusMode(status []byte) {
	l.keepLipSync(int32(binary.BigEndian.Uint16(status[0x48:])))
	l.AudioModes.report(uint32(status[0x3f]))
}

// noteOutputLatency takes the latency of a 0xb0. A report of 0 is not taken: the
// processor's answer to a standby carried 0, with a level of its own, while every report
// during playback carried 55.
func (l *Link) noteOutputLatency(frame []byte, log *slog.Logger) {
	latency := lpmLatencyOf(frame)
	if latency == 0 || latency > lpmLatencyMax {
		return
	}

	if l.outputLatency.Swap(int32(latency)) != int32(latency) {
		log.Info("lpm output latency", "ms", latency)
	}
}

func (l *Link) bootConfirmed() bool { return l.BootConfirmed != nil && l.BootConfirmed() }

func (l *Link) problem(refused bool) {
	if l.Problem != nil {
		l.Problem(refused)
	}
}
