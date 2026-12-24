// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { afterEach, expect, it, vi } from 'vitest';
import { getTrial } from './trial';

const answers = (status: number, body: unknown = {}) =>
  vi.stubGlobal(
    'fetch',
    vi.fn(async () => new Response(JSON.stringify(body), { status }))
  );
afterEach(() => {
  vi.unstubAllGlobals();
});

it('reads how long a speaker still waits, through the one that serves the page', async () => {
  answers(200, { active: true, secondsLeft: 60 });
  expect(await getTrial('attic')).toEqual({ active: true, secondsLeft: 60 });
  expect(vi.mocked(fetch).mock.calls[0]?.[0]).toContain('/api/devices/attic/api/trial');
});

it('asks nothing of a speaker from before the question', async () => {
  answers(404);
  expect(await getTrial('')).toEqual({ active: false, secondsLeft: 0 });
});

it('does not know while the speaker does not answer', async () => {
  answers(503);
  expect(await getTrial('')).toBeNull();
});
