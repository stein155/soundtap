// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package main

import (
	"context"
	"log/slog"
	"os"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/stein155/soundtap/app/internal/hw"
	"github.com/stein155/soundtap/app/internal/hw/model"
	"github.com/stein155/soundtap/app/internal/hw/stm32amp"
	"github.com/stein155/soundtap/app/internal/speakerstate"
)

// board is the profile the whole daemon reads its hardware paths from; boardErr says why
// the model could not be identified, and then board is model.Unknown.
//
//nolint:gochecknoglobals // process-wide state: the model this process runs on; tests pass theirs in
var board, boardErr = model.Current()

func exists(path string) bool {
	if path == "" {
		return false
	}

	_, err := os.Stat(path)

	return err == nil
}

// ampParkedMarker holds the subject and text of a park, on tmpfs: a soundtapd restart
// finds it and parks again (ampControl.restorePark), a reboot clears it.
const ampParkedMarker = "/run/soundtap/amp-parked"

// ampControl is the speaker's amplifier: its mute and power lines, the watches that park it
// and, on the SA-5, what its controller says. There is one, made in run; -dev puts lines
// without GPIOs in.
type ampControl struct {
	lines *hw.Amp
	// fault watches the amplifier's fault input, where the model has one with hardware
	// evidence behind it; dc watches the outputs for DC on the models stock watches them on.
	fault *hw.AmpFault
	dc    *hw.DCOffset
	// parked is set when park parks the amplifier; only a reboot clears it, through marker
	// (ampParkedMarker).
	parked atomic.Bool
	marker string
	// controlled is a model whose amplifier waits for its controller (model.STM32Amp): it
	// stays muted until gate is set. gate, when set, must agree before the amplifier
	// unmutes: the SA-5's controller says when its amplifier is on (sa5.go). sa5 is its
	// running supervisor, for the amp fault the panel and health report, and thermal the
	// gain it asks the host to apply.
	controlled bool
	gate       atomic.Pointer[func() bool]
	sa5        atomic.Pointer[stm32amp.Supervisor]
	thermal    atomic.Pointer[float64]
	// trim is how trackOwnership's source gain reaches the mixer again when only the
	// thermal gain changed: the arbiter and the source it last set.
	trim sourceTrim
}

// newAmpControl is the amplifier behind lines, its park carried over a restart in marker.
func newAmpControl(lines *hw.Amp, marker string) *ampControl {
	return &ampControl{
		lines: lines, fault: hw.NewAmpFault(board.AmpFaultGPIO), dc: hw.NewDCOffset(board.DCOffset),
		parked: atomic.Bool{}, marker: marker, controlled: board.STM32Amp, gate: atomic.Pointer[func() bool]{},
		sa5: atomic.Pointer[stm32amp.Supervisor]{}, thermal: atomic.Pointer[float64]{},
		trim: sourceTrim{Mutex: sync.Mutex{}, arb: nil, source: ""},
	}
}

// speakerAmp is the model's amplifier, its lines moved by MUTE_GPIO and AMP_POWER_GPIO.
func speakerAmp() *ampControl {
	return newAmpControl(hw.NewAmp(board.Name,
		envDefault("MUTE_GPIO", board.MuteGPIO), envDefault("AMP_POWER_GPIO", board.AmpPowerGPIO)), ampParkedMarker)
}

// setMute is how runPlayer and trackOwnership drive the mute line: a model whose
// controller must agree (mayUnmute) stays muted until it does.
//
//nolint:revive // flag-parameter: a setter, muted is the line state asked for
func (a *ampControl) setMute(muted bool, log *slog.Logger) {
	if !muted && !a.mayUnmute() {
		muted = true
	}

	a.lines.SetMute(muted, log)
}

// setPowered drives the amp-power line. A parked amplifier stays in standby until reboot
// (park).
func (a *ampControl) setPowered(powered bool, log *slog.Logger) bool {
	return a.lines.SetPowered(powered && !a.parkedNow(), log)
}

// hasPower reports whether the amplifier's power is runtime-controlled.
func (a *ampControl) hasPower() bool { return a.lines.HasPower() }

// mayUnmute is the gate's answer. A model whose controller must agree (the SA-5) stays muted
// until the controller is read, and for good when it cannot be.
func (a *ampControl) mayUnmute() bool {
	if g := a.gate.Load(); g != nil {
		return (*g)()
	}

	return !a.controlled
}

// faulted reports whether the amp fault is latched. Read by trackOwnership on every mute
// decision, by the panel, and surfaced in the web health status.
func (a *ampControl) faulted() bool { return a.fault.Active() || a.parkedNow() || a.sa5Faulted() }

// parkedNow reports a park, also in the moment between a watch latching and park.
func (a *ampControl) parkedNow() bool { return a.parked.Load() || a.fault.Parked() || a.dc.Tripped() }

// runDCOffset watches the amplifier outputs; DC on them parks the amplifier once the watch
// enforces, and until then shows in the health warnings.
func (a *ampControl) runDCOffset(ctx context.Context, log *slog.Logger) {
	a.dc.Run(ctx, hw.DCOffsetHooks{
		Powered: func() bool { return a.lines.Powered() },
		Trip:    func() { a.park("dcoffset", "DC offset on the amplifier outputs", log) },
		Warn:    func(text string) { problems.set("dcoffset", text) },
	}, log)
}

