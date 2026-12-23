// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import type { ViewStyle } from 'react-native';

// The app's: the web's gradients (wash.ts), in the colours React Native reads.
export function washTint(wash: string): ViewStyle {
  const rgb = wash.split(' ').join(', ');
  const c = (alpha: number) => `rgba(${rgb}, ${alpha / 100})`;
  return {
    backgroundImage: [
      `linear-gradient(to bottom, ${c(60)}, ${c(0)} 26%)`,
      `linear-gradient(to right, ${c(10)}, ${c(0)} 80%)`,
      `linear-gradient(to top, ${c(60)}, ${c(0)} 45%)`,
      `linear-gradient(${c(40)}, ${c(40)})`,
    ].join(', '),
    backgroundColor: 'rgba(0, 0, 0, 0.4)',
  };
}
