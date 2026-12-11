// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { Children, type ReactElement } from 'react';

// An SVG drawing written as the web's elements (<svg>, <path>, …). On the web it is drawn
// as it is; Drawing.native.tsx draws the same tree with react-native-svg.
export function Drawing({ children }: { readonly children: ReactElement }): ReactElement {
  return Children.only(children);
}
