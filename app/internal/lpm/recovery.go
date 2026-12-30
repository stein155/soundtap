// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package lpm

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"os"
	"strconv"
	"sync"
	"syscall"
	"time"

	"github.com/stein155/soundtap/app/internal/atomicjson"
	"github.com/stein155/soundtap/app/internal/oplock"
	"github.com/stein155/soundtap/app/internal/safego"
	"github.com/stein155/soundtap/app/internal/safehttp"
	"github.com/stein155/soundtap/app/internal/speaker"
	"github.com/stein155/soundtap/app/internal/speakerstate"
)

// The processor is the module's watchdog. It asks for health (0x11) every ~5 s; after a
// missed answer it asks again every second, and after 60 more misses (~60-65 s in all) it
// gives the module up: it sets the orange lamps and ignores every health message from then
// on (stock ginger.bin 1.16.7: the "toast" state). Only a reset of the processor, a power
// cycle of the bar, or the power microcontroller's module power-on report (0xa4) brings it
// back. Stock never gets there, as a small dedicated process answers, and the module is
// rebooted when that process dies.
const (
	// lpmReboot is stock's SendRebootRequest (A4VServer 0x8d918): op 0x08, no payload. The
	// processor takes it as a reboot of the whole bar: it resets itself, and its power-up
	// powers the module afresh, so the module cold-boots too (W41 rounds 3 and 4).
	lpmReboot = 0x08
	// lpmRebootEvery is how often soundtapd may send lpmReboot, across boots.
	lpmRebootEvery = time.Hour
	// lpmPowerReport is the power microcontroller's module power report to the processor:
	// payload byte 1 (frame byte 5) is 1 for on. On "on" the processor arms its watchdog
	// afresh. Stock's module never sends it; BenchRearm does, for a bench test only.
	lpmPowerReport = 0xa4
	// lpmAliveEvery is how often the link writes lpmAlivePath.
	lpmAliveEvery = 5 * time.Second
	// lpmQueue is how many frames wait for the handler before the reader drops them, and
	// lpmKeyQueue how many key frames (a press and its release are two) and content requests.
	lpmQueue    = 64
	lpmKeyQueue = 1024
	// rebootMarkMode is the reboot mark's file mode.
	rebootMarkMode = 0o644
)

// lpmAlivePath is the heartbeat init.d/soundtap watches on the ST300: a counter the link
// writes every lpmAliveEvery while it can still answer the processor (session.stuck). A
// soundtapd that stops counting is killed and started again well within the processor's
// ~60 s.
const lpmAlivePath = "/run/soundtap/lpm.alive"

// rebootMark is the persistent record of the last lpmReboot, written (and synced) before
// the frame goes out, so the next boot can tell what happened.
type rebootMark struct {
	Sent     time.Time `json:"sent"`
	Why      string    `json:"why,omitempty"` // what made soundtapd send it (rebootBar)
	Silent   string    `json:"silent"`        // how long the processor had been silent
	Talked   bool      `json:"talked"`        // whether it had talked in that run
	Answered bool      `json:"answered"`      // whether it answered after the reboot
}

// allows says whether another lpmReboot may go out at now: never while the last one has
// not brought the processor back (another reboot is another cold boot, and maybe the TV
// switching on over HDMI-CEC, each boot), and not within lpmRebootEvery of it. A clock
// behind the mark reads as within it. An unanswered mark blocks every later reboot until
// the processor answers again, which in practice takes the owner powering the bar off and
// on (or removing /mnt/nv/soundtap/lpm-reboot by hand).
func (m rebootMark) allows(now time.Time) bool {
	if m.Sent.IsZero() {
		return true
	}

	return m.Answered && now.Sub(m.Sent) >= lpmRebootEvery
}

