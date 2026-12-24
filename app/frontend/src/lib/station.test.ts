// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { describe, it, expect } from 'vitest';
import { sameStation, activePresetIndex, firstStation } from './station';
import type { Preset, PlayerStation } from './types';

const preset = (slot: number, name: string, tuneInId: string): Preset => ({
  slot,
  name,
  tuneInId,
  location: tuneInId,
  logo: '',
});
const playing = (name: string, tuneInId: string | null): PlayerStation => ({
  name,
  art: '',
  tuneInId,
  track: '',
  artist: '',
});

describe('sameStation', () => {
  it('matches on word boundaries, not substrings', () => {
    expect(sameStation('Radio 1', 'NPO Radio 1')).toBe(true);
    expect(sameStation('Radio 1', 'Radio 10')).toBe(false);
    expect(sameStation('Jazz', 'Jazz')).toBe(true);
    expect(sameStation('', 'x')).toBe(false);
  });
});

describe('a scene on a preset', () => {
  const scene = { ...preset(1, 'Jazz', ''), source: 'SCENE', tuneInId: null };

  it('is no station that plays, though it may be called after one', () => {
    expect(activePresetIndex([scene, preset(2, 'Jazz', 's1')], playing('Jazz', 's1'))).toBe(1);
    expect(activePresetIndex([scene], playing('Jazz', null))).toBe(-1);
  });

  it('is not what a speaker that is switched on starts by itself', () => {
    expect(firstStation([null, scene, preset(3, 'Jazz', 's1')])).toBe(2);
    expect(firstStation([scene])).toBe(-1);
  });
});

describe('activePresetIndex', () => {
  const presets = [
    preset(1, 'Radio 1', 's1'),
    preset(2, 'NPO Radio 1', 's2'),
    null,
    preset(4, 'Jazz FM', 's3'),
  ];

  it('prefers an exact TuneIn-id match', () => {
    expect(activePresetIndex(presets, playing('whatever', 's3'))).toBe(3);
  });

  it('prefers an exact name over a looser one (no double highlight)', () => {
    // "NPO Radio 1" is a word-boundary superset of "Radio 1", so a loose match
    // would hit both slots 0 and 1; the exact name must win slot 1 alone.
    expect(activePresetIndex(presets, playing('NPO Radio 1', null))).toBe(1);
  });

  it('returns -1 when a loose match is ambiguous', () => {
    // "NPO Radio 1 Extra" word-boundary-contains both "Radio 1" and "NPO Radio 1"
    // and equals neither exactly -> refuse to guess rather than light up two tiles.
    expect(activePresetIndex(presets, playing('NPO Radio 1 Extra', null))).toBe(-1);
  });

  it('returns a unique loose match', () => {
    expect(activePresetIndex(presets, playing('Jazz FM London', null))).toBe(3);
  });

  it('returns -1 when nothing plays', () => {
    expect(activePresetIndex(presets, null)).toBe(-1);
  });

  // Same name, different known ids: not the same station.
  it('does not light a same-named preset whose TuneIn id differs', () => {
    const jazz = [preset(1, 'Jazz FM', 's100')];
    expect(activePresetIndex(jazz, playing('Jazz FM', 's200'))).toBe(-1);
    expect(activePresetIndex(jazz, playing('Jazz FM', null))).toBe(0);
  });
});
