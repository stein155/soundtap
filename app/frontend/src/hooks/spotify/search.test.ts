// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { act, renderHook } from '@testing-library/react';
import * as spotify from '../../lib/spotify';
import { useSpotifySearch } from './search';

const found = (name: string): spotify.SpotifyFound => ({
  tracks: [],
  artists: [{ uri: `spotify:artist:${name}`, name }],
  albums: [],
  playlists: [],
});
const NONE: spotify.SpotifyFound = { tracks: [], artists: [], albums: [], playlists: [] };

const search = vi.spyOn(spotify, 'spotifySearch');
const renew = vi.fn();
const start = () =>
  renderHook(({ ready }) => useSpotifySearch(ready, renew), { initialProps: { ready: true } });
const wait = async () => act(async () => vi.advanceTimersByTimeAsync(500));

beforeEach(() => {
  vi.useFakeTimers();
  search.mockReset();
  renew.mockReset();
});
afterEach(() => {
  vi.useRealTimers();
});

describe('useSpotifySearch', () => {
  it('asks once for what was typed, and keeps the last answer until the next', async () => {
    search.mockResolvedValueOnce(found('Daft Punk'));
    const { result } = start();
    act(() => result.current.setQuery('da'));
    act(() => result.current.setQuery(' daft '));
    expect(result.current.searching).toBe(true);
    await wait();
    expect(search.mock.calls).toEqual([['daft']]);
    expect(result.current.found?.artists[0]?.name).toBe('Daft Punk');

    search.mockResolvedValueOnce(NONE);
    act(() => result.current.setQuery('daftx'));
    expect(result.current.searching).toBe(false);
    expect(result.current.found?.artists[0]?.name).toBe('Daft Punk');
    await wait();
    expect(result.current.found).toBeNull();
    expect(result.current.empty).toBe(true);
  });

  it('drops an answer for a query that was typed over', async () => {
    let answer: (value: spotify.SpotifyFound) => void = vi.fn();
    search.mockReturnValueOnce(
      new Promise((resolve) => {
        answer = resolve;
      })
    );
    const { result } = start();
    act(() => result.current.setQuery('old'));
    await wait();
    act(() => result.current.setQuery('new'));
    await act(async () => {
      answer(found('Old'));
      await Promise.resolve();
    });
    expect(result.current.found).toBeNull();
    expect(result.current.searching).toBe(true);
  });

  it('fails without trying again by itself, and once more when asked', async () => {
    search.mockRejectedValue(new spotify.SpotifyError('spotify_search_unavailable'));
    const { result } = start();
    act(() => result.current.setQuery('daft'));
    await wait();
    expect(result.current.failed).toBe(true);
    await act(async () => vi.advanceTimersByTimeAsync(60_000));
    expect(search).toHaveBeenCalledTimes(1);

    search.mockResolvedValue(found('Daft Punk'));
    act(() => result.current.retry());
    expect(result.current.searching).toBe(true);
    await wait();
    expect(result.current.failed).toBe(false);
    expect(result.current.found?.artists).toHaveLength(1);
  });

  it('waits for a lost session to come back and then searches', async () => {
    search.mockRejectedValueOnce(new spotify.SpotifyError('spotify_not_connected'));
    const { result, rerender } = start();
    act(() => result.current.setQuery('daft'));
    await wait();
    expect(renew).toHaveBeenCalledTimes(1);
    expect(result.current.failed).toBe(false);

    search.mockResolvedValueOnce(found('Daft Punk'));
    rerender({ ready: false });
    await wait();
    expect(search).toHaveBeenCalledTimes(1);
    rerender({ ready: true });
    await wait();
    expect(result.current.found?.artists).toHaveLength(1);
  });

  it('counts an answer with only podcasts as found', async () => {
    const show = { uri: 'spotify:show:1', name: 'A show' };
    search.mockResolvedValueOnce({ ...NONE, shows: [show], episodes: [] });
    const { result } = start();
    act(() => result.current.setQuery('show'));
    await wait();
    expect(result.current.empty).toBe(false);
    expect(result.current.found?.shows).toEqual([show]);
  });
});
