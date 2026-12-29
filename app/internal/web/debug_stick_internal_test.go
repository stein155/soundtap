// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package web

import "testing"

// The debug bundle names the stick gesture's result from soundtapd's kernel command line.
func TestStickResultReadsTheCommandLine(t *testing.T) {
	t.Parallel()

	for cmdline, want := range map[string]string{
		"root=ubi0:rootfs variant=binky soundtap.recovery=-19": "-19 (gesture seen, no USB stick found)",
		"soundtap.recovery=0 ro":                               "0 (installed from the stick)",
		"soundtap.recovery=-110":                               "-110 (gesture seen, error -110)",
		"soundtap.recovery=-27": "-27 (gesture seen, the environment for Bose's bootloader does not fit " +
			"its 8 KiB; nothing written)",
		"root=ubi0:rootfs variant=ginger": "no gesture seen",
		"":                                "no gesture seen",
	} {
		if got := stickResult(cmdline); got != want {
			t.Errorf("stickResult(%q) = %q, want %q", cmdline, got, want)
		}
	}
}

// The debug bundle names the panel type U-Boot read from the strap, as soundtapd uses it.
func TestPanelMarkerReadsTheCommandLine(t *testing.T) {
	t.Parallel()

	const none = "not reported (no display, or a bootloader that does not read the panel strap; type 0 is used)"

	for cmdline, want := range map[string]string{
		"root=ubi0:rootfs variant=spotty soundtap.oled_type=1 soundtap.env=redundant\n": "1",
		"soundtap.oled_type=0 ro":                   "0",
		"soundtap.oled_type=0 soundtap.oled_type=1": "1",
		"oled_type=1 variant=spotty":                none,
		"":                                          none,
	} {
		if got := panelMarker(cmdline); got != want {
			t.Errorf("panelMarker(%q) = %q, want %q", cmdline, got, want)
		}
	}
}
