// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { renderHook } from '@testing-library/react';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { useEscape } from '../hooks/useEscape.native';
import { fromEdge, useEdgeSwipe } from '../ui/edgeSwipe.native';

// The iPhone's swipe from the left edge (ui/edgeSwipe.native.ts), with the back stack the app
// has for Android's back.
interface Finger {
  moveX: number;
  dx: number;
  dy: number;
  vx: number;
  numberActiveTouches: number;
}
interface Handlers {
  onMoveShouldSetPanResponderCapture: (e: unknown, g: Finger) => boolean;
  onPanResponderGrant: () => void;
  onPanResponderMove: (e: unknown, g: Finger) => void;
  onPanResponderRelease: (e: unknown, g: Finger) => void;
}
const phone = vi.hoisted(() => ({ os: 'ios', made: [] as Handlers[] }));
vi.mock('react-native', () => ({
  Platform: {
    get OS() {
      return phone.os;
    },
  },
  PanResponder: {
    create: (handlers: Handlers) => {
      phone.made.push(handlers);
      return { panHandlers: {} };
    },
  },
  BackHandler: { addEventListener: () => ({ remove: () => undefined }) },
}));
vi.mock('../hooks/useEscape', async () => import('../hooks/useEscape.native'));

const show = vi.fn();
const at = (from: number, dx: number, dy = 0, vx = 0): Finger => ({
  moveX: from + dx,
  dx,
  dy,
  vx,
  numberActiveTouches: 1,
});

// A finger that comes down at the start of `path` and is let go at its end; whether the
// swipe took it.
function swipe(open: boolean, path: Finger[]): boolean {
  phone.made = [];
  renderHook(() => useEdgeSwipe({ open, show }));
  const on = phone.made.at(0);
  const last = path.at(-1);
  if (!on || !last) throw new Error('nothing to swipe on');
  if (!path.some((g) => on.onMoveShouldSetPanResponderCapture(null, g))) return false;
  on.onPanResponderGrant();
  for (const g of path) on.onPanResponderMove(null, g);
  on.onPanResponderRelease(null, last);
  return true;
}

beforeEach(() => {
  phone.os = 'ios';
  show.mockClear();
});

describe('a swipe from the left edge', () => {
  it('opens the menu, once, where there is nothing to go back to', () => {
    expect(swipe(false, [at(5, 10), at(5, 60), at(5, 200)])).toBe(true);
    expect(show).toHaveBeenCalledTimes(1);
  });

  it('goes back one level first', () => {
    const page = vi.fn();
    const deeper = vi.fn();
    renderHook(() => useEscape(true, page, true));
    const inside = renderHook(() => useEscape(true, deeper));
    swipe(false, [at(5, 10), at(5, 60)]);
    expect(deeper).toHaveBeenCalledTimes(1);
    expect(page).not.toHaveBeenCalled();
    inside.unmount();
    swipe(false, [at(5, 10), at(5, 60)]);
    expect(page).toHaveBeenCalledTimes(1);
    expect(show).not.toHaveBeenCalled();
  });

  it('counts a short one only when it is quick', () => {
    swipe(false, [at(5, 10), at(5, 30)]);
    expect(show).not.toHaveBeenCalled();
    swipe(false, [at(5, 10), at(5, 30, 0, 0.8)]);
    expect(show).toHaveBeenCalledTimes(1);
  });

  it('leaves a scroll, a swipe from further in, and the open menu alone', () => {
    expect(swipe(false, [at(5, 20, 40)])).toBe(false);
    expect(swipe(false, [at(80, 10), at(80, 100)])).toBe(false);
    expect(swipe(true, [at(5, 10), at(5, 100)])).toBe(false);
  });

  it('is left to the system on Android', () => {
    phone.os = 'android';
    expect(swipe(false, [at(5, 10), at(5, 100)])).toBe(false);
    expect(fromEdge(5)).toBe(false);
  });
});
