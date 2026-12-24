// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import type { ReactElement, ReactNode } from 'react';
import { Above } from '../../../ui/Above';
import { useNoticesOut } from '../../../ui/notices';

// The notices above everything (index.tsx), in the app: over the pages, or on Android in the
// window of the sheet on top (ui/Window.native.tsx).
export function TopLayer({ children }: { readonly children: ReactNode }): ReactElement | null {
  const inWindow = useNoticesOut(children);
  return inWindow ? null : <Above>{children}</Above>;
}
