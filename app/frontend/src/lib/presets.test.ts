// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { beforeEach, describe, expect, it, vi } from 'vitest';
import * as api from './api';
import {
  alarmsAfterCopy,
  copyable,
  copyChanges,
  replacePresets,
  storing,
  type Slots,
} from './presets';
import type { Preset, WakeAlarm } from './types';

vi.mock('./api', () => ({
  getPresets: vi.fn(),
  storePreset: vi.fn(),
  storeScenePreset: vi.fn(),
  storeSpotifyPreset: vi.fn(),
  storePodcastPreset: vi.fn(),
  clearPreset: vi.fn(),
}));

const station = (slot: number, id: string, logo = ''): Preset => ({
  slot,
  source: 'TUNEIN',
  name: `Station ${id}`,
  tuneInId: id,
  location: `/v1/playback/station/${id}`,
  logo,
});
const spotify = (slot: number, uri: string): Preset => ({
  slot,
  source: 'SPOTIFY',
  name: uri,
  tuneInId: null,
  location: uri,
  logo: '/api/spotify/images/ab67',
});
const other = (slot: number): Preset => ({
  slot,
  source: 'STORED_MUSIC',
  name: 'Folder',
  tuneInId: null,
  location: '4$1',
  logo: '',
});
const alarm: WakeAlarm = { id: 'a', enabled: true, time: '07:00', days: [], slot: 1 };

beforeEach(() => {
  vi.resetAllMocks();
});

describe('a scene on a preset', () => {
  // Every speaker has the scenes, so its id is enough.
  it('goes to another speaker by its id', async () => {
    const dinner = { ...other(2), source: 'SCENE', name: 'Dinner', location: 'dinner' };
    expect(copyable([null, dinner])).toEqual({ can: [2], cannot: [] });
    vi.mocked(api.getPresets).mockResolvedValue([null, null]);
    await replacePresets('office', [2], { expected: [null, null], wanted: [null, dinner] });
    expect(api.storeScenePreset).toHaveBeenCalledWith(
      2,
      { id: 'dinner', name: 'Dinner' },
      'office'
    );
  });
});

describe('copyChanges', () => {
  it('names the slots that play something else there, an empty one included', () => {
    const from = [station(1, 's1'), station(2, 's2'), station(3, 's3')];
    expect(copyChanges(from, [station(1, 's1'), station(2, 's9'), null])).toEqual([2, 3]);
  });

  it('leaves a slot alone that is empty here', () => {
    expect(copyChanges([null, station(2, 's2')], [station(1, 's9'), null])).toEqual([2]);
  });

  it('does not count a preset no other speaker can take', () => {
    const from = [other(1), spotify(2, 'spotify:album:a')];
    expect(copyable(from)).toEqual({ can: [2], cannot: [1] });
    expect(copyChanges(from, [null, null])).toEqual([2]);
  });
});

describe('alarmsAfterCopy', () => {
  it('is the preset an alarm plays instead', () => {
    const kink = station(1, 's1');
    expect(alarmsAfterCopy([alarm], [kink], [station(1, 's9')])).toEqual([
      { time: '07:00', plays: kink },
    ]);
  });

  it('is nothing for an alarm that is off, or that plays the same', () => {
    const off = { ...alarm, enabled: false };
    expect(alarmsAfterCopy([off], [station(1, 's1')], [null])).toEqual([]);
    const to = [station(1, 's1'), null];
    expect(alarmsAfterCopy([alarm], [null, station(2, 's2')], to)).toEqual([]);
  });

  // An alarm on an empty preset plays the first one there is.
  it('follows an alarm whose own preset is empty', () => {
    const first = station(1, 's1');
    const to = [null, station(2, 's9'), null];
    expect(alarmsAfterCopy([{ ...alarm, slot: 3 }], [first], to)).toEqual([
      { time: '07:00', plays: first },
    ]);
  });

  it('leaves out an alarm that plays something of its own', () => {
    const item = { source: 'TUNEIN', name: 'Jazz', location: 's5', art: '' };
    const own: WakeAlarm = { id: 'b', enabled: true, time: '08:00', days: [], item };
    expect(alarmsAfterCopy([own], [station(1, 's1')], [station(1, 's9')])).toEqual([]);
  });
});

