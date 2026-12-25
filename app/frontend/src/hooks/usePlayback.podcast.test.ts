// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { act, renderHook } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import * as api from '../lib/api';
import type { Player } from '../lib/types';
import { usePlayback } from './usePlayback';
import type { SelectedRoom } from './useSelectedRoom';
import { nowPlaying, preset, room, selectedRoom } from './testFixtures';

vi.mock('../lib/api', () => ({
  getPresets: vi.fn(),
  playPodcast: vi.fn(),
  playPreset: vi.fn(),
  skipKey: vi.fn(),
  storePodcastPreset: vi.fn(),
  storePreset: vi.fn(),
}));
vi.mock('../lib/i18n', () => ({ useI18n: () => ({ t: (key: string) => key }) }));

const feed = 'https://pod.example/feed';
const show = { feed, name: 'De Ochtend', art: '' };
const playing = (episode: string, status: Player['status'] = 'playing'): Player => ({
  status,
  station: {
    name: show.name,
    art: '',
    tuneInId: null,
    track: 'Kerst',
    artist: show.name,
    podcast: { feed, episode },
  },
});
const on = (live: Partial<SelectedRoom['live']>) =>
  selectedRoom({ speaker: 'kitchen', lead: room({ now: nowPlaying({ source: 'UPNP' }) }), live });
const refused = (status: number, code = '') =>
  Object.assign(new Error('no'), { status, ...(code ? { code } : {}) });

beforeEach(() => {
  vi.clearAllMocks();
  vi.mocked(api.playPodcast).mockResolvedValue(null);
  vi.mocked(api.playPreset).mockResolvedValue(null);
  vi.mocked(api.skipKey).mockResolvedValue(null);
});
afterEach(() => vi.useRealTimers());