// loadRebootMark reads the mark; a missing one is the zero mark. A corrupt one is moved
// aside and comes back as an error, as an unreadable one does: no reboot on a guess.
func (l *Link) loadRebootMark() (rebootMark, error) {
	var mark rebootMark

	err := atomicjson.Load(l.rebootPath, &mark)
	if err != nil {
		return mark, fmt.Errorf("lpm reboot mark: %w", err)
	}

	return mark, nil
}

// rebootBar sends lpmReboot when the mark allows it and no firmware operation runs, after
// the mark is on disk. why says what made soundtapd want it, for the log and the mark. It
// says whether it sent it.
func (l *Link) rebootBar(
	log *slog.Logger, why string, silent time.Duration, talked bool, send func(string, []byte),
) bool {
	now := time.Now()

	// On a volatile /mnt/nv the mark would not outlive the reboot it records, and a
	// processor that stays silent would get one every boot.
	_, err := os.Stat(l.persistentPath)
	if err != nil {
		log.Error("lpm " + why + "; not rebooting the bar: /mnt/nv is not persistent")

		return false
	}

	// A reboot of the bar power-cycles the module: never in the middle of an install, an
	// upload or a reset, which hold this lock while they write.
	var operation oplock.Lock
	if !operation.TryLock() {
		log.Error("lpm " + why + "; not rebooting the bar: a firmware operation is running")

		return false
	}
	defer operation.Unlock()

	mark, err := l.loadRebootMark()
	if err != nil {
		log.Error("lpm "+why+"; not rebooting the bar", "err", err)

		return false
	}

	if !mark.allows(now) {
		log.Error("lpm "+why+"; not rebooting the bar again",
			"last", mark.Sent.UTC().Format(time.RFC3339), "answered", mark.Answered)

		return false
	}

	mark = rebootMark{Sent: now, Why: why, Silent: silent.Round(time.Second).String(), Talked: talked}

	// The log before the mark: a mark on disk with no reboot after it would block every
	// later one, and the save may take a while.
	log.Error("lpm "+why+"; rebooting the bar", "silent", mark.Silent, "talked", talked)
	l.saveLog(log)

	err = atomicjson.Write(l.rebootPath, mark, rebootMarkMode)
	if err != nil {
		log.Error("lpm "+why+"; not rebooting the bar after all", "err", err)

		return false
	}

	send("reboot", lpmFrame(lpmProcessor, lpmReboot, nil))

	return true
}

// The init script keeps the last lpmLogKeep bytes of the RAM log as current-boot.log every
// 15 minutes (save-log), which the next boot rotates into previous-boot.log. A bar reboot
// cuts the module's power, so rebootBar keeps them itself first: the 2026-12-23 reboots
// left logs that ended 2 to 14 minutes before them, without the silence that caused them.
const (
	lpmLogKeep = 32 << 10
	// lpmLogWait is how long rebootBar waits for the save: one that hangs on the flash must
	// not hold back the reboot, nor silenceLoop past stuck's limit.
	lpmLogWait = 5 * time.Second
	// lpmLogDrain lets the line that announces the reboot reach the file first: soundtapd's
	// log goes through a FIFO, logger and syslogd (ADR 0066).
	lpmLogDrain = 300 * time.Millisecond
)

// saveLog writes the tail of the RAM log to bootLog, synced, waiting at most lpmLogWait. The
// directory is soundtapd's own, so it needs no root (ADR 0066); a save of init's at the same
// time writes a temporary file of its own, and either result keeps the reboot's cause.
func (l *Link) saveLog(log *slog.Logger) {
	done := make(chan error, 1)

	safego.Go("lpmSaveLog", func() {
		time.Sleep(lpmLogDrain)

		done <- copyTail(l.ramLog, l.bootLog, lpmLogKeep)
	})

	select {
	case err := <-done:
		if err != nil {
			log.Warn("lpm log save", "err", err)
		}
	case <-time.After(lpmLogWait):
		log.Warn("lpm log save", "err", "still writing after "+lpmLogWait.String())
	}
}

