// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import type { ReactNode } from 'react';

// The web page reads the insets in its styles, as env(safe-area-inset-*) (ui/tokens.ts).
export function SafeArea({ children }: { readonly children: ReactNode }): ReactNode {
  return children;
}
