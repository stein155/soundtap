// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { afterEach, describe, expect, it, vi } from 'vitest';
import { getWifiJoinFailed } from './settings';

afterEach(() => vi.unstubAllGlobals());

describe('getWifiJoinFailed', () => {
  const answer = (body: unknown) =>
    vi.stubGlobal(
      'fetch',
      vi.fn(async () => Response.json(body))
    );

  // A radio that finds only 2.4 GHz networks may not find one because it is on 5 GHz only.
  it('tells a network a 2.4 GHz radio could not find from one any radio could not', async () => {
    answer({ networks: [], joinFailed: 'not_found', only24GHz: true });
    expect(await getWifiJoinFailed()).toBe('not_found_24');
    answer({ networks: [], joinFailed: 'not_found' });
    expect(await getWifiJoinFailed()).toBe('not_found');
    answer({ networks: [], joinFailed: 'wrong_password', only24GHz: true });
    expect(await getWifiJoinFailed()).toBe('wrong_password');
  });
});
