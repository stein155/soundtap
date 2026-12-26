// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { afterEach, describe, expect, it, vi } from 'vitest';
import { getInstallFailures } from './health';

afterEach(() => vi.unstubAllGlobals());

describe('getInstallFailures', () => {
  it('reads the count of failed installs, and null from a speaker that does not keep it', async () => {
    const answer = (body: unknown) => async () => Response.json(body);
    vi.stubGlobal('fetch', vi.fn(answer({ counters: { installFailures: 2 } })));
    expect(await getInstallFailures()).toBe(2);
    vi.stubGlobal('fetch', vi.fn(answer({ counters: {} })));
    expect(await getInstallFailures()).toBeNull();
  });
});
