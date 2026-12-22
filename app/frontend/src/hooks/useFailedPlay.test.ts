// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { describe, expect, it, vi } from 'vitest';
import { renderHook } from '@testing-library/react';
import { useFailedPlay } from './useFailedPlay';
import type { NowPlaying } from '../lib/types';

const now = (failed: boolean, stationName = 'A', playStatus = 'STOP_STATE') =>
  ({ standby: false, failed, stationName, playStatus }) as NowPlaying;

describe('useFailedPlay', () => {
  const start = (first: NowPlaying) => {
    const notify = vi.fn();
    const withdraw = vi.fn();
    const hook = renderHook(
      ({ speaker, np }: { speaker: string; np: NowPlaying }) =>
        useFailedPlay(speaker, np, notify, withdraw),
      { initialProps: { speaker: 'a', np: first } }
    );
    return { notify, withdraw, ...hook };
  };

  it('says so once, however often the speaker retries', () => {
    const { notify, rerender } = start(now(false, 'A', 'BUFFERING_STATE'));
    rerender({ speaker: 'a', np: now(true) });
    rerender({ speaker: 'a', np: now(false, 'A', 'BUFFERING_STATE') });
    rerender({ speaker: 'a', np: now(true) });
    expect(notify).toHaveBeenCalledTimes(1);
  });

  it('says so again for the next selection, and after it played', () => {
    const { notify, rerender } = start(now(false));
    rerender({ speaker: 'a', np: now(true) });
    rerender({ speaker: 'a', np: now(true, 'B') });
    expect(notify).toHaveBeenCalledTimes(2);
    rerender({ speaker: 'a', np: now(false, 'B', 'PLAY_STATE') });
    rerender({ speaker: 'a', np: now(true, 'B') });
    expect(notify).toHaveBeenCalledTimes(3);
  });

  // The toast would otherwise stay its full time over the next station as it connects.
  it('takes its toast back once another selection starts or it plays', () => {
    const { withdraw, rerender } = start(now(false));
    rerender({ speaker: 'a', np: now(true) });
    rerender({ speaker: 'a', np: now(false, 'A', 'BUFFERING_STATE') });
    expect(withdraw).not.toHaveBeenCalled(); // the speaker retries the same selection
    rerender({ speaker: 'a', np: now(false, 'B', 'BUFFERING_STATE') });
    expect(withdraw).toHaveBeenCalledTimes(1);
    expect(withdraw).toHaveBeenCalledWith('This couldn’t be played. Choose something else.');
    rerender({ speaker: 'a', np: now(true, 'B') });
    rerender({ speaker: 'a', np: now(false, 'B', 'PLAY_STATE') });
    expect(withdraw).toHaveBeenCalledTimes(2);
  });

  it('takes nothing back that it did not say', () => {
    const { withdraw, rerender } = start(now(false));
    rerender({ speaker: 'a', np: now(false, 'B', 'PLAY_STATE') });
    rerender({ speaker: 'a', np: now(false, 'C', 'PLAY_STATE') });
    expect(withdraw).not.toHaveBeenCalled();
  });

  it('stays quiet about a failure it did not see happen', () => {
    const { notify, rerender } = start(now(true));
    rerender({ speaker: 'b', np: now(false) });
    rerender({ speaker: 'a', np: now(true) });
    expect(notify).not.toHaveBeenCalled();
  });
});