// copyTail atomically replaces dst with the last keep bytes of src. syslogd renames a full
// log to src.0 and starts an empty one: right after that most of the tail comes from src.0.
// It copies src as it was when opened (a line written since waits for the next save), and
// src must be a regular file.
func copyTail(src, dst string, keep int64) error {
	file, err := os.Open(src)
	if err != nil {
		return fmt.Errorf("lpm log: %w", err)
	}
	defer file.Close()

	live, err := tailReader(file, keep)
	if err != nil {
		return err
	}

	var tail io.Reader = live

	// Non-blocking, and tailReader takes only a regular file: a FIFO would wait for a writer.
	old, oldErr := os.OpenFile(src+".0", os.O_RDONLY|syscall.O_NONBLOCK, 0)
	if oldErr == nil {
		defer old.Close()

		oldTail, tailErr := tailReader(old, keep-live.N)
		if tailErr == nil {
			tail = io.MultiReader(oldTail, live)
		}
	}

	err = atomicjson.WriteStream(dst, rebootMarkMode, func(w io.Writer) error {
		_, copyErr := io.Copy(w, tail)

		return copyErr //nolint:wrapcheck // WriteStream wraps it
	})
	if err != nil {
		return fmt.Errorf("lpm log: %w", err)
	}

	return nil
}

// errNotRegular is a log that is not a regular file, such as a FIFO.
var errNotRegular = errors.New("not a regular file")

// tailReader reads the last keep bytes of file, at most; N is how many there are.
func tailReader(file *os.File, keep int64) (*io.LimitedReader, error) {
	info, err := file.Stat()
	if err != nil {
		return nil, fmt.Errorf("lpm log: %w", err)
	}

	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("lpm log: %s: %w", file.Name(), errNotRegular)
	}

	_, err = file.Seek(max(info.Size()-keep, 0), io.SeekStart)
	if err != nil {
		return nil, fmt.Errorf("lpm log: %w", err)
	}

	return &io.LimitedReader{R: file, N: min(info.Size(), keep)}, nil
}

// markAnswered notes in the mark that the processor answered after the last lpmReboot. It
// says whether it did: the processor is back after that reboot.
func (l *Link) markAnswered(log *slog.Logger) bool {
	mark, err := l.loadRebootMark()
	if err != nil || mark.Sent.IsZero() || mark.Answered {
		return false
	}

	mark.Answered = true

	err = atomicjson.Write(l.rebootPath, mark, rebootMarkMode)
	if err != nil {
		log.Warn("lpm reboot mark", "err", err)

		return false
	}

	log.Info("lpm processor back after the bar reboot", "sent", mark.Sent.UTC().Format(time.RFC3339), "why", mark.Why)

	return true
}

// errLinkClosed is BenchRearm's error before the link runs, or on a speaker without one.
var errLinkClosed = errors.New("lpm link not open")

// BenchRearm sends the processor what its power microcontroller sends when the module's
// power comes on (0xa4, byte 5 = 1), then the module's health message: on the processor
// that arms its watchdog afresh, which might bring back one that gave the module up,
// without a reboot. Unverified and not stock behaviour: the processor may refuse it from
// the module's address. Only for an owner-approved bench test, through the alpha image's
// loopback debug port.
func (l *Link) BenchRearm(log *slog.Logger) error {
	send := l.send.Load()
	if send == nil {
		return errLinkClosed
	}

	log.Warn("lpm bench rearm: sending 0xa4 power on, then health")
	(*send)("bench rearm", lpmFrame(lpmProcessor, lpmPowerReport, []byte{0, 1}))
	(*send)("health", lpmHealthAnswer(lpmProcessor, "SoundTap "+l.version))

	return nil
}

