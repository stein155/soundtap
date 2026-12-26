// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { act, renderHook } from '@testing-library/react';
import { describe, expect, it, vi } from 'vitest';
import { useDesktop } from './useDesktop';
import { useNav } from './useNav';

// A tablet held sideways (1180 × 820) whose on-screen keyboard is up shortens the visual
// viewport, which react-native-web's window size follows, to 420 px. The page's CSS media
// queries go by the layout viewport, which the keyboard leaves as it is. Set before
// react-native-web is loaded, as a browser has it.
const screen = vi.hoisted(() => {
  const s = { keyboard: 0 };
  const visual = new EventTarget();
  Object.defineProperties(visual, {
    width: { get: () => 1180 },
    height: { get: () => 820 - s.keyboard },
    scale: { get: () => 1 },
  });
  Object.defineProperty(window, 'visualViewport', { value: visual, configurable: true });
  Object.defineProperty(document.documentElement, 'clientWidth', { get: () => 1180 });
  Object.defineProperty(document.documentElement, 'clientHeight', { get: () => 820 });
  return { ...s, visual, set: (px: number) => (s.keyboard = px) };
});

describe('the layout on a tablet', () => {
  it('stays as it is while the on-screen keyboard is up', () => {
    const { result } = renderHook(() => ({ desktop: useDesktop(), nav: useNav() }));
    expect(result.current).toEqual({ desktop: true, nav: 'sidebar' });
    act(() => {
      screen.set(400);
      screen.visual.dispatchEvent(new Event('resize'));
      window.dispatchEvent(new Event('resize'));
    });
    expect(result.current).toEqual({ desktop: true, nav: 'sidebar' });
  });
});
