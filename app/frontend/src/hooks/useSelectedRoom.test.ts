// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { afterEach, beforeEach, describe, it, expect, vi } from 'vitest';
import { act, renderHook } from '@testing-library/react';
import { useSelectedRoom } from './useSelectedRoom';
import { apiURL } from '../lib/base';
import type { Room } from './useRooms';
import { room as roomFixture } from './testFixtures';

let rooms: Room[] = [];
vi.mock('./useRooms', async (orig) => ({
  ...(await orig<typeof import('./useRooms')>()),
  useRooms: () => ({ rooms, loaded: true, patch: vi.fn() }),
}));
vi.mock('./useSpeaker', () => ({
  useSpeaker: () => ({ nowPlaying: null, player: { status: 'idle' }, volume: 0 }),
}));

const idle = { standby: true };
const playing = { standby: false, source: 'TUNEIN', stationName: 'FIP', playStatus: 'PLAY_STATE' };
const attic = roomFixture({ id: 'A', name: 'Attic', online: true, now: idle });
const bath = roomFixture({ id: 'B', name: 'Bath', online: true, now: idle });
const kept = () => localStorage.getItem('soundtap.device');
const open = () => renderHook(() => useSelectedRoom());

describe('useSelectedRoom', () => {
  beforeEach(() => localStorage.clear());
  afterEach(() => vi.useRealTimers());

  it('routes the page to the leader when the room is grouped elsewhere, and back', () => {
    rooms = [attic, bath];
    const { result, rerender } = open();
    expect(apiURL('/api/spotify/play')).toBe('/api/devices/A/api/spotify/play');

    rooms = [{ ...attic, linkedTo: 'B' }, bath];
    rerender();
    expect(result.current.speaker).toBe('B');
    expect(apiURL('/api/spotify/play')).toBe('/api/devices/B/api/spotify/play');

    rooms = [attic, bath];
    rerender();
    expect(apiURL('/api/spotify/play')).toBe('/api/devices/A/api/spotify/play');
  });

  it('keeps the chosen speaker whichever one serves the page', () => {
    rooms = [{ ...attic, self: true }, bath];
    const { result, unmount } = open();
    act(() => result.current.select('A'));
    expect(kept()).toBe('A');
    unmount();

    rooms = [attic, { ...bath, self: true }];
    expect(open().result.current.speaker).toBe('A');
  });

  it('shows another speaker while the chosen one is away, and returns to it', () => {
    localStorage.setItem('soundtap.device', 'B');
    rooms = [attic, { ...bath, online: false }];
    const { result, rerender } = open();
    expect(result.current.speaker).toBe('A');
    expect(kept()).toBe('B');

    rooms = [attic, bath];
    rerender();
    expect(result.current.speaker).toBe('B');
  });

  it('stays with the chosen speaker while none is online', () => {
    localStorage.setItem('soundtap.device', 'B');
    rooms = [
      { ...attic, online: false },
      { ...bath, online: false },
    ];
    expect(open().result.current.lead?.id).toBe('B');
  });

  it('starts a first visit on a speaker that plays, and stays there', () => {
    rooms = [
      { ...attic, self: true },
      { ...bath, now: playing },
    ];
    const { result, rerender } = open();
    expect(result.current.speaker).toBe('B');
    expect(kept()).toBe('B');

    rooms = [{ ...attic, now: playing }, bath];
    rerender();
    expect(result.current.speaker).toBe('B');
  });

  it('waits a moment on a first visit for what the speakers play, then takes the first', () => {
    vi.useFakeTimers();
    rooms = [attic, { ...bath, now: null }];
    const { result } = open();
    expect(result.current.lead).toBeNull();
    act(() => {
      vi.advanceTimersByTime(2000);
    });
    expect(result.current.speaker).toBe('A');
  });
});
