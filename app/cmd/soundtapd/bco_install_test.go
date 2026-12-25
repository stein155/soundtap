// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package main

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

// On the tmpfs that stands in for dead or read-only flash the marker of the BCO image does not
// outlive the boot. A BCO that runs our app must not be written again at every boot for that:
// the LAN runs through it and is gone for the minutes of the flash. One without our app is
// written anyway, since without it the speaker has no network at all.
func TestBCOImageIsNotWrittenEveryBootWithoutPersistentStorage(t *testing.T) {
	t.Parallel()

	rows := []struct {
		name               string
		persistent, ownApp bool
		wantFlash          bool
	}{
		{name: "volatile, our app runs", persistent: false, ownApp: true, wantFlash: false},
		{name: "volatile, no app of ours", persistent: false, ownApp: false, wantFlash: true},
		{name: "on flash, our app runs", persistent: true, ownApp: true, wantFlash: true},
	}

	for _, row := range rows {
		t.Run(row.name, func(t *testing.T) {
			t.Parallel()

			dir := t.TempDir()
			image, marker, mark := filepath.Join(dir, "bco-app.bcd"), filepath.Join(dir, "nv", "bco-image"),
				filepath.Join(dir, "persistent-storage")

			err := os.WriteFile(image, []byte("image "+row.name), 0o600)
			if err != nil {
				t.Fatal(err)
			}

			if row.persistent {
				err = os.WriteFile(mark, nil, 0o600)
				if err != nil {
					t.Fatal(err)
				}
			}

			flashes := 0
			flash := func(context.Context, []byte) (string, error) {
				flashes++

				return "1.0", nil
			}

			flashed, err := installBCOImage(t.Context(), image, marker, mark, func() bool { return row.ownApp }, flash, nil)
			if flashed != row.wantFlash || flashes > 1 || (flashes == 1) != row.wantFlash {
				t.Errorf("flashed = %v (%d flashes), want %v", flashed, flashes, row.wantFlash)
			}

			if row.wantFlash == (err != nil) {
				t.Errorf("err = %v", err)
			}
		})
	}
}
