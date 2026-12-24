// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { act, renderHook, waitFor } from '@testing-library/react';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import * as api from '../lib/api';
import { resetSpeakerResources } from './speaker/store';
import { scene } from './testFixtures';
import { useScenes } from './useScenes';

vi.mock('../lib/api');

const dinner = scene();
const party = scene({ id: 'party', name: 'Party' });

beforeEach(() => {
  vi.resetAllMocks();
  resetSpeakerResources();
  vi.mocked(api.getScenes).mockResolvedValue({ list: [dinner] });
});

describe('useScenes', () => {
  it('has no list on a speaker whose SoundTap knows no scenes', async () => {
    vi.mocked(api.getScenes).mockResolvedValue({ list: null });
    const { result } = renderHook(() => useScenes('kitchen'));
    expect(result.current.list).toBeUndefined();
    await waitFor(() => expect(api.getScenes).toHaveBeenCalledWith('kitchen'));
    await waitFor(() => expect(result.current.list).toBeNull());
  });

  it('reads the list again after a failed read, and when the page is back on screen', async () => {
    vi.useFakeTimers();
    vi.mocked(api.getScenes).mockResolvedValueOnce(null);
    const { result, unmount } = renderHook(() => useScenes('kitchen'));
    await act(async () => vi.advanceTimersByTimeAsync(0));
    expect(result.current.list).toBeUndefined();
    expect(api.getScenes).toHaveBeenCalledTimes(1);
    await act(async () => vi.advanceTimersByTimeAsync(15000));
    expect(result.current.list).toEqual([dinner]);
    const turn = () =>
      act(() => {
        document.dispatchEvent(new Event('visibilitychange'));
      });
    const state = vi.spyOn(document, 'visibilityState', 'get').mockReturnValue('hidden');
    turn();
    state.mockReturnValue('visible');
    turn();
    await act(async () => vi.advanceTimersByTimeAsync(0));
    expect(api.getScenes).toHaveBeenCalledTimes(3);
    unmount();
    state.mockRestore();
    vi.useRealTimers();
  });

  it('has the list at once when it is shown again, and reads it anew', async () => {
    const first = renderHook(() => useScenes('kitchen'));
    await waitFor(() => expect(first.result.current.list).toEqual([dinner]));
    first.unmount();
    vi.mocked(api.getScenes).mockResolvedValue({ list: [dinner, party] });
    const { result } = renderHook(() => useScenes('kitchen'));
    expect(result.current.list).toEqual([dinner]);
    await waitFor(() => expect(result.current.list).toEqual([dinner, party]));
  });

  it('adds a scene without an id, changes one that has it, and reads the list again', async () => {
    const { result } = renderHook(() => useScenes('kitchen'));
    await waitFor(() => expect(result.current.list).toEqual([dinner]));
    vi.mocked(api.addScene).mockResolvedValue(party);
    vi.mocked(api.getScenes).mockResolvedValue({ list: [dinner, party] });
    const { id: _, ...sent } = party;
    await act(async () => {
      expect(await result.current.save({ id: '', ...sent })).toEqual(party);
    });
    expect(api.addScene).toHaveBeenCalledWith(sent, 'kitchen');
    expect(result.current.list).toEqual([dinner, party]);
    await act(async () => {
      await result.current.save(party);
    });
    expect(api.putScene).toHaveBeenCalledWith(party, 'kitchen');
  });

  it('deletes a scene, and passes on that the speaker refused', async () => {
    const { result } = renderHook(() => useScenes('kitchen'));
    await waitFor(() => expect(result.current.list).toEqual([dinner]));
    vi.mocked(api.getScenes).mockResolvedValue({ list: [] });
    await act(async () => result.current.remove(dinner));
    expect(api.deleteScene).toHaveBeenCalledWith('dinner', 'kitchen');
    expect(result.current.list).toEqual([]);
    vi.mocked(api.deleteScene).mockRejectedValue(new Error('no'));
    await expect(result.current.remove(dinner)).rejects.toThrow('no');
  });
});
