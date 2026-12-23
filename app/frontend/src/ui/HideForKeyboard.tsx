// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import type { ReactNode } from 'react';

// What makes way for the on-screen keyboard in the app (HideForKeyboard.native.tsx); a
// browser lays its keyboard over the page.
export function HideForKeyboard({ children }: { readonly children: ReactNode }): ReactNode {
  return children;
}
