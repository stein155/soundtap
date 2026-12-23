// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import type { ReactNode } from 'react';

// What has to stay above every sheet: on the web its z-index does that (Above.native.tsx).
export function Above({ children }: { readonly children: ReactNode }): ReactNode {
  return children;
}