// runFault watches the fault input; a fault mutes at once, and one that will not clear
// parks the amplifier.
func (a *ampControl) runFault(ctx context.Context, log *slog.Logger) {
	a.fault.Run(ctx, board.Name, func() { a.lines.SetMute(true, log) }, func() {
		a.park("ampfault", "amp fault would not clear", log)
	}, log)
}

// restorePark parks the amplifier again when an earlier soundtapd of this boot parked it:
// the supervisor restarts soundtapd in place, and the park lasts until reboot.
func (a *ampControl) restorePark(log *slog.Logger) {
	raw, err := os.ReadFile(a.marker)
	if err != nil {
		return
	}

	subject, reason, _ := strings.Cut(string(raw), "\n")
	log.Error("amplifier parked earlier this boot: stays parked until reboot", "subject", subject)
	a.park(subject, reason, log)
}

// park puts an amplifier whose fault would not clear, or with DC on its outputs, in
// standby until reboot, as stock scmmond does, and says so in /api/health under subject,
// with reason. The amplifier stays muted (faulted).
// setPowered keeps a power line off from here; a model whose standby line has no runtime
// control otherwise (the ST10's ampstby) has it driven low here. The Portable has neither:
// its device tree holds ampstby high, so it only mutes. The marker carries the park over a
// soundtapd restart.
func (a *ampControl) park(subject, reason string, log *slog.Logger) {
	a.parked.Store(true)
	a.lines.SetMute(true, log)

	state := "off"

	switch {
	case a.lines.HasPower():
		a.lines.SetPowered(false, log)
	case board.AmpStandbyGPIO > 0 && os.Getenv("AUDIO_NOINIT") != "1":
		err := hw.DriveStockLineLow(board.AmpStandbyGPIO)
		if err != nil {
			log.Error("amp standby", "err", err)
		}
	default:
		// No standby line: muted is as far as it goes.
		state = "muted"
	}

	problems.set(subject, reason+": amplifier "+state+" until the speaker restarts")

	err := os.WriteFile(a.marker, []byte(subject+"\n"+reason), ampParkedMode) //nolint:gosec // G703: fixed path
	if err != nil {
		log.Warn("amp park marker", "err", err)
	}
}

// ampParkedMode is the marker's mode: soundtapd's alone.
const ampParkedMode = 0o600

// daemonUp is false until the HTTP listener is bound — the same moment the boot
// watchdog is disarmed. The LED loop starts long before that, and "booting" is exactly
// the state the front panel had no way to show.
//
//nolint:gochecknoglobals // process-wide state: main sets it, the lamps and the panel read it
var daemonUp atomic.Bool

// firmwareActive is set while a firmware install is writing to NAND, and after one until the
// restart into it, so the lamps and the panel can show a distinct pattern instead of the
// normal source/standby state. It is set from the web package through
// web.FirmwareOptions.Active (firmwareOptions).
//
//nolint:gochecknoglobals // process-wide state: the install sets it, the lamps and the panel read it
var firmwareActive atomic.Bool

// firmwareProgress is how far that install is, in percent.
//
//nolint:gochecknoglobals // process-wide state: the install sets it, the panel reads it
var firmwareProgress atomic.Int64

// bootNetQuiet is set while the ST20's boot screen keeps quiet about a network that is not up
// yet: through the boot, the mark and a few seconds after it (panel.BootStatus.Quiet). The
// Wi-Fi lamp keeps quiet with it. Never set on a model without a panel.
//
//nolint:gochecknoglobals // process-wide state: the boot screen sets it, the lamps read it
var bootNetQuiet atomic.Bool

// lampStatus is what the lamps report: the speaker's state, its keys' and the daemon's own.
type lampStatus struct {
	*speakerstate.Speaker

	keys *speakerKeys
}

func (lampStatus) Up() bool           { return daemonUp.Load() }
func (s lampStatus) Confirming() bool { return s.keys.confirm.pending.Load() || s.keys.counting.Load() }
func (lampStatus) Updating() bool     { return firmwareActive.Load() }
func (lampStatus) HaveIP() bool       { return outboundIP() != "" }
func (lampStatus) NetCard() bool      { return bcoUpdating() }
func (lampStatus) NetQuiet() bool     { return bootNetQuiet.Load() }

// runLamps drives the front lamps of this model. The Wireless Link's panel is two
// bi-colour lamps with a PWM channel, which the seven-lamp loop cannot describe: same
// inputs, its own loop.
func runLamps(ctx context.Context, speaker *speakerstate.Speaker, keys *speakerKeys, log *slog.Logger) {
	if board.Name == model.WLA {
		hw.RunWLALEDs(ctx, lampStatus{Speaker: speaker, keys: keys}, log)

		return
	}

	hw.RunLEDs(ctx, board.LEDDir, lampStatus{Speaker: speaker, keys: keys}, log)
}
