// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import type { ReactElement } from 'react';
import { unstable_createElement, type StyleProp, type ViewStyle } from 'react-native';

// The browser's own progress bar, styled as React Native styles are. Progress.native.tsx
// draws the app's.
export function Progress({
  value,
  max,
  style,
}: {
  readonly value: number;
  readonly max: number;
  readonly style?: StyleProp<ViewStyle>;
}): ReactElement {
  return <>{unstable_createElement('progress', { value, max, style })}</>;
}
