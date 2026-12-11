// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import type { ViewStyle } from 'react-native';

// The app's: the colour at 40% over black at 40%, without the web's gradients.
export function washTint(wash: string): ViewStyle {
  const [r = 0, g = 0, b = 0] = wash.split(' ').map(Number);
  const mix = (v: number) => Math.round(v * 0.4);
  return { backgroundColor: `rgba(${mix(r)}, ${mix(g)}, ${mix(b)}, 0.64)` };
}
