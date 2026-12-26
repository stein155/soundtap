// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { afterEach, describe, it, expect, vi } from 'vitest';
import { act, renderHook, waitFor } from '@testing-library/react';
import { useSpeakerInfo } from './useSpeakerInfo';
import { useSpeakerSettings } from './useSpeakerSettings';
import * as api from '../lib/api';
import { spotifyStatus } from '../lib/spotify';
import { settingsFixture } from '../test/settings';
import * as fixtures from './testFixtures';

vi.mock('../lib/api', () => ({
  getSettings: vi.fn(),
  getVersion: vi.fn(),
  getPresets: vi.fn().mockResolvedValue(null),
  getBluetooth: vi.fn().mockResolvedValue(null),
  saveSettings: vi.fn().mockResolvedValue(undefined),
}));

vi.mock('../lib/spotify', async (original) => ({
  ...(await original<typeof import('../lib/spotify')>()),
  spotifyStatus: vi.fn().mockRejectedValue(Object.assign(new Error('none'), { status: 404 })),
}));

describe('useSpeakerInfo', () => {
  afterEach(() => {
    vi.useRealTimers();
    vi.mocked(spotifyStatus).mockRejectedValue(Object.assign(new Error('none'), { status: 404 }));
  });

  // One failed read said "not linked" until the page was opened again.
  it('asks for Spotify again when the speaker did not answer', async () => {
    vi.useFakeTimers();
    vi.mocked(api.getVersion).mockResolvedValue(null);
    vi.mocked(api.getSettings).mockResolvedValue(null);
    vi.mocked(spotifyStatus)
      .mockRejectedValueOnce(new TypeError('Failed to fetch'))
      .mockRejectedValueOnce(Object.assign(new Error('gateway'), { status: 502 }))
      .mockResolvedValueOnce(fixtures.spotifyStatus({ available: true, connected: true }));
    const { result } = renderHook(() => useSpeakerInfo('a'));
    await act(async () => vi.advanceTimersByTimeAsync(0));
    expect(result.current.spotifyReady).toBeNull();
    await act(async () => vi.advanceTimersByTimeAsync(5000));
    expect(result.current.spotifyReady).toBeNull();
    await act(async () => vi.advanceTimersByTimeAsync(10000));
    expect(result.current.spotifyReady).toBe(true);
    vi.useRealTimers();
  });

  // A speaker away for days was asked every 5 s for as long as the page stayed open.
  it('asks a speaker that does not answer less often, up to once a minute', async () => {
    vi.useFakeTimers();
    vi.mocked(api.getVersion).mockResolvedValue(null);
    vi.mocked(api.getSettings).mockResolvedValue(null);
    vi.mocked(spotifyStatus)
      .mockReset()
      .mockRejectedValue(Object.assign(new Error('gateway'), { status: 502 }));
    renderHook(() => useSpeakerInfo('away'));
    await act(async () => vi.advanceTimersByTimeAsync(0));
    const asks: number[] = [];
    for (const ms of [5000, 10000, 20000, 40000, 60000, 60000]) {
      // eslint-disable-next-line no-await-in-loop -- one wait after the other
      await act(async () => vi.advanceTimersByTimeAsync(ms - 1));
      asks.push(vi.mocked(spotifyStatus).mock.calls.length);
      // eslint-disable-next-line no-await-in-loop -- one wait after the other
      await act(async () => vi.advanceTimersByTimeAsync(1));
    }
    asks.push(vi.mocked(spotifyStatus).mock.calls.length);
    expect(asks).toEqual([1, 2, 3, 4, 5, 6, 7]);
  });

  it('takes a refusal for an answer', async () => {
    vi.mocked(api.getVersion).mockResolvedValue(null);
    vi.mocked(api.getSettings).mockResolvedValue(null);
    const { result } = renderHook(() => useSpeakerInfo('a'));
    await waitFor(() => expect(result.current.spotifyReady).toBe(false));
  });

  it('does not lend one room’s settings to the next while it loads', async () => {
    const a = settingsFixture({ multiroom: { keepGroups: false, syncVolume: true } });
    vi.mocked(api.getVersion).mockResolvedValue(null);
    vi.mocked(api.getSettings).mockImplementation(async (speaker) =>
      speaker === 'a' ? Promise.resolve(a) : new Promise(vi.fn())
    );
    const { result, rerender } = renderHook(({ speaker }) => useSpeakerInfo(speaker), {
      initialProps: { speaker: 'a' },
    });
    await waitFor(() => expect(result.current.settings).toBe(a));
    // b's other reads answer; its settings never do.
    await act(async () => {
      rerender({ speaker: 'b' });
    });
    expect(result.current.settings).toBeNull();
    expect(result.current.version).toBe('');
  });

  // The home page and the settings page hold one copy of a speaker's settings: a save on
  // the one shows on the other without a reload.
  it('shows what the settings page saved', async () => {
    const before = settingsFixture({ name: 'Kitchen' });
    const after = settingsFixture({
      name: 'Kitchen',
      bass: { actual: 3, target: 3, min: -9, max: 0, default: 0 },
    });
    vi.mocked(api.getVersion).mockResolvedValue(null);
    vi.mocked(api.getSettings).mockResolvedValue(before);
    const { result } = renderHook(() => ({
      home: useSpeakerInfo('k'),
      page: useSpeakerSettings('k', 'Kitchen'),
    }));
    await waitFor(() => expect(result.current.page.form?.name).toBe('Kitchen'));
    expect(result.current.home.settings).toBe(before);
    vi.mocked(api.getSettings).mockResolvedValue(after);
    act(() => result.current.page.set('bass', 3));
    await act(async () => result.current.page.save());
    await waitFor(() => expect(result.current.home.settings).toBe(after));
  });

  // A page left open: the speaker was picked in the Spotify app meanwhile.
  it('reads Spotify again when the page is back on screen', async () => {
    vi.mocked(api.getVersion).mockResolvedValue(null);
    vi.mocked(api.getSettings).mockResolvedValue(settingsFixture());
    vi.mocked(spotifyStatus)
      .mockReset()
      .mockResolvedValueOnce(fixtures.spotifyStatus({ available: true, connected: false }))
      .mockResolvedValue(fixtures.spotifyStatus({ available: true, connected: true }));
    const { result, unmount } = renderHook(() => useSpeakerInfo('back'));
    await waitFor(() => expect(result.current.spotifyReady).toBe(false));
    const turn = () =>
      act(() => {
        document.dispatchEvent(new Event('visibilitychange'));
      });
    const state = vi.spyOn(document, 'visibilityState', 'get').mockReturnValue('hidden');
    turn();
    state.mockReturnValue('visible');
    turn();
    await waitFor(() => expect(result.current.spotifyReady).toBe(true));
    unmount();
    state.mockRestore();
  });
});
