// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { describe, expect, it } from 'vitest';
import { startTrail, step } from './trail';

describe('the levels of a page', () => {
  it('go deeper on a new one and back on one it came from', () => {
    const list = startTrail('list');
    expect(list.way).toBe(0);
    const speaker = step(list, 'speaker');
    const sound = step(speaker, 'sound');
    expect([speaker.way, sound.way]).toEqual([1, 1]);
    expect(step(sound, 'speaker')).toEqual({ keys: ['list', 'speaker'], way: -1 });
    // Past more than one level at once, and deeper again from there.
    const top = step(sound, 'list');
    expect(top).toEqual({ keys: ['list'], way: -1 });
    expect(step(top, 'sound').way).toBe(1);
  });
});
