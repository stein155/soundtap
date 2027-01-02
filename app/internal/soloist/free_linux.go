// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2027 SoundTap contributors

//go:build linux

package soloist

import (
	"fmt"
	"math"
	"syscall"
)

// freeSpace is the room a non-root writer has on path's file system: Bavail, not Bfree.
func freeSpace(path string) (int64, error) {
	var stat syscall.Statfs_t

	err := syscall.Statfs(path, &stat)
	if err != nil {
		return 0, fmt.Errorf("statfs %s: %w", path, err)
	}

	if stat.Bsize <= 0 {
		return 0, fmt.Errorf("%w: statfs %s: block size %d", errFailed, path, stat.Bsize)
	}

	free := min(stat.Bavail*uint64(stat.Bsize), math.MaxInt64)

	return int64(free), nil
}
