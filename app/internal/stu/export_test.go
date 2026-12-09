// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package stu

import (
	"bytes"
	"testing"
)

// BosePackages exposes testdata/bose-packages.json to the external tests.
var BosePackages = bosePackages //nolint:gochecknoglobals // test-only export

// ScanChain scans a chain of small modules under these names with board's profiles, without
// its own rootfs size: which models the chain of a real package matches on that board.
func ScanChain(t *testing.T, names []string, board string) (*Package, error) {
	t.Helper()

	return scanWith(bytes.NewReader(buildChain(t, names, nil)), nil, profilesFor(board), 0)
}
