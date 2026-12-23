// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { describe, it, expect, vi, beforeEach } from 'vitest';
import { renderHook, act, waitFor } from '@testing-library/react';
import { useSpotifyLibrary } from './useSpotifyLibrary';
import { setTargetDevice } from '../lib/base';
import * as spotify from '../lib/spotify';
import { spotifyStatus } from './testFixtures';

vi.mock('../lib/api', () => ({ storeSpotifyPreset: vi.fn() }));
vi.mock('../lib/spotify', async (orig) => ({
  ...(await orig<typeof import('../lib/spotify')>()),
  spotifyStatus: vi.fn(),
  spotifyMyPlaylists: vi.fn().mockResolvedValue({ items: [], total: 0 }),
  spotifyPlaylist: vi.fn().mockResolvedValue({ uri: '', name: 'X', total: 0 }),
  spotifyDisconnect: vi.fn().mockResolvedValue({ status: 'ok' }),
}));

const item = { uri: 'spotify:playlist:x', name: 'X' };

describe('useSpotifyLibrary session', () => {
  beforeEach(() => {
    vi.clearAllMocks();
    setTargetDevice('');
  });

  it('reads the session again after a disconnect instead of loading forever', async () => {
    vi.mocked(spotify.spotifyStatus)
      .mockResolvedValueOnce(spotifyStatus({ available: true, connected: true }))
      .mockResolvedValue(spotifyStatus({ available: true }));
    const { result } = renderHook(() => useSpotifyLibrary(true, undefined, vi.fn()));
    await waitFor(() => expect(result.current.view).toBe('ready'));

    await act(async () => result.current.disconnect());
    await waitFor(() => expect(result.current.statusLoaded).toBe(true));
    expect(result.current.view).toBe('pair');
  });

  it('polls the session again after a play finds it lost, until it is back', async () => {
    const status = spotifyStatus;
    vi.mocked(spotify.spotifyStatus)
      .mockResolvedValueOnce(status({ available: true, connected: true }))
      .mockResolvedValueOnce(status({ available: true, authenticated: true }))
      .mockResolvedValue(status({ available: true, authenticated: true, connected: true }));
    const start = vi.fn().mockRejectedValue(new spotify.SpotifyError('spotify_not_connected'));
    const { result } = renderHook(() => useSpotifyLibrary(true, undefined, start));
    await waitFor(() => expect(result.current.view).toBe('ready'));
    await act(async () => result.current.play(item.uri, undefined, item));
    await waitFor(() => expect(result.current.view).toBe('connecting'));
    await waitFor(() => expect(result.current.view).toBe('ready'), { timeout: 6000 });
  }, 10000);

  it('hears nothing of a play that fails after the sheet was closed and reopened', async () => {
    let fail: () => void = vi.fn();
    const start = vi.fn(
      async () =>
        new Promise<void>((_, reject) => {
          fail = () => reject(new Error('offline'));
        })
    );
    const { result, rerender } = renderHook(({ o }) => useSpotifyLibrary(o, undefined, start), {
      initialProps: { o: true },
    });
    let done: Promise<void> = Promise.resolve();
    act(() => {
      done = result.current.play(item.uri, undefined, item);
    });
    rerender({ o: false });
    rerender({ o: true });
    await act(async () => {
      fail();
      await done;
    });
    expect(result.current.error).toBe('');
  });

  it('stays on its page after a play, and says there when one fails', async () => {
    const start = vi.fn().mockResolvedValue(undefined);
    const { result } = renderHook(() => useSpotifyLibrary(true, undefined, start));
    await waitFor(() => expect(result.current.view).toBe('ready'));
    act(() => result.current.open({ kind: 'playlist', uri: item.uri, title: 'X' }));
    await act(async () => result.current.play(undefined, item.uri, item));
    expect(result.current.trail).toHaveLength(1);
    start.mockRejectedValueOnce(new Error('offline'));
    await act(async () => result.current.play(undefined, item.uri, item));
    expect(result.current.error).not.toBe('');
    expect(result.current.trail).toHaveLength(1);
  });
});