// keepAlive counts up in path every lpmAliveEvery for as long as stuck says nothing,
// until the process ends: a run whose link can no longer answer stops counting, and
// init.d kills it.
func keepAlive(path string, log *slog.Logger, stuck func() string) {
	count, stopped := 0, ""

	for {
		why := stuck()
		if why == "" {
			count++

			err := os.WriteFile(path, []byte(strconv.Itoa(count)+"\n"), rebootMarkMode)
			if err != nil && count == 1 {
				log.Warn("lpm heartbeat", "err", err)
			}
		} else if why != stopped {
			log.Error("lpm heartbeat stopped", "why", why)
		}

		stopped = why

		time.Sleep(lpmAliveEvery)
	}
}

// The processor answers each activation (0x50) from the module with 0x51 {source, 0,
// status}. A working ST300 answered status 1 and then 3 for every wake and play
// (2026-12-18). On the silent first boot after Bose's updater had installed SoundTap it
// answered status 0 for every one and nothing after it, and played nothing of the
// module's, though it kept answering health and echo. The likely cause is the update state
// that Bose's updater leaves the processor in: stock always ends an update with lpmReboot,
// SoundTap's installer reboots only the module. Until the next reset of the processor
// (its standby did it each time) it does not switch.
const (
	// lpmStatusRefused is the status word of a 0x51 for a source the processor did not switch to.
	lpmStatusRefused = 0
	// lpmSettle is how long after an activation the processor has to report a status other
	// than lpmStatusRefused. The working bar's 1 and 3 came within the same capture second.
	// ponytail: read from one round; raise it if a slow but working bar ever gets flagged.
	lpmSettle = 10 * time.Second
	// lpmTraceMax bounds activation.statuses: a processor that keeps answering adds nothing.
	lpmTraceMax = 64
	// lpmRefusedWhy is rebootBar's why for a refused source.
	lpmRefusedWhy = "processor refused the module's source (0x51 status 0)"
)

// RefusedWarning is /api/health's warning while the processor refuses the module's source.
// It starts the same way in every build, for the bench scripts to look for.
const RefusedWarning = "soundbar refuses SoundTap's input: the processor answered status 0 " +
	"and did not switch (likely left in its update state); the next standby or a bar reboot clears it"

// activation is the last source the module asked the processor for, and what it answered.
type activation struct {
	mu       sync.Mutex
	source   uint32
	sentAt   int64  // session.mono() of the 0x50; 0 for none
	answered bool   // a 0x51 for source came
	switched bool   // one of them had a status other than lpmStatusRefused
	statuses string // the status words of those answers, for the log after a reboot (trace)
}

func newActivation() *activation {
	return &activation{}
}

// sent starts over for an activation of source sent at.
func (a *activation) sent(source uint32, at int64) {
	a.mu.Lock()
	defer a.mu.Unlock()

	a.source, a.sentAt, a.answered, a.switched, a.statuses = source, at, false, false, ""
}

// answer takes a 0x51 from the processor.
func (a *activation) answer(source, status uint32) {
	a.mu.Lock()
	defer a.mu.Unlock()

	if a.sentAt == 0 || source != a.source {
		return
	}

	a.answered = true
	a.switched = a.switched || status != lpmStatusRefused

	if len(a.statuses) < lpmTraceMax {
		a.statuses += " " + strconv.FormatUint(uint64(status), 10)
	}
}

// trace is the last activation and its answers' status words, as "source 9 status 0 0".
func (a *activation) trace() string {
	a.mu.Lock()
	defer a.mu.Unlock()

	return "source " + strconv.FormatUint(uint64(a.source), 10) + " status" + a.statuses
}

// unheard is how long ago the last activation went out: once it is refused, nothing that
// played since was heard. age is as for refused.
func (a *activation) unheard(age func(int64) time.Duration) time.Duration {
	a.mu.Lock()
	defer a.mu.Unlock()

	if a.sentAt == 0 {
		return 0
	}

	return age(a.sentAt)
}

// reset forgets the last activation: the processor switched by itself (session.follow).
func (a *activation) reset() { a.sent(lpmSourceStandby, 0) }

