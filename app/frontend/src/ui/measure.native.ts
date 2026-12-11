// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import type { HostInstance } from 'react-native';

// The app's side of measure.ts.
export type Measured = HostInstance;

export interface Box {
  x: number;
  y: number;
  width: number;
  height: number;
}

export function measure(el: Measured | null, then: (box: Box) => void): void {
  el?.measureInWindow((x, y, width, height) => then({ x, y, width, height }));
}
