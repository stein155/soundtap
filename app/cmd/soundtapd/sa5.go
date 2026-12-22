// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package main

import (
	"context"
	"log/slog"
	"sync"

	"github.com/stein155/soundtap/app/internal/audio"
	"github.com/stein155/soundtap/app/internal/hw/stm32amp"
)

// sa5Bus is the SA-5 module's I2C1, where the amplifier controller sits next to the NCP6922.
const sa5Bus = "/dev/i2c-1"

// sourceTrim is the arbiter and the source trackOwnership last set the source gain for
// (ampControl.trim).
type sourceTrim struct {
	sync.Mutex

	arb    *audio.Arbiter
	source string
}

// thermalGain is the SA-5's thermal gain, 1 until its controller asks for less. Stock
// applied it in the codec's miniDSP; soundtapd is the only DAC writer (ADR 0012), so it
// trims the source bus with it.
func (a *ampControl) thermalGain() float64 {
	if gain := a.thermal.Load(); gain != nil {
		return *gain
	}

	return 1
}

// setSourceTrim sets the source bus's fixed gain: the model's for source times the thermal gain.
func (a *ampControl) setSourceTrim(arb *audio.Arbiter, source string) {
	a.trim.Lock()
	a.trim.arb, a.trim.source = arb, source
	a.trim.Unlock()
	arb.SetSourceGain(board.SourceGain(source) * a.thermalGain())
}

func (a *ampControl) reapplySourceTrim() {
	a.trim.Lock()
	arb, source := a.trim.arb, a.trim.source
	a.trim.Unlock()

	if arb != nil {
		arb.SetSourceGain(board.SourceGain(source) * a.thermalGain())
	}
}

// runSA5 supervises the SA-5's amplifier controller until ctx ends: a fault mutes, the
// thermal attenuation trims the source bus. A model without one never calls it.
func (a *ampControl) runSA5(ctx context.Context, log *slog.Logger) {
	dev, err := stm32amp.Open(sa5Bus)
	if err != nil {
		log.Error("SA-5: no amplifier controller", "err", err)

		return
	}
	defer dev.Close()

	supervisor := &stm32amp.Supervisor{
		Amp:     stm32amp.New(dev),
		OnFault: func() { a.lines.SetMute(true, log) },
		OnAttenuation: func(gain float64) {
			log.Info("SA-5 thermal attenuation", "gain", gain)
			a.thermal.Store(&gain)
			a.reapplySourceTrim()
		},
		Log: log,
	}
	a.sa5.Store(supervisor)
	// Stock unmutes only once the controller says the amplifier is on, 100 ms later. The
	// mute holds until then; trackOwnership asks again every 50 ms.
	gate := supervisor.MayUnmute
	a.gate.Store(&gate)
	supervisor.Run(ctx)
}

// sa5Faulted reports whether the SA-5's controller reported a fault.
func (a *ampControl) sa5Faulted() bool {
	if s := a.sa5.Load(); s != nil {
		_, fault, _ := s.State()

		return fault
	}

	return false
}
