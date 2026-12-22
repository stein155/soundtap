// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package main

import (
	"testing"

	"github.com/stein155/soundtap/app/internal/hw"
)

// The SA-5 stays muted until its controller has been read, and for good when it cannot be;
// a model without a controller is not held.
func TestTheSA5StaysMutedUntilItsControllerAgrees(t *testing.T) {
	t.Parallel()

	amp := newAmpControl(hw.NewAmp("", "", ""), "")

	amp.controlled = false

	if !amp.mayUnmute() {
		t.Error("a model without a controller is held muted")
	}

	amp.controlled = true

	if amp.mayUnmute() {
		t.Error("the SA-5 unmuted before its controller was read")
	}

	amplifierOn := false
	gate := func() bool { return amplifierOn }
	amp.gate.Store(&gate)

	if amp.mayUnmute() {
		t.Error("the SA-5 unmuted while its controller says off")
	}

	amplifierOn = true

	if !amp.mayUnmute() {
		t.Error("the SA-5 stayed muted with its amplifier on")
	}
}
