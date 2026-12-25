// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { act, renderHook } from '@testing-library/react';
import * as spotify from '../../lib/spotify';
import { useSpotifyHome } from './home';

const SHOW: spotify.SpotifyShow = { uri: 'spotify:show:1', name: 'Lex Fridman Podcast' };
const LATE = new spotify.SpotifyError('spotify_list_cut_short');

const followed = vi.spyOn(spotify, 'spotifyFollowedShows');
const start = () =>
  renderHook(({ ready }) => useSpotifyHome(ready), { initialProps: { ready: true } });
const wait = async (ms: number) => act(async () => vi.advanceTimersByTimeAsync(ms));

beforeEach(() => {
  vi.useFakeTimers();
  followed.mockReset();
  vi.spyOn(spotify, 'spotifyMyPlaylists').mockResolvedValue({ items: [], total: 0 });
  vi.spyOn(spotify, 'spotifyRecent').mockResolvedValue([]);
  vi.spyOn(spotify, 'spotifyFollowing').mockResolvedValue([]);
});
afterEach(() => {
  vi.useRealTimers();
});

describe('useSpotifyHome, the followed podcasts', () => {
  it('asks again after a list that failed, and shows the row once it arrives', async () => {
    followed.mockRejectedValueOnce(LATE).mockResolvedValueOnce([SHOW]);
    const { result } = start();
    await wait(0);
    expect(result.current.shows).toEqual([]);
    expect(followed).toHaveBeenCalledTimes(1);
    await wait(5000);
    expect(followed).toHaveBeenCalledTimes(2);
    expect(result.current.shows).toEqual([SHOW]);
    await wait(60000);
    expect(followed).toHaveBeenCalledTimes(2);
  });

  it('asks again on the next visit, whatever the last one got', async () => {
    followed.mockRejectedValue(LATE);
    const { result, rerender } = start();
    await wait(0);
    rerender({ ready: false });
    await wait(60000);
    expect(followed).toHaveBeenCalledTimes(1);
    followed.mockResolvedValue([SHOW]);
    rerender({ ready: true });
    await wait(0);
    expect(followed).toHaveBeenCalledTimes(2);
    expect(result.current.shows).toEqual([SHOW]);
  });

  it('waits longer each time, then a minute, and starts over on the next visit', async () => {
    followed.mockRejectedValue(LATE);
    const { rerender } = start();
    await wait(0);
    const asked = [];
    for (const ms of [5000, 10000, 20000, 60000, 60000]) {
      // eslint-disable-next-line no-await-in-loop -- one wait after the other
      await wait(ms - 1);
      asked.push(followed.mock.calls.length);
      // eslint-disable-next-line no-await-in-loop -- one wait after the other
      await wait(1);
      asked.push(followed.mock.calls.length);
    }
    expect(asked).toEqual([1, 2, 2, 3, 3, 4, 4, 5, 5, 6]);
    rerender({ ready: false });
    rerender({ ready: true });
    await wait(5000);
    expect(followed).toHaveBeenCalledTimes(8);
  });

  it.each([new TypeError('Failed to fetch'), new spotify.SpotifyError('device unreachable')])(
    'asks again when the request did not reach the speaker: %s',
    async (unreachable) => {
      followed
        .mockRejectedValueOnce(unreachable)
        .mockRejectedValueOnce(unreachable)
        .mockResolvedValueOnce([SHOW]);
      const { result } = start();
      await wait(5000);
      expect(result.current.shows).toEqual([]);
      await wait(9999);
      expect(followed).toHaveBeenCalledTimes(2);
      await wait(1);
      expect(result.current.shows).toEqual([SHOW]);
    }
  );

  it.each(['spotify_not_connected', 'spotify_not_authenticated', 'spotify_content_unavailable'])(
    'asks once when the answer is %s',
    async (code) => {
      followed.mockRejectedValue(new spotify.SpotifyError(code));
      const { result } = start();
      await wait(600000);
      expect(followed).toHaveBeenCalledTimes(1);
      expect(result.current.shows).toEqual([]);
    }
  );
});
