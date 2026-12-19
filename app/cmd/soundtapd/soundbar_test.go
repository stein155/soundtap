// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package main

import (
	"testing"

	"github.com/stein155/soundtap/app/internal/hw/model"
)

// Only the SoundTouch 300 resumes after the refusal path's bar reboot: the Lifestyle
// 600/650 runs the same link under its own type, and the other models have no soundbar.
func TestResumesAfterBarRebootOnTheST300Only(t *testing.T) {
	t.Parallel()

	lifestyle, err := model.ForVariant("bardeen")
	if err != nil {
		t.Fatal(err)
	}

	st300, wla := model.Named(model.ST300), model.Named(model.WLA)

	if lifestyle.Name != model.ST300 {
		t.Fatalf("the Lifestyle runs as %q, not as the ST300: this test no longer covers it", lifestyle.Name)
	}

	for _, test := range []struct {
		profile *model.Model
		want    bool
	}{{&st300, true}, {&lifestyle, false}, {&wla, false}} {
		if got := resumesAfterBarReboot(test.profile); got != test.want {
			t.Errorf("%s (%s): %v, want %v", test.profile.Name, test.profile.Type, got, test.want)
		}
	}
}