describe('replacePresets', () => {
  const holds = (slots: Slots | null) =>
    vi.mocked(api.getPresets).mockResolvedValue(slots && [...slots]);

  it('stores each kind of preset with its name and picture', async () => {
    const stream = { ...station(3, 'http://radio.local/live'), logo: 'https://radio.local/l.png' };
    const wanted = [station(1, 's1'), spotify(2, 'spotify:album:a'), stream];
    const expected = [null, null, null];
    holds(expected);
    expect(await replacePresets('b', [1, 2, 3], { expected, wanted })).toEqual({
      done: [1, 2, 3],
      failed: [],
      changed: [],
    });
    expect(api.storePreset).toHaveBeenCalledWith(
      1,
      { tuneInId: 's1', name: 'Station s1', logo: '' },
      'b'
    );
    expect(api.storeSpotifyPreset).toHaveBeenCalledWith(
      2,
      expect.objectContaining({ uri: 'spotify:album:a', logo: '/api/spotify/images/ab67' }),
      'b'
    );
    expect(api.storePreset).toHaveBeenCalledWith(
      3,
      {
        tuneInId: 'http://radio.local/live',
        name: 'Station http://radio.local/live',
        logo: 'https://radio.local/l.png',
      },
      'b'
    );
  });

  it('leaves a preset alone that somebody changed meanwhile', async () => {
    holds([station(1, 's5')]);
    const presets = { expected: [station(1, 's9')], wanted: [station(1, 's1')] };
    expect((await replacePresets('b', [1], presets)).changed).toEqual([1]);
    expect(api.storePreset).not.toHaveBeenCalled();
  });

  it('empties a slot again that was empty', async () => {
    holds([station(1, 's1')]);
    const presets = { expected: [station(1, 's1')], wanted: [null] };
    expect((await replacePresets('b', [1], presets)).done).toEqual([1]);
    expect(api.clearPreset).toHaveBeenCalledWith(1, 'b');
  });

  it('goes on after a preset the speaker refuses', async () => {
    holds([null, null]);
    vi.mocked(api.storePreset).mockRejectedValueOnce(
      Object.assign(new Error('no'), { status: 400 })
    );
    const presets = { expected: [null, null], wanted: [station(1, 's1'), station(2, 's2')] };
    expect(await replacePresets('b', [1, 2], presets)).toEqual({
      done: [2],
      failed: [1],
      changed: [],
    });
  });

  it('stops asking a speaker that dropped out', async () => {
    holds([null, null, null]);
    vi.mocked(api.storePreset)
      .mockResolvedValueOnce(null)
      .mockRejectedValueOnce(new Error('timeout'));
    const wanted = [station(1, 's1'), station(2, 's2'), station(3, 's3')];
    const expected = [null, null, null];
    expect(await replacePresets('b', [1, 2, 3], { expected, wanted })).toEqual({
      done: [1],
      failed: [2, 3],
      changed: [],
    });
    expect(api.storePreset).toHaveBeenCalledTimes(2);
  });

  it('changes nothing on a speaker that does not say what it holds', async () => {
    holds(null);
    const presets = { expected: [null], wanted: [station(1, 's1')] };
    expect((await replacePresets('b', [1], presets)).failed).toEqual([1]);
    expect(api.storePreset).not.toHaveBeenCalled();
  });
});

describe('a podcast on a preset', () => {
  it('is copied with what it starts', async () => {
    const location = 'new:https://pod.example/feed';
    const podcast = { ...other(1), source: 'PODCAST', name: 'De Ochtend', location };
    expect(copyable([podcast]).can).toHaveLength(1);
    await storing(3, podcast, 'office')?.();
    expect(api.storePodcastPreset).toHaveBeenCalledWith(3, podcast, 'office');
  });
});
