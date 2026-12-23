// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { act, renderHook } from '@testing-library/react';
import { beforeEach, expect, it, vi } from 'vitest';
import { useKeyboard } from '../ui/keyboard.native';

// How much of the screen the phone's keyboard covers (ui/keyboard.native.ts), from what
// each system says.
type Told = (e: { endCoordinates: { height: number } }) => void;
const phone = vi.hoisted(() => ({ os: 'android', told: new Map<string, Told>() }));
vi.mock('react-native', () => ({
  Platform: {
    get OS() {
      return phone.os;
    },
  },
  Keyboard: {
    metrics: () => undefined,
    addListener: (event: string, listener: Told) => {
      phone.told.set(event, listener);
      return { remove: () => phone.told.delete(event) };
    },
  },
}));
vi.mock('../ui/insets', () => ({ useInsets: () => ({ top: 24, bottom: 48 }) }));

const say = (event: string, height: number): void => {
  act(() => phone.told.get(event)?.({ endCoordinates: { height } }));
};

beforeEach(() => {
  phone.told.clear();
});

it('counts the navigation bar under the keyboard on Android', () => {
  const { result, unmount } = renderHook(() => useKeyboard());
  expect(result.current).toBe(0);
  say('keyboardDidShow', 300);
  expect(result.current).toBe(348);
  say('keyboardDidHide', 0);
  expect(result.current).toBe(0);
  unmount();
  expect(phone.told.size).toBe(0);
});
