// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { expect, test } from 'vitest';
import { barClear } from './startInsets';

// The speaker bar's height as tokens.native.ts makes it: its own 64 points and the safe area
// under the screen, less what the bar may use of it.
const bar = (os: string, bottom: number) => 64 + Math.max(0, bottom - barClear(os, bottom, 16));

test('the speaker bar stays above Android’s three buttons', () => {
  // The buttons fill their 48 points: the bar's own 64 stand wholly above them.
  expect(bar('android', 48)).toBe(112);
});

test('the speaker bar uses the safe area above a gesture handle or a home indicator', () => {
  expect(bar('android', 24)).toBe(72);
  expect(bar('ios', 34)).toBe(82);
  expect(bar('android', 0)).toBe(64);
});

test('the line between a handle and the buttons is at 40 points, on Android only', () => {
  expect(barClear('android', 39, 16)).toBe(16);
  expect(barClear('android', 40, 16)).toBe(0);
  expect(barClear('ios', 48, 16)).toBe(16);
});
