// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package main

import "testing"

//nolint:paralleltest // t.Setenv changes the process environment
func TestMultiroomOptionsAudioReady(t *testing.T) {
	for _, name := range []string{"AUDIO_READY", "WLA_AUDIO_READY"} {
		t.Setenv("AUDIO_READY", "")
		t.Setenv("WLA_AUDIO_READY", "")
		t.Setenv(name, "0")

		if got := multiroomOptions(); got.Backend != nil {
			t.Fatalf("%s=0 still offers a multiroom backend", name)
		}
	}
}
