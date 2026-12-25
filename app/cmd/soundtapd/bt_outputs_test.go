// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package main

import (
	"errors"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"testing"
)

// The file bt.sh reads names the kept Bluetooth outputs one a line, and is gone when there
// are none: an empty file would be read as none too, but a missing one is what a speaker
// without outputs always had.
func TestKeepBTOutputs(t *testing.T) {
	t.Parallel()

	path := filepath.Join(t.TempDir(), btOutputsFile)
	log := slog.New(slog.DiscardHandler)

	keepBTOutputs(path, []string{"AA:BB:CC:DD:EE:01", "AA:BB:CC:DD:EE:02"}, log)

	got, err := os.ReadFile(path)
	if err != nil || string(got) != "AA:BB:CC:DD:EE:01\nAA:BB:CC:DD:EE:02\n" {
		t.Fatalf("file %q, %v", got, err)
	}

	info, err := os.Stat(path)
	if err != nil || info.Mode().Perm() != btOutputsMode {
		t.Errorf("mode %v, %v", info.Mode(), err)
	}

	keepBTOutputs(path, nil, log)

	_, err = os.Stat(path)
	if !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("file left without outputs: %v", err)
	}

	keepBTOutputs(path, nil, log) // nothing to remove: no complaint, no file
}

// Before the hub starts, the agent already asks: the file the hub wrote last tells an output
// from a phone, so one that connects back at boot is not taken over or counted as a phone.
//
//nolint:paralleltest // sets the process-wide btOutputsPath
func TestBTOutputAddrBeforeTheHub(t *testing.T) {
	if mixOutputs.Load() != nil {
		t.Skip("a hub runs in this process")
	}

	old := btOutputsPath.Load()

	t.Cleanup(func() { btOutputsPath.Store(old) })

	path := filepath.Join(t.TempDir(), btOutputsFile)
	btOutputsPath.Store(&path)

	if btOutputAddr("AA:BB:CC:DD:EE:01") {
		t.Error("an output without the file")
	}

	keepBTOutputs(path, []string{"AA:BB:CC:DD:EE:01"}, slog.New(slog.DiscardHandler))

	if !btOutputAddr("aa:bb:cc:dd:ee:01") || !btOutputAt("/org/bluez/hci0/dev_AA_BB_CC_DD_EE_01") {
		t.Error("the kept output is not known before the hub")
	}

	if btOutputAddr("AA:BB:CC:DD:EE:02") {
		t.Error("another device taken for an output")
	}
}
