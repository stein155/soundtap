// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package flash

import "github.com/stein155/soundtap/app/internal/ubootenv"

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