// refused says whether the processor took the last activation of one of the module's own
// sources (its input or Bluetooth) without switching to it: it answered, every answer said
// status 0, and lpmSettle has passed since. age is how long ago a session.mono() time was.
// Another source (standby, TV, HDMI) or no answer at all is never a refusal: a silent
// processor is checkSilence's.
func (a *activation) refused(age func(int64) time.Duration) bool {
	a.mu.Lock()
	defer a.mu.Unlock()

	own := a.source == lpmSourceModule || a.source == lpmSourceBT

	return a.sentAt != 0 && own && a.answered && !a.switched && age(a.sentAt) >= lpmSettle
}

// mayRebootRefused says whether a refused source is worth the one bar reboot of this run:
// the speaker plays a source of its own (not standby, not one of the processor's inputs),
// the boot is confirmed, as a reboot before that counts towards U-Boot's rollback, and
// neither path tried rebootBar yet in this run.
func mayRebootRefused(refused, playing, bootConfirmed, tried bool) bool {
	return refused && playing && bootConfirmed && !tried
}

// The bar reboot for a refused source power-cycles the module too, and the bar comes back
// in standby: what played is gone, and on 2026-12-19 the owner had to start the preset
// again. So the refusal path writes what plays to resumePath just before the reboot, and
// the run that sees the processor back (markAnswered) plays it once more, unless the owner
// did something meanwhile that shows: something plays, or the volume moved. A user action
// that shows neither is missed, and gets one resume nobody asked for.
const (
	// lpmResumeWithin is how old the intent may be when the processor is back.
	lpmResumeWithin = 3 * time.Minute
	// lpmResumeTick is how often resume looks whether NTP has set the clock: the clock
	// restored at boot is up to 15 minutes behind until then, and an age means nothing.
	lpmResumeTick = time.Second
	// lpmResumeQuiet is how long the mixer stays silent after a resume: the wake hold, in
	// which the processor's own level from its standby is answered with the speaker's, and
	// a second more.
	// ponytail: a fixed window, not the processor's confirmation; the first second or so of
	// the station is lost, which buffering mostly covers.
	lpmResumeQuiet = lpmWakeHold + time.Second
	// lpmAlarmClockWait is how long an alarm that rang waits for NTP before it goes on
	// without: a speaker without internet never gets a clock, and that is when the alarm's
	// station is silent too and its tone has to wake.
	lpmAlarmClockWait = time.Minute
)

// resumeIntent is what played when the refusal path rebooted the bar, and the processor's
// answers before it, which the next boot logs: the support archive does not keep the log
// of the boot the reboot ended.
type resumeIntent struct {
	At       time.Time `json:"at"`
	Slot     int       `json:"slot,omitempty"` // the preset key that started it; 0 for none
	Source   string    `json:"source,omitempty"`
	Location string    `json:"location,omitempty"`
	Name     string    `json:"name,omitempty"`
	Art      string    `json:"art,omitempty"`
	// Podcast is the episode when a podcast played, and Position how far it was: its
	// location is only the file.
	Podcast  speaker.Podcast `json:"podcast,omitzero"`
	Position time.Duration   `json:"position,omitempty"`
	Volume   int             `json:"volume"`
	Answers  string          `json:"answers,omitempty"` // the 0x51 statuses (activation.trace)
	// Alarm is the alarm that rang, as the alarm clock wrote it (Alarms.AlarmRun).
	Alarm json.RawMessage `json:"alarm,omitempty"`
	// SleepMinutes is the sleep timer that ran, as it was set, and SleepLeft what was left
	// of it at At; 0 minutes for none (SleepTimer.SleepLeft).
	SleepMinutes int           `json:"sleepMinutes,omitempty"`
	SleepLeft    time.Duration `json:"sleepLeft,omitempty"`
}

