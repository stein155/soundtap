// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package firmware

import (
	"errors"
	"fmt"

	"github.com/stein155/soundtap/app/internal/flash"
)

// errBootOnTrial refuses an install while the running slot is on trial (ADR 0010).
var errBootOnTrial = errors.New("the speaker is still checking the firmware it runs now, " +
	"and its other slot holds the only firmware known to start; " +
	"try again once this start is confirmed, a minute after start " +
	"(on a SoundTouch 20, after its network card is set up)")

// RunningOnTrial reports whether the running slot is on trial: an install selected it and
// this boot has not confirmed it yet (flash.OnTrial). The other slot is then the only one
// known to boot, and U-Boot falls back to it once the trial boots run out. A boot this
// process confirmed is not on trial, nor is a board without a U-Boot environment. err is
// an environment that could not be read; trial is false with it.
func (s *Handler) RunningOnTrial() (bool, error) {
	if s.bootConfirmed.Load() {
		return false, nil
	}

	target, err := s.livePlan()
	if err != nil {
		return false, err
	}

	if target.EnvMTD < 0 {
		return false, nil
	}

	run, read := s.flashIO()
	inst := &flash.Installer{Target: target, Run: run, Open: nil}

	trial, err := inst.RunningOnTrial(read)
	if err != nil {
		return false, fmt.Errorf("reading the U-Boot environment: %w", err)
	}

	return trial, nil
}

// refusesOnTrial reports whether an install must wait for this boot's confirmation. Every
// install writes the other slot, which on a trial boot is the only one that has proven it
// boots; written over, a slot nobody has confirmed becomes the fallback, and selecting the
// new slot would take the running one off its trial unproven. The press on the speaker
// (ADR 0055) says the owner is there, not that this slot boots, so it does not lift this;
// the USB stick at power-on stays the route for a speaker in trouble (ADR 0130). An
// environment that cannot be read holds no trial U-Boot could count: the install goes on,
// as before, and repairs it.
func (s *Handler) refusesOnTrial() bool {
	trial, err := s.RunningOnTrial()
	if err != nil && s.log != nil {
		s.log.Warn("could not tell whether the running slot is on trial", "err", err)
	}

	if trial && s.log != nil {
		s.log.Warn("install refused: the running slot is on trial and the other one is the only proven slot")
	}

	return trial
}
