// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package main

import (
	"errors"
	"testing"
)

func TestAirPlayKeyNeedsASender(t *testing.T) {
	t.Parallel()

	remote := new(dacpRemote)

	err := airplayKey(t.Context(), remote, "next")
	if !errors.Is(err, errNoAirPlayRemote) {
		t.Errorf("no sender: %v", err)
	}

	remote.note("daid", "ABC")
	remote.note("acre", "123")

	if id, token := remote.get(); id != "ABC" || token != "123" {
		t.Errorf("kept %q %q", id, token)
	}
}