// sleepLeft is what is left at now of the sleep timer that ran at the reboot, and whether
// one ran.
func (i *resumeIntent) sleepLeft(now time.Time) (time.Duration, bool) {
	return i.SleepLeft - now.Sub(i.At), i.SleepMinutes > 0
}

// replayable says whether the intent names something resume can start again: a preset, a
// podcast, or a station or media server item by its location.
func (i *resumeIntent) replayable() bool {
	return i.Slot > 0 || i.Podcast.Feed != "" || (i.Location != "" && (i.Source == "TUNEIN" || i.Source == "UPNP"))
}

// saveResume writes what spk plays now as the intent, synced, for after the bar reboot. A
// podcast's place is set back by unheard, the time it played into a processor that refused it.
func (l *Link) saveResume(
	ctx context.Context, spk *speakerstate.Speaker, answers string, unheard time.Duration, log *slog.Logger,
) {
	intent := resumeIntent{
		At:     time.Now(),
		Volume: spk.StatusSnapshot().Volume, Answers: answers,
	}

	// NowPlaying only fails on an ended context.
	playing, err := spk.NowPlaying(ctx)
	if err == nil {
		intent.Source, intent.Location = playing.Source, playing.Location
		intent.Name, intent.Art = playing.Station, playing.Art
		intent.Slot = spk.SelectedSlot()
		intent.Podcast = playing.Podcast

		// The episode and its place come from one read: an episode that changed since
		// NowPlaying must not get the place of the one before it.
		if played := spk.Podcast(); played.Track != nil {
			intent.Podcast = speaker.Podcast{Feed: played.Track.Feed, Episode: played.Track.Episode}
			intent.Position = max(0, played.Position-unheard)
		}
	}

	if l.Alarms != nil {
		intent.Alarm = l.Alarms.AlarmRun(ctx)
	}

	if l.Sleep != nil {
		intent.SleepMinutes, intent.SleepLeft = l.Sleep.SleepLeft()
	}

	err = atomicjson.Write(l.resumePath, intent, rebootMarkMode)
	if err != nil {
		log.Warn("lpm resume intent", "err", err)
	}
}

// dropResume removes the intent: the reboot did not go out, resume takes it, or a run
// that ended before its resume left it.
func (l *Link) dropResume() error {
	err := l.removeFile(l.resumePath)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("lpm resume intent: %w", err)
	}

	return nil
}

// errNoIntent is takeResume's error when no intent is there.
var errNoIntent = errors.New("no resume intent")

// takeResume reads the intent and removes it. Only an intent that was there, read whole and
// removed comes back: one that stays on disk could play again. A corrupt one is moved aside
// (atomicjson.Load) and one without a time is removed, and neither plays.
func (l *Link) takeResume() (resumeIntent, error) {
	var intent resumeIntent

	loadErr := atomicjson.Load(l.resumePath, &intent)

	err := l.dropResume()
	if err == nil {
		err = loadErr
	}

	if err == nil && intent.At.IsZero() {
		err = errNoIntent
	}

	return intent, err
}

// lpmResumeMarkGap is how long after the intent the refusal path's reboot mark may be
// written: the two are written one after the other.
const lpmResumeMarkGap = time.Minute

// resumeNothing is resumeSkip's answer for an intent that names nothing to replay.
const resumeNothing = "nothing to replay"

// resumeStale says why the intent counts no more, or "" when it does: the reboot the
// processor is back from is not the refusal path's that wrote it, or it is older than
// lpmResumeWithin (or ahead of the clock).
func resumeStale(intent *resumeIntent, mark *rebootMark, now time.Time) string {
	switch age, gap := now.Sub(intent.At), mark.Sent.Sub(intent.At); {
	case mark.Why != lpmRefusedWhy || gap < 0 || gap > lpmResumeMarkGap:
		return "not after the refusal reboot"
	case age < 0 || age >= lpmResumeWithin:
		return "too old: " + age.Round(time.Second).String()
	default:
		return ""
	}
}

