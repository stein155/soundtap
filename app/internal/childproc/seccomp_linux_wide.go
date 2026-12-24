// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

//go:build linux && !arm

package childproc

// narrowAttempts is empty where every call that sets an id takes 32-bit ids.
func narrowAttempts() []RootAttempt { return nil }
