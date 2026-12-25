// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package main

import (
	"os"
	"path/filepath"
	"testing"
)

// On the tmpfs that stands in for dead or read-only flash the marker of the BCO image does not
// outlive the boot. The BCO is left as it is there: one that runs our app would be written
// again at every boot, and one that runs Bose's would lose the network it gives the speaker.
// The answer comes before anything of the install runs: no read of Bose's Wi-Fi network over
// the serial line, no update notice on the panel.
func TestBCOInstallNeedsPersistentStorage(t *testing.T) {
	t.Parallel()

	mark := filepath.Join(t.TempDir(), "persistent-storage")

	if bcoInstallCanKeepItsMarker(mark, quietLog()) {
		t.Error("the install would run without persistent storage")
	}

	err := os.WriteFile(mark, nil, 0o600)
	if err != nil {
		t.Fatal(err)
	}

	if !bcoInstallCanKeepItsMarker(mark, quietLog()) {
		t.Error("the install is skipped on a speaker with persistent storage")
	}
}
