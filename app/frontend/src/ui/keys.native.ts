// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import type { AccessibilityActionEvent } from 'react-native';

// The app's side of keys.ts.
export function keyProps(_onKeyDown: unknown): Record<string, never> {
  return {};
}

export function stepProps(step: (by: number) => void): {
  accessible: true;
  accessibilityRole: 'adjustable';
  accessibilityActions: { name: 'increment' | 'decrement' }[];
  onAccessibilityAction: (e: AccessibilityActionEvent) => void;
} {
  return {
    accessible: true,
    // React Native gives the role spinbutton no trait a screen reader can turn (iOS).
    accessibilityRole: 'adjustable',
    accessibilityActions: [{ name: 'increment' }, { name: 'decrement' }],
    onAccessibilityAction: ({ nativeEvent }) => {
      step(nativeEvent.actionName === 'increment' ? 1 : -1);
    },
  };
}
