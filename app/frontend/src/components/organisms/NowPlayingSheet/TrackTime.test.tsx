// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { act, render, screen } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { clock, TrackTime } from './TrackTime';
import * as playback from '../../../lib/api/playback';

afterEach(() => vi.restoreAllMocks());

const showWith = async (durationMs: number) => {
  vi.spyOn(playback, 'trackPosition').mockResolvedValue({
    positionMs: 65000,
    durationMs,
    seekable: false,
  });
  const out = render(
    <TrackTime playing={false} track="a" readKey="">
      <i>art</i>
    </TrackTime>
  );
  await act(async () => {
    await Promise.resolve();
  });
  return out;
};

describe('TrackTime', () => {
  it('writes times the way a player does', () => {
    expect(clock(0)).toBe('0:00');
    expect(clock(65000)).toBe('1:05');
    expect(clock(3665000)).toBe('1:01:05');
  });

  it('shows how far a track is: a line on the artwork, the time played and the time left', async () => {
    await showWith(180000);
    expect(screen.getByText('art')).toBeTruthy();
    expect(screen.getByText('1:05')).toBeTruthy();
    expect(screen.getByText('−1:55')).toBeTruthy();
    const bar = screen.getByRole('progressbar', { name: 'Position in track' });
    expect(bar).toHaveAttribute('aria-valuenow', '65000');
    expect(bar).toHaveAttribute('aria-valuemax', '180000');
    expect(bar).toHaveAttribute('aria-valuetext', '1:05 / 3:00');
    // Only shown: nothing to drag.
    expect(screen.queryByRole('slider')).toBeNull();
  });

  it("drops the last track's time on a new track, and keeps it over a pause", async () => {
    const read = vi.spyOn(playback, 'trackPosition').mockResolvedValue({
      positionMs: 65000,
      durationMs: 180000,
      seekable: false,
    });
    const { rerender } = render(
      <TrackTime playing track="one" readKey="PLAY_STATE">
        <i>art</i>
      </TrackTime>
    );
    await act(async () => {
      await Promise.resolve();
    });
    rerender(
      <TrackTime playing={false} track="one" readKey="PAUSE_STATE">
        <i>art</i>
      </TrackTime>
    );
    expect(screen.getByText('−1:55')).toBeTruthy();
    read.mockReturnValue(
      new Promise(() => {
        // the new track's answer is still on its way
      })
    );
    rerender(
      <TrackTime playing track="two" readKey="PLAY_STATE">
        <i>art</i>
      </TrackTime>
    );
    expect(screen.queryByText('−1:55')).toBeNull();
    expect(screen.queryByRole('progressbar')).toBeNull();
  });

  it('keeps the time of a title with a line in it over a pause, under a name of its own', async () => {
    vi.spyOn(playback, 'trackPosition').mockResolvedValue({
      positionMs: 65000,
      durationMs: 180000,
      seekable: true,
    });
    const at = (track: string, playing: boolean) => (
      <TrackTime playing={playing} track={track} readKey={String(playing)} label="Place">
        <i>art</i>
      </TrackTime>
    );
    const { rerender } = render(at('One | Two', true));
    expect(await screen.findByRole('progressbar', { name: 'Place' })).toBeTruthy();
    rerender(at('One | Two', false));
    expect(screen.getByText('1:05')).toBeTruthy();
    rerender(at('One | Three', false));
    expect(screen.queryByText('1:05')).toBeNull();
    expect(await screen.findByText('1:05')).toBeTruthy();
  });

  it('goes along with a skip at once, and reads the place when it is done', async () => {
    const read = vi.spyOn(playback, 'trackPosition');
    const answer = (positionMs: number) =>
      read.mockResolvedValueOnce({ positionMs, durationMs: 180000, seekable: true });
    const at = (moved: number, done: number) => (
      <TrackTime playing={false} track="a" readKey={String(done)} moved={moved}>
        <i>art</i>
      </TrackTime>
    );
    answer(65000);
    const { rerender } = render(at(0, 0));
    expect(await screen.findByText('1:05')).toBeTruthy();
    rerender(at(30000, 0));
    expect(screen.getByText('1:35')).toBeTruthy();
    rerender(at(-90000, 0));
    expect(screen.getByText('0:00')).toBeTruthy();
    rerender(at(900000, 0));
    expect(screen.getByText('−0:00')).toBeTruthy();
    expect(read).toHaveBeenCalledOnce();
    answer(95000);
    rerender(at(900000, 1));
    expect(await screen.findByText('1:35')).toBeTruthy();
  });

  it('shows the artwork alone for a stream without an end', async () => {
    await showWith(0);
    expect(screen.getByText('art')).toBeTruthy();
    expect(screen.queryByRole('progressbar')).toBeNull();
    expect(screen.queryByText('1:05')).toBeNull();
  });

  it('does not ask the speaker while the page is hidden, and asks the moment it shows', async () => {
    vi.useFakeTimers();
    let state: DocumentVisibilityState = 'visible';
    Object.defineProperty(document, 'visibilityState', { configurable: true, get: () => state });
    try {
      const read = vi.spyOn(playback, 'trackPosition').mockResolvedValue({
        positionMs: 65000,
        durationMs: 180000,
        seekable: false,
      });
      render(
        <TrackTime playing={false} track="a" readKey="">
          <i>art</i>
        </TrackTime>
      );
      expect(read).toHaveBeenCalledOnce();
      act(() => {
        state = 'hidden';
        document.dispatchEvent(new Event('visibilitychange'));
      });
      await act(async () => vi.advanceTimersByTimeAsync(60000));
      expect(read).toHaveBeenCalledOnce();
      // The read it makes then answers before the test ends.
      await act(async () => {
        state = 'visible';
        document.dispatchEvent(new Event('visibilitychange'));
        await vi.advanceTimersByTimeAsync(0);
      });
      expect(read).toHaveBeenCalledTimes(2);
    } finally {
      state = 'visible';
      vi.useRealTimers();
    }
  });
});
