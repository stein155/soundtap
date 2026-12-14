// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package speakerstate

import "testing"

// A phone may take the amp from standby and from a source that plays nothing, never from one
// that plays or buffers.
func TestMayClaimBluetooth(t *testing.T) {
	t.Parallel()

	for name, test := range map[string]struct {
		setup func(*Speaker)
		want  bool
	}{
		"standby":      {func(*Speaker) {}, true},
		"tunein plays": {func(sp *Speaker) { sp.ConfirmPlaying(sp.BeginBuffering("TUNEIN")) }, false},
		"buffering":    {func(*Speaker) {}, false},
		"stopped":      {func(sp *Speaker) { sp.FailCurrentPlayback() }, true},
		"spotify":      {func(sp *Speaker) { _ = sp.SetSource(bg(), "SPOTIFY") }, false},
		"paused": {func(sp *Speaker) {
			_ = sp.SetSource(bg(), "SPOTIFY")
			sp.SetPaused("SPOTIFY", true)
		}, true},
		"bluetooth": {func(sp *Speaker) { _ = sp.SetSource(bg(), "BLUETOOTH") }, true},
	} {
		spk := New()
		if name != "standby" && name != "spotify" && name != "paused" && name != "bluetooth" {
			selectX(t, spk) // TuneIn, buffering
		}

		test.setup(spk)

		if got := spk.MayClaimBluetooth(); got != test.want {
			t.Errorf("%s: MayClaimBluetooth = %v, want %v (%+v)", name, got, test.want, now(t, spk))
		}
	}
}

// The claim from standby is a wake: it leaves the stored volume alone, with no floor (owner decision 2026-12-14).
func TestBluetoothClaimFromStandbyKeepsTheStoredVolume(t *testing.T) {
	t.Parallel()

	for _, test := range []struct{ stored, want int }{{40, 40}, {3, 3}} {
		spk := New()
		spk.SetWakeVolumeMin(10)

		err := spk.SetVolume(bg(), test.stored)
		if err != nil {
			t.Fatal(err)
		}

		if !spk.MayClaimBluetooth() {
			t.Fatal("a phone may not wake the speaker")
		}

		err = spk.SetSource(bg(), "BLUETOOTH")
		if err != nil {
			t.Fatal(err)
		}

		if np := now(t, spk); np.Source != "BLUETOOTH" {
			t.Fatalf("source = %q, want BLUETOOTH", np.Source)
		}

		if got, _ := spk.Volume(bg()); got != test.want {
			t.Errorf("stored %d woke at %d, want %d", test.stored, got, test.want)
		}
	}
}
