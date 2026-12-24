// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { act, renderHook } from '@testing-library/react';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import * as api from '../../lib/api';
import { preset, room, scene, selectedRoom } from '../testFixtures';
import { usePlayback } from '../usePlayback';

vi.mock('../../lib/api');

const dinner = scene();
const onPreset = preset({ slot: 2, source: 'SCENE', location: 'dinner', tuneInId: null });

beforeEach(() => vi.resetAllMocks());

const playback = () => {
  const block = vi.fn();
  const failed = vi.fn(() => vi.fn());
  const notify = vi.fn();
  const selected = selectedRoom({ lead: room(), live: { presets: [preset(), onPreset] } });
  const { result } = renderHook(() => usePlayback(selected, failed, notify, block));
  return { result, selected, block, notify };
};

describe('playScene', () => {
  it('starts a scene and names the speaker that does not answer', async () => {
    vi.mocked(api.startScene).mockResolvedValue([
      { id: 'kitchen', name: 'Kitchen', state: 'playing' },
      { id: 'attic', name: 'Attic', state: 'offline' },
    ]);
    const { result, selected, notify } = playback();
    await act(async () => result.current.playScene(dinner));
    expect(api.startScene).toHaveBeenCalledWith('dinner', '');
    expect(notify).toHaveBeenCalledWith('Attic: Not responding');
    expect(selected.roomsState.refresh).toHaveBeenCalled();
  });

  it('starts the scene on a preset the same way, not by its key', async () => {
    vi.mocked(api.startScene).mockResolvedValue([]);
    const { result, notify } = playback();
    await act(async () => result.current.playSlot(2));
    expect(api.startScene).toHaveBeenCalledWith('dinner', '');
    expect(api.playPreset).not.toHaveBeenCalled();
    expect(notify).not.toHaveBeenCalled();
  });

  it('names the scene that failed, but not that a later scene took its place', async () => {
    const { result, block } = playback();
    vi.mocked(api.startScene).mockRejectedValue(Object.assign(new Error(), { status: 409 }));
    await act(async () => result.current.playScene(dinner));
    expect(block).not.toHaveBeenCalled();
    vi.mocked(api.startScene).mockRejectedValue(Object.assign(new Error(), { status: 404 }));
    await act(async () => result.current.playScene(dinner));
    expect(block).toHaveBeenCalledExactlyOnceWith('Dinner couldn’t start');
  });
});

describe('startingScene', () => {
  // Each start answers when its test says so.
  const pending = () => {
    const answers = new Map<string, () => void>();
    vi.mocked(api.startScene).mockImplementation(
      async (id) =>
        new Promise((resolve) => {
          answers.set(id, () => resolve([]));
        })
    );
    return async (id: string) =>
      act(async () => {
        answers.get(id)?.();
        await Promise.resolve();
      });
  };

  it('holds the scene until it plays, a second tap or not, also from its preset', async () => {
    const answer = pending();
    const { result } = playback();
    act(() => {
      result.current.playSlot(2).catch(() => undefined);
    });
    expect(result.current.startingScene).toBe('dinner');
    await act(async () => result.current.playScene(dinner));
    expect(api.startScene).toHaveBeenCalledTimes(1);
    expect(result.current.startingScene).toBe('dinner');
    await answer('dinner');
    expect(result.current.startingScene).toBe('');
  });

  it('moves on to a scene started after it', async () => {
    const answer = pending();
    const { result } = playback();
    act(() => {
      result.current.playScene(dinner).catch(() => undefined);
    });
    act(() => {
      result.current.playScene(scene({ id: 'party' })).catch(() => undefined);
    });
    await answer('dinner');
    expect(result.current.startingScene).toBe('party');
    await answer('party');
    expect(result.current.startingScene).toBe('');
  });
});

describe('storeScene', () => {
  it('puts a scene on a preset, with the way back to what was there', async () => {
    vi.mocked(api.getPresets).mockResolvedValue([preset({ source: 'SCENE', location: 'dinner' })]);
    const { result, selected, notify } = playback();
    await act(async () => result.current.storeScene(1, scene()));
    expect(api.storeScenePreset).toHaveBeenCalledWith(1, scene(), '');
    expect(selected.live.refreshPresets).toHaveBeenCalled();
    expect(notify).toHaveBeenCalledWith('Saved on #1', expect.anything());
  });

  it('rejects when the speaker refuses, for the page to say why', async () => {
    vi.mocked(api.storeScenePreset).mockRejectedValue(new Error('no'));
    const { result, notify } = playback();
    await expect(result.current.storeScene(1, scene())).rejects.toThrow('no');
    expect(notify).not.toHaveBeenCalled();
  });
});
