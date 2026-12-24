// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package flash

import (
	"errors"
	"strconv"

	"github.com/stein155/soundtap/app/internal/ubootenv"
)

// ErrNotOnTrial refuses CountOutTrial on a slot that is not on trial.
var ErrNotOnTrial = errors.New("the running slot is not on trial")

// OnTrial reports whether an environment keeps the slot named running on trial (ADR 0010):
// an install selected it (bootcmd), it has not been confirmed (upgrade_available=1), and
// altbootcmd names the other slot, the one that booted before it. Only then does U-Boot
// count this slot's boots and fall back to a slot that has proven itself once they run
// out; that other slot is the only proven one on the board until this one confirms.
//
// Not a trial: a confirmed selection, one of the other slot (an install that has not booted
// yet, or the slot U-Boot just fell back from), and a fallback that names the running slot
// too, which no count would lead anywhere else.
func OnTrial(env *ubootenv.Env, running string) bool {
	if pending, _ := env.Get(pendingKey); pending != "1" || SelectedSlot(env) != running {
		return false
	}

	proven := ProvenSlot(env)

	return proven != "" && proven != running
}

// RunningOnTrial reports whether the slot this board is running is on trial (OnTrial). An
// environment that cannot be read is an error: U-Boot cannot read it either, so it counts
// no trial, but the caller decides what not knowing means.
func (in *Installer) RunningOnTrial(read Reader) (bool, error) {
	env, err := in.Env(read)
	if err != nil {
		return false, err
	}

	return OnTrial(env, in.Target.Running.Name), nil
}

// CountOutTrial makes the next start fall back to the slot that booted before the running
// one (ADR 0144): in one write it sets the trial's boot count to the limit. U-Boot starts
// from the larger of that count and the RTC's, adds one and compares, so the count passes
// bootlimit on the very next start and altbootcmd runs. upgrade_available stays: without it
// U-Boot reads no count from the environment.
//
// It refuses with ErrNotOnTrial, and writes nothing, unless the environment it reads now has
// the running slot on trial: only then does altbootcmd lead to the other slot. A second call
// writes nothing.
func (in *Installer) CountOutTrial(read Reader) error {
	return in.rewriteEnv(read, func(env *ubootenv.Env) (bool, error) {
		if !OnTrial(env, in.Target.Running.Name) {
			return false, ErrNotOnTrial
		}

		limit := strconv.Itoa(BootLimit)
		env.Set(limitKey, limit)
		env.Set(countKey, limit)

		return true, nil
	})
}
