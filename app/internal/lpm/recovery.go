// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package lpm

import (
	"errors"
	"fmt"
	"log/slog"
	"os"
	"strconv"
	"sync"
	"time"

	"github.com/stein155/soundtap/app/internal/atomicjson"
	"github.com/stein155/soundtap/app/internal/oplock"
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
	// lpmKeyQueue how many key frames (a press and its release are two).
	lpmQueue    = 64
	lpmKeyQueue = 1024
	// rebootMarkMode is the reboot mark's file mode.
	rebootMarkMode = 0o644
)

// lpmAlivePath is the heartbeat init.d/soundtap watches on the ST300: a counter the link
// writes every lpmAliveEvery while it can still answer the processor (session.stuck). A
// soundtapd that stops counting is killed and started again well within the processor's
// ~60 s.
//
//nolint:gochecknoglobals // a test seam: tests write it in a temp dir
var lpmAlivePath = "/run/soundtap/lpm.alive"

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
	// upload, a restore or a reset, which hold this lock while they write.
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

	mark = rebootMark{Sent: now, Why: why, Silent: silent.Round(time.Second).String(), Talked: talked, Answered: false}

	err = atomicjson.Write(l.rebootPath, mark, rebootMarkMode)
	if err != nil {
		log.Error("lpm "+why+"; not rebooting the bar", "err", err)

		return false
	}

	log.Error("lpm "+why+"; rebooting the bar", "silent", mark.Silent, "talked", talked)
	send("reboot", lpmFrame(lpmProcessor, lpmReboot, nil))

	return true
}

// markAnswered notes in the mark that the processor answered after the last lpmReboot.
func (l *Link) markAnswered(log *slog.Logger) {
	mark, err := l.loadRebootMark()
	if err != nil || mark.Sent.IsZero() || mark.Answered {
		return
	}

	mark.Answered = true

	err = atomicjson.Write(l.rebootPath, mark, rebootMarkMode)
	if err != nil {
		log.Warn("lpm reboot mark", "err", err)

		return
	}

	log.Info("lpm processor back after the bar reboot", "sent", mark.Sent.UTC().Format(time.RFC3339))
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
	sentAt   int64 // session.mono() of the 0x50; 0 for none
	answered bool  // a 0x51 for source came
	switched bool  // one of them had a status other than lpmStatusRefused
}

func newActivation() *activation {
	return &activation{mu: sync.Mutex{}, source: 0, sentAt: 0, answered: false, switched: false}
}

// sent starts over for an activation of source sent at.
func (a *activation) sent(source uint32, at int64) {
	a.mu.Lock()
	defer a.mu.Unlock()

	a.source, a.sentAt, a.answered, a.switched = source, at, false, false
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