// resumeSkip says why the intent must not be played now, or "" when it may: it is stale
// (resumeStale), the speaker plays something or an input of the processor, it names nothing
// to replay, or the volume is not the one it played at. An alarm that rang plays at any
// volume: the level the settings file kept is up to ten seconds behind an alarm that turns
// itself up, and the alarm sets its own again (Alarms.ResumeAlarm).
func resumeSkip(
	intent *resumeIntent, mark *rebootMark, status *speakerstate.StatusSnapshot, now time.Time,
) string {
	switch stale := resumeStale(intent, mark, now); {
	case stale != "":
		return stale
	case status.Source == SourceProduct || (!status.Standby && status.PlayStatus != playStopped):
		return "something plays"
	case !intent.replayable():
		return resumeNothing
	case status.Volume != intent.Volume && len(intent.Alarm) == 0:
		return "volume changed"
	default:
		return ""
	}
}

// answered takes the processor's first answer in this run: it says whether the processor is
// back after a bar reboot (markAnswered). Otherwise an intent still on disk was left by a
// run that ended before its resume, and goes.
func (s *session) answered() bool {
	s.log.Info("lpm answered; volume handed to the processor")
	s.l.alive.Store(true)

	if s.l.markAnswered(s.log) {
		return true
	}

	err := s.l.dropResume()
	if err != nil {
		s.log.Warn("lpm resume intent", "err", err)
	}

	return false
}

// resume plays the intent the refusal path left, once, on the SoundTouch 300 only: it
// removes the file first, waits for NTP to set the clock, and then plays it unless
// resumeSkip says otherwise or a firmware operation runs.
func (s *session) resume(ctx context.Context) {
	if !s.l.ResumeAfterReboot {
		return
	}

	intent, err := s.l.takeResume()
	if err != nil {
		if !errors.Is(err, errNoIntent) {
			s.log.Warn("lpm not resuming after the bar reboot", "err", err)
		}

		return
	}

	s.log.Info("lpm resume intent from before the bar reboot", "at", intent.At.UTC().Format(time.RFC3339),
		"answers", intent.Answers, "slot", intent.Slot, "source", intent.Source, "volume", intent.Volume)

	synced, goOn := s.awaitClock(ctx, &intent)
	if !goOn {
		return
	}

	mark, err := s.l.loadRebootMark()
	if err != nil {
		s.log.Warn("lpm not resuming after the bar reboot", "err", err)

		return
	}

	if !synced {
		// No clock to measure the intent's age with: it counts as written at this boot.
		late := time.Since(mark.Sent)
		intent.At, mark.Sent = intent.At.Add(late), mark.Sent.Add(late)
	}

	s.play(ctx, &intent, &mark)

	// An alarm due while the bar rebooted goes off now, whatever became of what played.
	if synced && s.l.Alarms != nil && resumeStale(&intent, &mark, time.Now()) == "" {
		s.l.Alarms.MissedAlarms(ctx, intent.At, intent.Alarm)
	}
}

// awaitClock waits for NTP to set the clock for as long as the intent may: lpmResumeWithin,
// or alarmClockWait when an alarm rang. It says whether the clock is set, and whether to go
// on: without a clock only an alarm does. Its intent may then be older than it looks, from a
// bar that stayed without power; an alarm that rings then is the lesser harm.
func (s *session) awaitClock(ctx context.Context, intent *resumeIntent) (bool, bool) {
	alarm, within := len(intent.Alarm) > 0 && s.l.Alarms != nil, lpmResumeWithin
	if alarm {
		within = s.l.alarmClockWait
	}

	if s.waitForClock(ctx, within) {
		return true, true
	}

	if ctx.Err() != nil {
		return false, false
	}

	if alarm {
		s.log.Warn("lpm the clock was not set; the alarm goes on without it")

		return false, true
	}

	s.log.Info("lpm not resuming after the bar reboot", "why", "the clock was not set")

	return false, false
}

