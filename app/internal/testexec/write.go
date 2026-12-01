// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

// Package testexec writes executables for tests that start processes.
package testexec

import (
	"fmt"
	"os"
	"syscall"
)

// WriteFile prevents a concurrent fork from inheriting a writable descriptor to a
// test executable, which could otherwise make its execution fail with ETXTBSY.
func WriteFile(path string, content []byte, mode os.FileMode) error {
	syscall.ForkLock.RLock()
	defer syscall.ForkLock.RUnlock()

	err := os.WriteFile(path, content, mode)
	if err != nil {
		return fmt.Errorf("write %s: %w", path, err)
	}

	return nil
}
