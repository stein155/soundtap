// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

//go:build !linux

package btout

import "errors"

// pipeSize fails off Linux: only the speaker has bluealsa.
func pipeSize(int) (int, error) { return 0, errors.ErrUnsupported }

// pipeHolds fails off Linux.
func pipeHolds(int) (int, error) { return 0, errors.ErrUnsupported }
