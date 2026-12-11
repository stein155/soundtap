// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import type { ReactElement, ReactNode } from 'react';
import { nativeSvg } from './svg.native';

export function Drawing({ children }: { readonly children: ReactElement }): ReactNode {
  return nativeSvg(children);
}
