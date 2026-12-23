// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { describe, it, expect, vi } from 'vitest';
import { renderHook, act, waitFor } from '@testing-library/react';
import { useHouseholdPrefs } from './useHouseholdPrefs';
import * as api from '../lib/api';
import type { Room } from './useRooms';
import { must } from '../test/must';
import { room } from './testFixtures';

vi.mock('../lib/api', async () => ({
  getSettings: vi.fn().mockResolvedValue((await import('../test/settings')).settingsFixture()),
  saveSettings: vi.fn(),
}));

const rooms: Room[] = [room({ id: 'a', self: true })];

describe('useHouseholdPrefs saveIntegrations', () => {
  // An older save that fails late must not undo a newer one.
  it('lets only the newest save roll back', async () => {
    let failOld: (e: Error) => void = vi.fn();
    vi.mocked(api.saveSettings)
      .mockImplementationOnce(
        async () =>
          new Promise((_, reject) => {
            failOld = reject;
          })
      )
      .mockResolvedValueOnce(undefined);
    const { result } = renderHook(() => useHouseholdPrefs(rooms));
    await waitFor(() => expect(result.current.integrations).not.toBeNull());
    let older: Promise<boolean> = Promise.resolve(true);
    let newer: Promise<boolean> = Promise.resolve(true);
    act(() => {
      older = result.current.saveIntegrations({ spotify: false, airplay: true });
    });
    await waitFor(() => expect(api.saveSettings).toHaveBeenCalledTimes(1));
    act(() => {
      newer = result.current.saveIntegrations({ spotify: false, airplay: false });
    });
    await act(async () => {
      failOld(new Error('offline'));
      await older;
      await newer;
    });
    expect(result.current.integrations).toEqual({ spotify: false, airplay: false });
  });

  // When every overlapping save fails, the confirmed value comes back, not the
  // first save's unsaved one.
  it('rolls back to the stored value when both overlapping saves fail', async () => {
    const stored = { spotify: true, airplay: true };
    let rejectFirst: (e: Error) => void = vi.fn();
    let rejectSecond: (e: Error) => void = vi.fn();
    vi.mocked(api.saveSettings).mockReset();
    vi.mocked(api.saveSettings)
      .mockImplementationOnce(
        async () =>
          new Promise((_, reject) => {
            rejectFirst = reject;
          })
      )
      .mockImplementationOnce(
        async () =>
          new Promise((_, reject) => {
            rejectSecond = reject;
          })
      );
    const { result } = renderHook(() => useHouseholdPrefs(rooms));
    await waitFor(() => expect(result.current.integrations).toEqual(stored));
    let first: Promise<boolean> = Promise.resolve(true);
    let second: Promise<boolean> = Promise.resolve(true);
    act(() => {
      first = result.current.saveIntegrations({ spotify: false, airplay: true });
    });
    await waitFor(() => expect(api.saveSettings).toHaveBeenCalledTimes(1));
    act(() => {
      second = result.current.saveIntegrations({ spotify: false, airplay: false });
    });
    await act(async () => {
      rejectFirst(new Error('offline'));
      await first;
    });
    await act(async () => {
      rejectSecond(new Error('offline'));
      await second;
    });
    expect(result.current.integrations).toEqual(stored);
  });

  // A quick A, B, A must end as A on every speaker: saves go out in order and a
  // superseded one still waiting is not sent at all.
  it('sends quick saves in order and drops a superseded one', async () => {
    const two = [room({ id: 'a', self: true }), room({ id: 'b' })];
    const sent: boolean[] = [];
    vi.mocked(api.saveSettings).mockReset();
    vi.mocked(api.saveSettings).mockImplementation(async (body) => {
      const { integrations } = body;
      if (typeof integrations === 'object' && integrations !== null && 'spotify' in integrations)
        sent.push(integrations.spotify === true);
      return Promise.resolve();
    });
    const { result } = renderHook(() => useHouseholdPrefs(two));
    await waitFor(() => expect(result.current.integrations).not.toBeNull());
    const a = { spotify: false, airplay: true };
    const b = { spotify: true, airplay: true };
    await act(async () => {
      void result.current.saveIntegrations(b);
      void result.current.saveIntegrations(a);
      await result.current.saveIntegrations(b);
    });
    // Only the last B goes out, once to each speaker.
    expect(sent).toEqual([true, true]);
  });

  // A speaker that missed a save gets it again, so it does not keep the old value.
  it('saves again to a speaker that missed it', async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    const two = [room({ id: 'a', self: true }), room({ id: 'b' })];
    vi.mocked(api.saveSettings).mockReset();
    vi.mocked(api.saveSettings)
      .mockResolvedValueOnce(undefined)
      .mockRejectedValueOnce(new Error('offline'))
      .mockResolvedValue(undefined);
    const { result } = renderHook(() => useHouseholdPrefs(two));
    await waitFor(() => expect(result.current.integrations).not.toBeNull());
    await act(async () => result.current.saveIntegrations({ spotify: false, airplay: true }));
    await act(async () => {
      await vi.advanceTimersByTimeAsync(5000);
    });
    expect(api.saveSettings).toHaveBeenCalledTimes(3);
    const { calls } = vi.mocked(api.saveSettings).mock;
    expect(must(calls[2], 'the retry')[1]).toBe(must(calls[1], 'the save')[1]);
    vi.useRealTimers();
  });
});
