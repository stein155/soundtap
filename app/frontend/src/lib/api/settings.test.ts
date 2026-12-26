// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { afterEach, describe, expect, it, vi } from 'vitest';
import { getSupportBundle, getWifiJoinFailed } from './settings';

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

describe('getSupportBundle', () => {
  const named = (name: string) =>
    vi.stubGlobal(
      'fetch',
      vi.fn(
        async () =>
          new Response('zip', {
            headers: { 'Content-Disposition': `attachment; filename="${name}"` },
          })
      )
    );

  // The desktop app saves the file under this name in the Downloads folder: only a zip's plain
  // name, never a path or another kind of file a speaker on the network might send.
  it('keeps only a plain zip name', async () => {
    named('soundtap-support-20261226-061500.zip');
    expect((await getSupportBundle()).name).toBe('soundtap-support-20261226-061500.zip');
    const kept = async (name: string) => {
      named(name);
      return (await getSupportBundle()).name;
    };
    expect(await kept('/Users/a/x.zip')).toBe('soundtap-support.zip');
    expect(await kept('../x.zip')).toBe('soundtap-support.zip');
    expect(await kept('x.command')).toBe('soundtap-support.zip');
    expect(await kept('.hidden.zip')).toBe('soundtap-support.zip');
  });
});
