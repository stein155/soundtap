// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { describe, it, expect, vi, beforeEach } from 'vitest';
import { renderHook, act } from '@testing-library/react';
import { usePlayback } from './usePlayback';
import type { SelectedRoom } from './useSelectedRoom';
import * as api from '../lib/api';
import { nowPlaying, room, selectedRoom } from './testFixtures';

vi.mock('../lib/api', () => ({ setPaused: vi.fn() }));

const now = nowPlaying({ source: 'SPOTIFY', stationName: 'Mix', playStatus: 'PLAY_STATE' });

function selected(patch: () => void, flipPlayStatus = vi.fn(() => vi.fn())): SelectedRoom {
  return selectedRoom({
    speaker: 'kitchen',
    lead: room({ id: 'kitchen', name: 'Kitchen', now }),
    live: { player: { status: 'playing', station: null }, flipPlayStatus },
    roomsState: { patch },
  });
}

describe('usePlayback Spotify pause', () => {
  beforeEach(() => vi.clearAllMocks());

  it('shows paused at once, ignores a second tap, and undoes it on failure', async () => {
    let fail: (e: Error) => void = vi.fn();
    vi.mocked(api.setPaused).mockImplementationOnce(
      async () =>
        new Promise((_, r) => {
          fail = r;
        })
    );
    const patch = vi.fn();
    // The selected room shows the live speaker: that flips too, and flips back.
    const undo = vi.fn();
    const flip = vi.fn(() => undo);
    const { result } = renderHook(() => usePlayback(selected(patch, flip), () => vi.fn()));

    act(() => {
      void result.current.transport();
    });
    act(() => {
      void result.current.transport();
    });
    expect(api.setPaused).toHaveBeenCalledTimes(1);
    expect(patch).toHaveBeenCalledWith('kitchen', {
      now: { ...now, playStatus: 'PAUSE_STATE' },
    });
    expect(flip).toHaveBeenCalledExactlyOnceWith('PAUSE_STATE');
    expect(undo).not.toHaveBeenCalled();

    await act(async () => fail(new Error('down')));
    expect(patch).toHaveBeenLastCalledWith('kitchen', { now });
    expect(undo).toHaveBeenCalledOnce();
  });
});
