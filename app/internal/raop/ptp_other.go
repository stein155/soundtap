// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

//go:build !linux

package raop

import (
	"errors"
	"syscall"
)

// dropAll fails off Linux: only the speaker sends PTP, and the drain throws the copies away.
func dropAll(syscall.Conn) error { return errors.ErrUnsupported }
