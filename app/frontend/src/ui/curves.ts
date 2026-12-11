// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { Easing } from 'react-native';

// How long a change takes, and on what curve: Stockholm's for a small change (a press, a
// fade, a switch); a layer enters on iOS's sheet curve, which starts fast and settles long,
// and leaves sooner than it came on a curve that starts slow and speeds away.
export type Pace = 'fast' | 'base' | 'enter' | 'exit';
export type Curve = 'ease' | 'enter' | 'exit';

export const MS: Record<Pace, number> = { fast: 150, base: 250, enter: 350, exit: 220 };
export const CURVE: Record<Curve, (t: number) => number> = {
  ease: Easing.bezier(0, 0.4, 0.4, 1),
  enter: Easing.bezier(0.32, 0.72, 0, 1),
  exit: Easing.bezier(0.4, 0, 1, 1),
};
