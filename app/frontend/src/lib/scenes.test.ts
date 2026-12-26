// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { describe, expect, it } from 'vitest';
import { scene } from '../hooks/testFixtures';
import { makeT } from './i18n';
import { sceneLine, sceneMissing, sceneSentence } from './scenes';

const t = makeT('en');
const kitchen = { id: 'kitchen', name: 'Kitchen', volume: 24 };
const office = { id: 'office', name: 'Office', volume: 10 };
const attic = { id: 'attic', name: 'Attic' };

describe('sceneLine', () => {
  it('names what plays, where and how loud', () => {
    expect(sceneLine(scene(), [kitchen, office], t)).toBe('Jazz · Kitchen · 24');
    const both = scene({ rooms: [kitchen, office] });
    expect(sceneLine(both, [kitchen, office, attic], t)).toBe('Jazz · Kitchen and Office · 10–24');
    expect(sceneSentence(scene(), [kitchen, office], t)).toBe('Jazz · Kitchen · volume 24');
  });

  it('says everywhere for all speakers, but not for the only one', () => {
    const both = scene({ rooms: [kitchen, office] });
    expect(sceneLine(both, [kitchen, office], t)).toBe('Jazz · everywhere · 10–24');
    expect(sceneLine(scene(), [kitchen], t)).toBe('Jazz · Kitchen · 24');
  });

  it('uses the name a speaker has now, and the stored one while it is away', () => {
    const both = scene({ rooms: [kitchen, office] });
    const line = sceneLine(both, [{ id: 'kitchen', name: 'Cuisine' }, attic], t);
    expect(line).toBe('Jazz · Cuisine and Office · 10–24');
  });
});

describe('sceneMissing', () => {
  it('names the speakers a scene goes without, and why', () => {
    expect(sceneMissing([{ id: 'a', name: 'Attic', state: 'playing' }], t)).toBe('');
    const rooms = [
      { id: 'a', name: 'Attic', state: 'offline' },
      { id: 'b', name: 'Bath', state: 'offline' },
      { id: 'c', name: 'Cellar', state: 'failed' },
    ] as const;
    expect(sceneMissing(rooms, t)).toBe('Attic, Bath: Not responding. Cellar: doesn’t play along');
  });

  it('says to link Spotify when none of the speakers of a Spotify scene is', () => {
    const rooms = [
      { id: 'a', name: 'Attic', state: 'failed', reason: 'spotifyNotLinked' },
      { id: 'b', name: 'Bath', state: 'failed', reason: 'spotifyNotLinked' },
      { id: 'c', name: 'Cellar', state: 'offline' },
    ] as const;
    expect(sceneMissing(rooms, t)).toBe(
      'Cellar: Not responding. Attic, Bath: Spotify isn’t available. Pick Attic once in the Spotify app'
    );
  });
});
