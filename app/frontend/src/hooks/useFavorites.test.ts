// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { describe, it, expect, vi } from 'vitest';
import { renderHook, act } from '@testing-library/react';
import { useFavorites } from './useFavorites';
import * as api from '../lib/api';
import { recentEntry, recentItem } from './testFixtures';
import type { RecentEntry } from '../lib/types';

vi.mock('../lib/api', () => ({
  getFavorites: vi.fn(),
  addFavorite: vi.fn(),
  removeFavorite: vi.fn(),
}));
vi.mock('../lib/i18n', () => ({ useI18n: () => ({ t: (k: string) => k }) }));
vi.mock('../lib/recent', () => ({ recentItems: (list: unknown[]) => list }));

describe('useFavorites', () => {
  it('reads again after a failed first read', async () => {
    vi.useFakeTimers();
    vi.mocked(api.getFavorites)
      .mockResolvedValueOnce(null)
      .mockResolvedValue([recentEntry({ name: 'Jazz' })]);
    const { result } = renderHook(() => useFavorites('Kitchen', vi.fn()));
    await act(async () => vi.advanceTimersByTimeAsync(0));
    expect(result.current.items).toHaveLength(0);
    await act(async () => vi.advanceTimersByTimeAsync(15000));
    expect(result.current.items).toHaveLength(1);
    vi.useRealTimers();
  });

  it('reads again after a favorite was saved and the refresh failed', async () => {
    vi.useFakeTimers();
    vi.mocked(api.addFavorite).mockResolvedValue(undefined);
    vi.mocked(api.getFavorites)
      .mockReset()
      .mockResolvedValueOnce([])
      .mockResolvedValueOnce(null)
      .mockResolvedValue([recentEntry({ name: 'New' })]);
    const { result } = renderHook(() => useFavorites('Kitchen', vi.fn()));
    await act(async () => vi.advanceTimersByTimeAsync(0));
    await act(async () =>
      result.current.add({ source: 'TUNEIN', location: 's1', name: 'New', art: '' })
    );
    expect(result.current.items).toHaveLength(0);
    await act(async () => vi.advanceTimersByTimeAsync(15000));
    expect(result.current.items).toEqual([recentEntry({ name: 'New' })]);
    // One timer: nothing reads again once the list is there.
    await act(async () => vi.advanceTimersByTimeAsync(60000));
    expect(api.getFavorites).toHaveBeenCalledTimes(3);
    vi.useRealTimers();
  });

  it('drops the retry of a failed refresh when another speaker is selected', async () => {
    vi.useFakeTimers();
    vi.mocked(api.addFavorite).mockResolvedValue(undefined);
    vi.mocked(api.getFavorites)
      .mockReset()
      .mockResolvedValueOnce([])
      .mockResolvedValueOnce(null)
      .mockResolvedValueOnce([recentEntry({ name: 'Living' })]);
    const { result, rerender } = renderHook(({ speaker }) => useFavorites(speaker, vi.fn()), {
      initialProps: { speaker: 'Kitchen' },
    });
    await act(async () => vi.advanceTimersByTimeAsync(0));
    await act(async () =>
      result.current.add({ source: 'TUNEIN', location: 's1', name: 'New', art: '' })
    );
    rerender({ speaker: 'Living' });
    await act(async () => vi.advanceTimersByTimeAsync(60000));
    expect(result.current.items).toEqual([recentEntry({ name: 'Living' })]);
    expect(api.getFavorites).toHaveBeenCalledTimes(3);
    expect(api.getFavorites).toHaveBeenLastCalledWith('Living');
    vi.useRealTimers();
  });

  const held = () => {
    let answer: (list: RecentEntry[] | null) => void = vi.fn();
    const read = new Promise<RecentEntry[] | null>((resolve) => {
      answer = resolve;
    });
    return { read, answer: (list: RecentEntry[] | null) => answer(list) };
  };

  it('is loading until the speaker has answered, and again for a speaker just picked', async () => {
    const later = held();
    vi.mocked(api.getFavorites).mockReset();
    vi.mocked(api.getFavorites).mockResolvedValueOnce([]).mockReturnValueOnce(later.read);
    const { result, rerender } = renderHook(({ speaker }) => useFavorites(speaker, vi.fn()), {
      initialProps: { speaker: 'Kitchen' },
    });
    expect(result.current.loading).toBe(true);
    await act(async () => Promise.resolve());
    // An empty list is an answer: the place is empty, not loading.
    expect(result.current.loading).toBe(false);
    rerender({ speaker: 'Living' });
    expect(result.current.loading).toBe(true);
    expect(result.current.items).toHaveLength(0);
    await act(async () => {
      later.answer([recentEntry({ name: 'Jazz' })]);
      await Promise.resolve();
    });
    expect(result.current.loading).toBe(false);
    expect(result.current.items).toHaveLength(1);
  });

  it('keeps a late read of the old speaker off the new one', async () => {
    const late = held();
    vi.mocked(api.removeFavorite).mockResolvedValue(undefined);
    vi.mocked(api.getFavorites).mockReset();
    vi.mocked(api.getFavorites).mockResolvedValueOnce([recentEntry({ name: 'A' })]);
    const { result, rerender } = renderHook(({ speaker }) => useFavorites(speaker, vi.fn()), {
      initialProps: { speaker: 'Kitchen' },
    });
    await act(async () => Promise.resolve());
    vi.mocked(api.getFavorites).mockReturnValueOnce(late.read);
    let removal: Promise<void> = Promise.resolve();
    await act(async () => {
      removal = result.current.remove(recentItem({ source: 'S', locations: ['a'] }));
    });
    vi.mocked(api.getFavorites).mockResolvedValueOnce([recentEntry({ name: 'L' })]);
    rerender({ speaker: 'Living' });
    await act(async () => Promise.resolve());
    expect(result.current.items).toHaveLength(1);
    await act(async () => {
      late.answer([]);
      await removal;
    });
    expect(result.current.items).toEqual([recentEntry({ name: 'L' })]);
  });

  it('keeps a write for the old speaker from invalidating the new read', async () => {
    let finishWrite: () => void = vi.fn();
    vi.mocked(api.addFavorite).mockReturnValueOnce(
      new Promise<void>((resolve) => {
        finishWrite = resolve;
      })
    );
    const living = held();
    vi.mocked(api.getFavorites)
      .mockReset()
      .mockResolvedValueOnce([])
      .mockReturnValueOnce(living.read);
    const { result, rerender } = renderHook(({ speaker }) => useFavorites(speaker, vi.fn()), {
      initialProps: { speaker: 'Kitchen' },
    });
    await act(async () => Promise.resolve());
    let write: Promise<void> = Promise.resolve();
    act(() => {
      write = result.current.add({ source: 'TUNEIN', location: 's1', name: 'New', art: '' });
    });
    rerender({ speaker: 'Living' });
    await act(async () => {
      finishWrite();
      await write;
    });
    await act(async () => {
      living.answer([recentEntry({ name: 'Living' })]);
      await Promise.resolve();
    });
    expect(result.current.loading).toBe(false);
    expect(result.current.items).toEqual([recentEntry({ name: 'Living' })]);
  });

  it('retries a delayed write refresh after returning to its speaker', async () => {
    vi.useFakeTimers();
    let finishWrite: () => void = vi.fn();
    vi.mocked(api.addFavorite).mockReturnValueOnce(
      new Promise<void>((resolve) => {
        finishWrite = resolve;
      })
    );
    const current = held();
    vi.mocked(api.getFavorites)
      .mockReset()
      .mockResolvedValueOnce([])
      .mockResolvedValueOnce([])
      .mockReturnValueOnce(current.read)
      .mockResolvedValueOnce(null)
      .mockResolvedValueOnce([recentEntry({ name: 'New' })]);
    const { result, rerender } = renderHook(({ speaker }) => useFavorites(speaker, vi.fn()), {
      initialProps: { speaker: 'Kitchen' },
    });
    await act(async () => vi.advanceTimersByTimeAsync(0));
    let write: Promise<void> = Promise.resolve();
    act(() => {
      write = result.current.add({ source: 'TUNEIN', location: 's1', name: 'New', art: '' });
    });
    rerender({ speaker: 'Living' });
    await act(async () => vi.advanceTimersByTimeAsync(0));
    rerender({ speaker: 'Kitchen' });
    await act(async () => {
      finishWrite();
      await write;
      current.answer([]);
    });
    await act(async () => vi.advanceTimersByTimeAsync(15000));
    expect(result.current.items).toEqual([recentEntry({ name: 'New' })]);
    expect(result.current.loading).toBe(false);
    vi.useRealTimers();
  });

  it('keeps a late read from bringing a removed favorite back', async () => {
    const late = held();
    vi.mocked(api.removeFavorite).mockResolvedValue(undefined);
    vi.mocked(api.getFavorites).mockReset();
    vi.mocked(api.getFavorites).mockResolvedValueOnce([
      recentEntry({ name: 'A' }),
      recentEntry({ name: 'B' }),
    ]);
    const { result } = renderHook(() => useFavorites('Kitchen', vi.fn()));
    await act(async () => Promise.resolve());
    vi.mocked(api.getFavorites).mockReturnValueOnce(late.read).mockResolvedValueOnce([]);
    const item = recentItem({ source: 'S', locations: ['a'] });
    let first: Promise<void> = Promise.resolve();
    await act(async () => {
      first = result.current.remove(item);
    });
    await act(async () => {
      await result.current.remove(item);
    });
    expect(result.current.items).toHaveLength(0);
    await act(async () => {
      late.answer([recentEntry({ name: 'B' })]);
      await first;
    });
    expect(result.current.items).toHaveLength(0);
  });

  it('keeps a slow first read from undoing a favorite added meanwhile', async () => {
    const first = held();
    vi.mocked(api.addFavorite).mockResolvedValue(undefined);
    vi.mocked(api.getFavorites).mockReset();
    vi.mocked(api.getFavorites)
      .mockReturnValueOnce(first.read)
      .mockResolvedValueOnce([recentEntry({ name: 'New' })]);
    const { result } = renderHook(() => useFavorites('Kitchen', vi.fn()));
    await act(async () =>
      result.current.add({ source: 'TUNEIN', location: 's1', name: 'New', art: '' })
    );
    expect(result.current.items).toEqual([recentEntry({ name: 'New' })]);
    await act(async () => first.answer([]));
    expect(result.current.items).toEqual([recentEntry({ name: 'New' })]);
  });

  // A favorite saved on another phone while this page was out of sight.
  it('reads the list again when the page is back on screen', async () => {
    vi.useFakeTimers();
    vi.mocked(api.getFavorites)
      .mockReset()
      .mockResolvedValueOnce([recentEntry({ name: 'Jazz' })])
      .mockResolvedValue([recentEntry({ name: 'Jazz' }), recentEntry({ name: 'Rock' })]);
    const { result, unmount } = renderHook(() => useFavorites('Kitchen', vi.fn()));
    await act(async () => vi.advanceTimersByTimeAsync(0));
    expect(result.current.items).toHaveLength(1);
    const turn = () =>
      act(() => {
        document.dispatchEvent(new Event('visibilitychange'));
      });
    const state = vi.spyOn(document, 'visibilityState', 'get').mockReturnValue('hidden');
    turn();
    state.mockReturnValue('visible');
    turn();
    await act(async () => vi.advanceTimersByTimeAsync(0));
    expect(result.current.items).toHaveLength(2);
    unmount();
    state.mockRestore();
    vi.useRealTimers();
  });
});
