// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package speakerstate_test

import (
	"testing"

	"github.com/stein155/soundtap/app/internal/speakerstate"
)

// A standby meant for one Bluetooth selection leaves a newer one alone: a switch away and
// back, or standby and wake, starts a new selection.
func TestEnterStandbyForSelectionKeepsNewerSelection(t *testing.T) {
	t.Parallel()

	for name, reselect := range map[string]func(*testing.T, *speakerstate.Speaker){
		"switch away and back": func(t *testing.T, spk *speakerstate.Speaker) {
			t.Helper()

			for _, source := range []string{"AUX", "BLUETOOTH"} {
				err := spk.SetSource(t.Context(), source)
				if err != nil {
					t.Fatal(err)
				}
			}
		},
		"standby and wake": func(t *testing.T, spk *speakerstate.Speaker) {
			t.Helper()

			// The power key wakes into Bluetooth and calls a paired phone back.
			spk.OnBluetoothSelect(func() {})
			spk.OnBluetoothPaired(func() bool { return true })

			err := spk.EnterStandby(t.Context())
			if err != nil {
				t.Fatal(err)
			}

			spk.ApplyKey("POWER")
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			spk := speakerstate.New()

			err := spk.SetSource(t.Context(), "BLUETOOTH")
			if err != nil {
				t.Fatal(err)
			}

			_, selection := spk.SourceSelection()
			reselect(t, spk)

			if source, _ := spk.SourceSelection(); source != "BLUETOOTH" {
				t.Fatalf("source = %s, want BLUETOOTH again", source)
			}

			err = spk.EnterStandbyForSelection(t.Context(), "BLUETOOTH", selection)
			if err != nil {
				t.Fatal(err)
			}

			if spk.IsStandby() {
				t.Fatal("standby for an earlier selection ended the newer one")
			}

			_, current := spk.SourceSelection()

			err = spk.EnterStandbyForSelection(t.Context(), "BLUETOOTH", current)
			if err != nil {
				t.Fatal(err)
			}

			if !spk.IsStandby() {
				t.Fatal("standby for the current selection did not happen")
			}
		})
	}
}
