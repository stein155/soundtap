// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { AccessibilityInfo } from 'react-native';

// Whether less motion is asked for: the phone's setting, followed as it changes.
let reduced = false;
void AccessibilityInfo.isReduceMotionEnabled().then((on) => {
  reduced = on;
});
AccessibilityInfo.addEventListener('reduceMotionChanged', (on) => {
  reduced = on;
});

export function lessMotion(): boolean {
  return reduced;
}
