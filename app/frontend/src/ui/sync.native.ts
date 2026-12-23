// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

// The app has no way to draw at once, and needs none: a field may take the focus, and with it
// the keyboard, at any time after the tap. react-dom's flushSync (sync.ts) draws nothing here.
export const sync = (change: () => void): void => change();
