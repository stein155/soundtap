// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { describe, it, expect, vi } from 'vitest';
import { renderHook, waitFor, act } from '@testing-library/react';
import { useSpeaker } from './useSpeaker';
import { getNowPlaying, setVolume } from '../lib/api';
import type { NowPlaying } from '../lib/types';

vi.mock('../lib/api', () => ({
  getNowPlaying: vi.fn(async (s: string) => (s === 'dead' ? null : { standby: true })),
  getVolume: vi.fn(async (s: string) => (s === 'kitchen' ? 70 : null)),
  getPresets: vi.fn().mockResolvedValue(Array(6).fill(null)),
  setVolume: vi.fn(),
  normalizeNowPlaying: (x: unknown) => x,
}));
vi.mock('../lib/events', () => ({ subscribeState: () => vi.fn() }));

describe('useSpeaker on a room switch', () => {
  it('drops the volume of the old room when the new room gives none', async () => {
    const { result, rerender } = renderHook(({ s }) => useSpeaker(s), {
      initialProps: { s: 'kitchen' },
    });
    await waitFor(() => expect(result.current.volume).toBe(70));
    rerender({ s: 'bedroom' });
    await waitFor(() => expect(result.current.loading).toBe(false));
    expect(result.current.volume).not.toBe(70);
  });
  it('drops the unreachable state of the old room', async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    const { result, rerender } = renderHook(({ s }) => useSpeaker(s), {
      initialProps: { s: 'dead' },
    });
    await act(async () => {
      await vi.advanceTimersByTimeAsync(30000);
    });
    expect(result.current.unreachable).toBe(true);
    rerender({ s: 'bedroom' });
    await act(async () => {
      await vi.advanceTimersByTimeAsync(2000);
    });
    expect(result.current.loading).toBe(false);
    expect(result.current.unreachable).toBe(false);
    vi.useRealTimers();
  });
  it('does not count a read of the room left behind as a miss of the room picked', async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    const original = vi.mocked(getNowPlaying).getMockImplementation();
    // The old room's poll read is under way when the other room is picked, and comes back
    // empty, cut off; the new room then misses one read of its own.
    let cutOff: (np: NowPlaying | null) => void = vi.fn();
    vi.mocked(getNowPlaying).mockImplementation(async (s?: string) => {
      if (s === 'bedroom') return null;
      return new Promise<NowPlaying | null>((resolve) => {
        cutOff = resolve;
      });
    });
    try {
      const { result, rerender } = renderHook(({ s }) => useSpeaker(s), {
        initialProps: { s: 'kitchen' },
      });
      cutOff({ standby: true });
      // The poll's first tick: its read hangs until the switch.
      await act(async () => {
        await vi.advanceTimersByTimeAsync(8000);
      });
      rerender({ s: 'bedroom' });
      await act(async () => {
        cutOff(null);
        await vi.advanceTimersByTimeAsync(8000);
      });
      expect(vi.mocked(getNowPlaying)).toHaveBeenLastCalledWith('bedroom');
      // One miss of its own: not yet out of reach.
      expect(result.current.unreachable).toBe(false);
    } finally {
      vi.mocked(getNowPlaying).mockImplementation(original ?? (async () => null));
      vi.useRealTimers();
    }
  });
  it('does not count a failed volume change again on coming back to its room', async () => {
    vi.mocked(setVolume).mockRejectedValueOnce(new Error('offline'));
    const { result, rerender } = renderHook(({ s }) => useSpeaker(s), {
      initialProps: { s: 'kitchen' },
    });
    await waitFor(() => expect(result.current.loading).toBe(false));
    act(() => result.current.changeVolume(40));
    await waitFor(() => expect(result.current.volumeFailures).toBe(1));
    // Each switch reads the room it lands on; the count holds once those reads are in.
    await act(async () => {
      rerender({ s: 'bedroom' });
    });
    expect(result.current.volumeFailures).toBe(0);
    await act(async () => {
      rerender({ s: 'kitchen' });
    });
    expect(result.current.volumeFailures).toBe(0);
  });
});
