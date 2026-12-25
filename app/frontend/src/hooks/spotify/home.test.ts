// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { act, renderHook } from '@testing-library/react';
import * as spotify from '../../lib/spotify';
import { useSpotifyHome } from './home';

const SHOW: spotify.SpotifyShow = { uri: 'spotify:show:1', name: 'Lex Fridman Podcast' };
const LATE = new spotify.SpotifyError('spotify_not_connected');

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

  it('goes on asking while the session is away, as the playlists do', async () => {
    followed.mockRejectedValue(LATE);
    const { result } = start();
    await wait(60000);
    expect(followed.mock.calls.length).toBeGreaterThan(10);
    followed.mockResolvedValue([SHOW]);
    await wait(5000);
    expect(result.current.shows).toEqual([SHOW]);
  });

  it('asks again when the request did not reach the speaker', async () => {
    followed.mockRejectedValueOnce(new TypeError('Failed to fetch')).mockResolvedValueOnce([SHOW]);
    const { result } = start();
    await wait(5000);
    expect(result.current.shows).toEqual([SHOW]);
  });

  it('asks a speaker that has no such list once', async () => {
    followed.mockRejectedValue(new spotify.SpotifyError('spotify_content_unavailable'));
    const { result } = start();
    await wait(600000);
    expect(followed).toHaveBeenCalledTimes(1);
    expect(result.current.shows).toEqual([]);
  });
});
