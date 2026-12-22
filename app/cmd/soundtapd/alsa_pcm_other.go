// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

//go:build !linux

package main

import (
	"errors"
	"unsafe"
)

// pcmIoctl fails off Linux: ALSA exists only on the speaker.
func pcmIoctl(int, uintptr, unsafe.Pointer) error { return errors.ErrUnsupported }
