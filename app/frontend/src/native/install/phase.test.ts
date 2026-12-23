// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { describe, expect, it } from 'vitest';

import type { Phase } from './flow';
import { firstSpeaker, progress, screenOf, stoppable } from './phase';

const speaker = { name: 'Kitchen', type: 'SoundTouch 10', deviceID: '0123456789AB' };

describe('the install phase', () => {
  it('keeps one screen while only the figure moves on', () => {
    expect(screenOf(null, true, false)).toBe('address');
    expect(screenOf(null, false, true)).toBe('confirm');
    expect(screenOf(null, false, false)).toBe(screenOf({ kind: 'ap' }, false, false));
    const run = screenOf({ kind: 'reach' }, false, false);
    expect(screenOf({ kind: 'fetch', percent: 50 }, false, false)).toBe(run);
    expect(screenOf({ kind: 'restart', via: 'network' }, false, false)).toBe(run);
    expect(screenOf({ kind: 'failed', why: 'x' }, false, false)).not.toBe(run);
  });

  it.each<[Phase, number, string, boolean]>([
    [{ kind: 'reach' }, 0, 'preparing', true],
    [{ kind: 'http', state: 'idle', percent: 0 }, 0, 'preparing', true],
    [{ kind: 'http', state: 'checking', percent: 0 }, 0, 'preparing', true],
    [{ kind: 'http', state: 'downloading', percent: 30 }, 30, 'downloading', false],
    [{ kind: 'http', state: 'authenticating', percent: 60 }, 60, 'installing', false],
    [{ kind: 'http', state: 'installing', percent: 80 }, 80, 'installing', false],
    [{ kind: 'http', state: 'completed', percent: 100 }, 100, 'restarting', false],
    [{ kind: 'ap' }, 0, 'preparing', true],
    [{ kind: 'join' }, 0, 'preparing', true],
    [{ kind: 'fetch', percent: 50 }, 20, 'downloading', true],
    [{ kind: 'send', percent: 50, sent: 1, total: 2 }, 70, 'installing', false],
    [{ kind: 'restart', via: 'network' }, 100, 'restarting', false],
    [{ kind: 'done', ip: '192.0.2.1', via: 'network' }, 100, 'restarting', true],
    [{ kind: 'failed', why: 'x' }, 0, 'preparing', true],
  ])('%j shows %d %% %s, stoppable %s', (phase, percent, status, stop) => {
    expect(progress(phase)).toEqual({ percent, status });
    expect(stoppable(phase)).toBe(stop);
  });

  it('may be left before it starts', () => {
    expect(stoppable(null)).toBe(true);
  });

  it('is for the speaker the search found, none, or not asked yet', () => {
    expect(firstSpeaker({ ip: '192.0.2.1', speaker })).toBe(speaker);
    expect(firstSpeaker({ ip: '192.0.2.1', speaker: null })).toBeNull();
    expect(firstSpeaker('unseen')).toBeNull();
    expect(firstSpeaker(undefined)).toBeUndefined();
  });
});
