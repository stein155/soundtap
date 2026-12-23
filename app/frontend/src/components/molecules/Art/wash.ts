// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import type { ViewStyle } from 'react-native';

// Over the now-playing backdrop, as Stockholm: darkened, washed with the artwork's main
// colour ("r g b"), deeper at the top and the bottom. wash.native.ts writes the same for the app.
export function washTint(wash: string): ViewStyle {
  const c = (alpha: number) => `rgb(${wash} / ${alpha}%)`;
  return {
    backgroundImage: [
      `linear-gradient(to bottom, ${c(60)}, transparent 26%)`,
      `linear-gradient(to right, ${c(10)}, transparent 80%)`,
      `linear-gradient(to top, ${c(60)}, transparent 45%)`,
      `linear-gradient(${c(40)}, ${c(40)})`,
    ].join(', '),
    backgroundColor: 'rgba(0, 0, 0, 0.4)',
  };
}
