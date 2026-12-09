// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

//go:build !linux

package main

import "errors"

// schedFIFO is Linux-only; off Linux the sink keeps its normal priority.
func schedFIFO(int, uint32) error { return errors.ErrUnsupported }

// threadID has no meaning off Linux; schedFIFO fails there anyway.
func threadID() int { return 0 }