// waitForClock waits until NTP has set the clock, at most within. It says whether the clock
// is set.
func (s *session) waitForClock(ctx context.Context, within time.Duration) bool {
	for wait := time.Now(); !s.l.clockSynced(); {
		if time.Since(wait) >= within {
			return false
		}

		select {
		case <-ctx.Done():
			return false
		case <-time.After(lpmResumeTick):
		}
	}

	return true
}

// play plays the intent while it holds the operation lock, so no install starts under it.
// An alarm that rang goes on as one: the alarm clock sets its volume, has the intent
// replayed and wakes with its tone when that did not play, so also when the intent names
// nothing to replay. Only a stale intent or an owner who plays something ends the alarm.
func (s *session) play(ctx context.Context, intent *resumeIntent, mark *rebootMark) {
	var operation oplock.Lock
	if !operation.TryLock() {
		s.log.Info("lpm not resuming after the bar reboot", "why", "a firmware operation is running")

		return
	}
	defer operation.Unlock()

	// The sleep timer would have turned the speaker off meanwhile, and the alarm with it.
	if left, ran := intent.sleepLeft(time.Now()); ran && left <= 0 {
		s.log.Info("lpm not resuming after the bar reboot", "why", "the sleep timer ran out")

		return
	}

	if len(intent.Alarm) == 0 || s.l.Alarms == nil {
		s.replay(ctx, intent, mark)

		return
	}

	status := s.spk.StatusSnapshot()
	if why := resumeSkip(intent, mark, &status, time.Now()); why != "" && why != resumeNothing {
		s.log.Info("lpm not resuming after the bar reboot", "why", why, "alarm", true)

		return
	}

	s.l.Alarms.ResumeAlarm(ctx, intent.Alarm, func() bool { return s.replay(ctx, intent, mark) })
}

// replay starts what the intent names and says whether it did. Before the speaker changes,
// the processor gets the speaker's level, and the mixer stays silent for lpmResumeQuiet: a
// processor still at a level of its own from its standby cannot sound louder than the
// speaker says while the wake hands it the speaker's level. ResumeIf checks the speaker's
// state again under the lock that changes it.
func (s *session) replay(ctx context.Context, intent *resumeIntent, mark *rebootMark) bool {
	why := ""
	approve := func(status *speakerstate.StatusSnapshot) bool {
		why = resumeSkip(intent, mark, status, time.Now())

		return why == ""
	}

	// A first look, before anything goes to the processor.
	if status := s.spk.StatusSnapshot(); approve(&status) {
		s.l.quietUntil.Store(time.Now().Add(lpmResumeQuiet).UnixNano())
		s.send("volume", lpmSetVolume(status.Output()))

		played, err := s.spk.ResumeIf(speaker.WithOrigin(ctx, "lpm", ""), &speakerstate.Resume{
			Slot: intent.Slot, Source: intent.Source, Location: intent.Location, Name: intent.Name, Art: intent.Art,
			Podcast: intent.Podcast, Position: intent.Position,
		}, approve)
		if played {
			s.log.Info("lpm resuming after the bar reboot", "slot", intent.Slot, "location", intentLogURL(intent))

			if left, ran := intent.sleepLeft(time.Now()); ran && s.l.Sleep != nil {
				s.l.Sleep.ResumeSleep(intent.SleepMinutes, left)
			}

			return true
		}

		s.l.quietUntil.Store(0)

		if err != nil {
			why = err.Error()
		}

		why = cmp.Or(why, "the speaker cannot play it")
	}

	s.log.Info("lpm not resuming after the bar reboot", "why", why)

	return false
}

// intentLogURL is the location an intent names, as the log may name it: a podcast's episode
// without its query, which may carry a private feed's token.
func intentLogURL(intent *resumeIntent) string {
	if intent.Podcast.Feed != "" {
		return safehttp.LogPrivateURL(intent.Location)
	}

	return safehttp.LogURL(intent.Location)
}
