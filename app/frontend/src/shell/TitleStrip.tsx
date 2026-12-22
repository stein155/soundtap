// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import type { ReactElement } from 'react';

// A strip above a page without a bar of its own (the first run), as the window's title bar:
// only the desktop app has one (TitleStrip.desktop.tsx).
export function TitleStrip(): ReactElement | null {
  return null;
}
