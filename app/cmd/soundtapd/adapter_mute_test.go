// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package main

import (
	"testing"

	"github.com/stein155/soundtap/app/internal/speakerstate"
)

// The host's level comes with its mute flag clear: the host plays it, so SoundTap's mute
// ends, also at a level below the one stored for the unmute.
func TestAdapterHostLevelEndsTheMute(t *testing.T) {
	t.Parallel()

	spk := speakerstate.New() // level 30
	spk.ApplyKey("MUTE")

	adapterSpeaker{ctx: t.Context(), speaker: spk}.SetVolume(12)

	if st := spk.StatusSnapshot(); st.Volume != 12 || st.Muted {
		t.Fatalf("after the host's unmuted 12: %+v, want 12 unmuted", st)
	}
}
