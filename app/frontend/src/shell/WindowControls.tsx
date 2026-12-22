// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import type { ReactElement } from 'react';

// The window's own buttons, at the right of the top bar: only the desktop app on Windows and
// Linux draws them (WindowControls.desktop.tsx).
export function WindowControls(): ReactElement | null {
  return null;
}
