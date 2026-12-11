// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import type { ReactElement } from 'react';
import { View, type StyleProp, type ViewStyle } from 'react-native';
import { color } from './tokens';

// The app's progress bar, as a browser draws its own: a rounded grey track filled in the
// accent from the left.
export function Progress({
  value,
  max,
  style,
}: {
  readonly value: number;
  readonly max: number;
  readonly style?: StyleProp<ViewStyle>;
}): ReactElement {
  const part = max > 0 ? Math.min(1, Math.max(0, value / max)) : 0;
  return (
    <View
      role="progressbar"
      aria-valuenow={value}
      aria-valuemin={0}
      aria-valuemax={max}
      style={[
        { height: 8, borderRadius: 4, overflow: 'hidden', backgroundColor: color.surface3 },
        style,
      ]}
    >
      <View
        style={{ width: `${part * 100}%`, height: '100%', backgroundColor: color.accentFill }}
      />
    </View>
  );
}