describe('usePlayback on a podcast', () => {
  it('shows an episode as one from the tap on, and a preset with a show too', async () => {
    const selected = on({ presets: [preset({ source: 'PODCAST', location: `new:${feed}` })] });
    const { result } = renderHook(() => usePlayback(selected, () => vi.fn()));
    await act(async () => result.current.playShow(show, { id: 'e2', title: 'Kerst' }));
    expect(selected.live.playOptimistic).toHaveBeenCalledWith(
      expect.objectContaining({ source: 'UPNP', podcast: { feed, episode: 'e2' } })
    );
    await act(async () => result.current.playSlot(1));
    expect(selected.live.playOptimistic).toHaveBeenLastCalledWith(
      expect.objectContaining({ source: 'UPNP', podcast: { feed, episode: '' } })
    );
  });

  it.each([
    [refused(502, 'feed_failed'), 'podFailAway'],
    [refused(404), 'podFailGone'],
  ])('says it when the podcast is what fails', async (err, why) => {
    vi.mocked(api.playPodcast).mockRejectedValue(err);
    const [report, block] = [vi.fn(), vi.fn()];
    const selected = on({});
    const { result } = renderHook(() => usePlayback(selected, () => report, undefined, block));
    await act(async () => result.current.playShow(show, { id: 'e2', title: 'Kerst' }));
    expect(block).toHaveBeenCalledWith(why);
    expect(report).not.toHaveBeenCalled();
    expect(selected.live.cancelPending).toHaveBeenCalledOnce();
  });

  it('leaves a speaker that does not answer to the reporter', async () => {
    vi.mocked(api.playPodcast).mockRejectedValue(refused(500));
    const [report, block] = [vi.fn(), vi.fn()];
    const { result } = renderHook(() => usePlayback(on({}), () => report, undefined, block));
    await act(async () => result.current.playShow(show));
    expect(report).toHaveBeenCalledOnce();
    expect(block).not.toHaveBeenCalled();
  });

  it('says an episode it gave up on did not start', () => {
    const block = vi.fn();
    const gaveUp = { ...show, tuneInId: null, logo: '', since: 0, prevName: '' };
    const selected = on({ gaveUp: { ...gaveUp, podcast: { feed, episode: 'e2' } } });
    renderHook(() => usePlayback(selected, () => vi.fn(), undefined, block));
    expect(block).toHaveBeenCalledWith('podFailOther');
  });

  it('goes on a held preset at once, to go on where it was left', async () => {
    const was = preset({ slot: 2, tuneInId: 's1', name: 'Jazz' });
    const notify = vi.fn();
    const player = playing('e2');
    if (player.station) player.station.art = 'a.jpg';
    const selected = on({ player, presets: [null, was] });
    const { result } = renderHook(() => usePlayback(selected, () => vi.fn(), notify));
    await act(async () => result.current.storeCurrent(2));
    expect(api.storePodcastPreset).toHaveBeenCalledWith(
      2,
      { name: show.name, location: `resume:${feed}`, logo: 'a.jpg' },
      'kitchen'
    );
    expect(api.storePreset).not.toHaveBeenCalled();
    expect(notify).toHaveBeenCalledWith('presetStored', expect.anything());
  });

  it('held on a second preset, starts what the preset it is on starts', async () => {
    const other = preset({ slot: 1, source: 'PODCAST', location: 'new:https://pod.example/b' });
    const first = preset({ slot: 2, source: 'PODCAST', location: `latest:${feed}` });
    const selected = on({ player: playing('e2'), presets: [other, first] });
    const { result } = renderHook(() => usePlayback(selected, () => vi.fn()));
    await act(async () => result.current.storeCurrent(3));
    expect(api.storePodcastPreset).toHaveBeenCalledWith(
      3,
      expect.objectContaining({ location: `latest:${feed}` }),
      'kitchen'
    );
  });

  it('leaves a held preset the speaker refuses to the reporter', async () => {
    vi.mocked(api.storePodcastPreset).mockRejectedValueOnce(refused(500));
    const [report, notify] = [vi.fn(), vi.fn()];
    const selected = on({ player: playing('e2') });
    const { result } = renderHook(() => usePlayback(selected, () => report, notify));
    await act(async () => result.current.storeCurrent(2));
    expect(report).toHaveBeenCalledOnce();
    expect(notify).not.toHaveBeenCalled();
  });

  it('can be held for a preset, stored with a way back', async () => {
    const was = preset({ slot: 1, tuneInId: 's1', name: 'Jazz' });
    const notify = vi.fn();
    const selected = on({ player: playing('e2'), presets: [was] });
    const { result } = renderHook(() => usePlayback(selected, () => vi.fn(), notify));
    expect(result.current.canStore).toBe(true);
    const entry = { source: 'PODCAST', name: show.name, location: `new:${feed}`, art: 'a.jpg' };
    await act(async () => result.current.storePodcast(1, entry));
    expect(api.storePodcastPreset).toHaveBeenCalledWith(
      1,
      { name: show.name, location: `new:${feed}`, logo: 'a.jpg' },
      'kitchen'
    );
    expect(notify).toHaveBeenCalledWith('presetStored', expect.anything());
    vi.mocked(api.storePodcastPreset).mockRejectedValue(refused(500));
    await expect(result.current.storePodcast(1, entry)).rejects.toThrow('no');
    expect(notify).toHaveBeenCalledOnce();
  });

  it('is skipping, not starting, while it buffers after a skip', async () => {
    vi.useFakeTimers();
    const { result, rerender } = renderHook(
      (player: Player) => usePlayback(on({ player }), () => vi.fn()),
      { initialProps: playing('e2') }
    );
    expect(result.current.skipping).toBe(false);
    await act(async () => result.current.skip('next'));
    rerender(playing('e2', 'buffering'));
    expect(result.current.skipping).toBe(true);
    rerender(playing('e3', 'starting'));
    expect(result.current.skipping).toBe(false);
    rerender(playing('e2', 'buffering'));
    act(() => {
      vi.advanceTimersByTime(8000);
    });
    expect(result.current.skipping).toBe(false);
  });

  it('still connects when skipped before it plays', async () => {
    const selected = on({ player: playing('e2', 'starting') });
    const { result } = renderHook(() => usePlayback(selected, () => vi.fn()));
    await act(async () => result.current.skip('next'));
    expect(result.current.skipping).toBe(false);
  });
});
