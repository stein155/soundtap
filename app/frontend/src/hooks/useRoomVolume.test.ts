// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { afterEach, describe, expect, it, vi } from 'vitest';
import { renderHook } from '@testing-library/react';
import { useRoomVolume } from './useRoomVolume';
import type { SelectedRoom } from './useSelectedRoom';
import { room, selectedRoom } from './testFixtures';
import { must } from '../test/must';

vi.mock('../lib/api', () => ({
  setVolume: vi.fn(async () => Promise.resolve()),
  getVolume: vi.fn(async () => Promise.resolve(null)),
}));

const selection = (volume: number): SelectedRoom => {
  const lead = room({ id: 'a', volume });
  return selectedRoom({ lead, rooms: [lead] });
};

describe('useRoomVolume', () => {
  afterEach(async () => {
    const api = await import('../lib/api');
    vi.mocked(api.getVolume).mockReset();
    vi.useRealTimers();
  });

  it('counts a volume change from elsewhere, so a late unmute level is dropped', () => {
    const { result, rerender } = renderHook(({ s }) => useRoomVolume(s, false), {
      initialProps: { s: selection(0) },
    });
    const stamp = result.current.volumeStamp('a');
    rerender({ s: selection(0) });
    expect(result.current.volumeStamp('a')).toBe(stamp);
    rerender({ s: selection(50) });
    expect(result.current.volumeStamp('a')).not.toBe(stamp);
  });

  const group = (
    ids: string[],
    volume: number,
    changeVolume = vi.fn(),
    patch = vi.fn()
  ): SelectedRoom => {
    const rooms = ids.map((id) => room({ id, name: id, volume }));
    return selectedRoom({
      lead: must(rooms[0], 'a leader'),
      members: rooms.slice(1),
      live: { changeVolume },
      roomsState: { patch },
      rooms,
    });
  };

  for (const sync of [true, false]) {
    it(`starts a new drag for another group within the drag time (syncVolume ${String(sync)})`, () => {
      const changeVolume = vi.fn();
      const patch = vi.fn();
      const { result, rerender } = renderHook(({ s }) => useRoomVolume(s, sync), {
        initialProps: { s: group(['a1', 'a2'], 20, changeVolume, patch) },
      });
      result.current.setGroupVolume(21);
      rerender({ s: group(['b1', 'b2'], 70, changeVolume, patch) });
      changeVolume.mockClear();
      patch.mockClear();
      result.current.setGroupVolume(71);
      if (sync) expect(changeVolume).toHaveBeenCalledWith(71, { group: true });
      else expect(changeVolume).toHaveBeenCalledWith(71);
      expect(patch).toHaveBeenCalledWith('b2', { volume: 71 });
    });
  }

  // A mute shows the room silent without a volume write: the speaker keeps its level.
  it('shows a level without sending it', async () => {
    const api = await import('../lib/api');
    vi.mocked(api.setVolume).mockClear();
    const changeVolume = vi.fn();
    const showVolume = vi.fn();
    const patch = vi.fn();
    const s = group(['a', 'b'], 30, changeVolume, patch);
    s.live.showVolume = showVolume;
    const { result } = renderHook(() => useRoomVolume(s, false));
    const stamp = result.current.volumeStamp('a');
    result.current.showRoomVolume(must(s.lead, 'the lead'), 0);
    result.current.showRoomVolume(must(s.members[0], 'the follower'), 0);
    expect(showVolume).toHaveBeenCalledWith(0);
    expect(patch).toHaveBeenCalledWith('b', { volume: 0 });
    expect(changeVolume).not.toHaveBeenCalled();
    expect(api.setVolume).not.toHaveBeenCalled();
    expect(result.current.volumeStamp('a')).not.toBe(stamp);
  });

  // A speaker holds a level under its owner's maximum volume (ADR 0156), and pushes nothing when
  // that leaves its level as it was: the row shows the level the speaker answers it set.
  it('shows another room at the level its maximum volume held it to', async () => {
    const api = await import('../lib/api');
    vi.mocked(api.setVolume).mockImplementationOnce(async () => Promise.resolve({ volume: 40 }));
    const patch = vi.fn();
    const s = group(['a', 'b'], 40, vi.fn(), patch);
    const { result } = renderHook(() => useRoomVolume(s, false));
    result.current.setRoomVolume(must(s.members[0], 'the follower'), 80);
    expect(patch).toHaveBeenCalledWith('b', { volume: 80 });
    await vi.waitFor(() => expect(patch).toHaveBeenLastCalledWith('b', { volume: 40 }));
  });

  it('leaves a room alone when the answer is to a level it has since moved on from', async () => {
    const api = await import('../lib/api');
    const answers: ((body: unknown) => void)[] = [];
    vi.mocked(api.setVolume).mockImplementationOnce(
      async () =>
        new Promise((done) => {
          answers.push(done);
        })
    );
    const patch = vi.fn();
    const s = group(['a', 'b'], 40, vi.fn(), patch);
    const { result } = renderHook(() => useRoomVolume(s, false));
    const follower = must(s.members[0], 'the follower');
    result.current.setRoomVolume(follower, 80);
    result.current.showRoomVolume(follower, 0);
    must(answers[0], 'the write')({ volume: 40 });
    await new Promise((done) => {
      setTimeout(done, 10);
    });
    expect(patch).toHaveBeenLastCalledWith('b', { volume: 0 });
  });

  // With volume sync on the leader steps its followers itself. One its own maximum volume holds
  // (ADR 0156) stays where it is and pushes nothing: once the drag rests, it is read back.
  it('draws a follower its maximum holds at the level it holds, once a synced drag rests', async () => {
    vi.useFakeTimers();
    const api = await import('../lib/api');
    vi.mocked(api.getVolume).mockImplementation(async (speaker) =>
      Promise.resolve(speaker === 'b' ? 40 : null)
    );
    const patch = vi.fn();
    const s = group(['a', 'b'], 40, vi.fn(), patch);
    const { result } = renderHook(() => useRoomVolume(s, true));
    result.current.setGroupVolume(80);
    expect(patch).toHaveBeenLastCalledWith('b', { volume: 80 });
    await vi.advanceTimersByTimeAsync(5000);
    expect(patch).toHaveBeenLastCalledWith('b', { volume: 40 });
  });

  it('reads no follower back while a synced drag goes on, nor one the page has moved since', async () => {
    vi.useFakeTimers();
    const api = await import('../lib/api');
    vi.mocked(api.getVolume).mockImplementation(async () => Promise.resolve(40));
    const patch = vi.fn();
    const s = group(['a', 'b'], 40, vi.fn(), patch);
    const { result } = renderHook(() => useRoomVolume(s, true));
    for (const level of [60, 70, 80]) {
      result.current.setGroupVolume(level);
      // eslint-disable-next-line no-await-in-loop -- a drag is one step after the other
      await vi.advanceTimersByTimeAsync(500);
    }
    expect(api.getVolume).not.toHaveBeenCalled();
    result.current.showRoomVolume(must(s.members[0], 'the follower'), 0);
    await vi.advanceTimersByTimeAsync(5000);
    expect(patch).toHaveBeenLastCalledWith('b', { volume: 0 });
  });

  it('still reads a follower back when another group is dragged before it rests', async () => {
    vi.useFakeTimers();
    const api = await import('../lib/api');
    vi.mocked(api.getVolume).mockImplementation(async (speaker) =>
      Promise.resolve(speaker === 'a2' ? 40 : null)
    );
    const patch = vi.fn();
    const { result, rerender } = renderHook(({ s }) => useRoomVolume(s, true), {
      initialProps: { s: group(['a1', 'a2'], 40, vi.fn(), patch) },
    });
    result.current.setGroupVolume(80);
    rerender({ s: group(['b1', 'b2'], 20, vi.fn(), patch) });
    result.current.setGroupVolume(30);
    await vi.advanceTimersByTimeAsync(5000);
    expect(patch).toHaveBeenCalledWith('a2', { volume: 40 });
  });

  it('draws nothing from a read back that a push for the follower overtook', async () => {
    vi.useFakeTimers();
    const api = await import('../lib/api');
    vi.mocked(api.getVolume).mockImplementation(async () => Promise.resolve(40));
    const patch = vi.fn();
    const rooms = ['a', 'b'].map((id) => room({ id, name: id, volume: 40 }));
    const s = selectedRoom({
      lead: must(rooms[0], 'a leader'),
      members: rooms.slice(1),
      roomsState: { patch, readMark: () => () => false },
      rooms,
    });
    const { result } = renderHook(() => useRoomVolume(s, true));
    result.current.setGroupVolume(80);
    await vi.advanceTimersByTimeAsync(5000);
    expect(api.getVolume).toHaveBeenCalled();
    expect(patch).toHaveBeenLastCalledWith('b', { volume: 80 });
  });
});
