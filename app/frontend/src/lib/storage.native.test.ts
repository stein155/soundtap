// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { describe, expect, it, vi } from 'vitest';

// AsyncStorage 3 on Android runs every call as its own coroutine on a pool of threads, so two
// calls made one after the other can reach the database in either order. Here a removal takes
// longer than a write, as it may on a phone.
const disk = vi.hoisted(() => new Map<string, string>());
const after = async (ms: number, change: () => void): Promise<void> =>
  new Promise((resolve) => {
    setTimeout(() => {
      change();
      resolve();
    }, ms);
  });
vi.mock('@react-native-async-storage/async-storage', () => ({
  default: {
    setItem: async (key: string, value: string) =>
      key === 'full'
        ? Promise.reject(new Error('disk full'))
        : after(0, () => disk.set(key, value)),
    removeItem: async (key: string) => after(20, () => disk.delete(key)),
    getMany: async (keys: string[]) =>
      Promise.resolve(Object.fromEntries(keys.map((key) => [key, disk.get(key) ?? null]))),
  },
}));

describe('the app preferences', () => {
  // Gateway.native.tsx's connect forgets the speaker before it keeps the new one. When the
  // removal landed last, the app had forgotten the speaker it had just found at its next start.
  it('keep a value written right after its removal across a restart', async () => {
    const before = await import('./storage.native');
    before.removePref('soundtap.gateway');
    before.writePref('soundtap.gateway', 'http://10.23.42.2');
    await after(100, () => undefined);
    vi.resetModules();
    const restarted = await import('./storage.native');
    await restarted.hydratePrefs();
    expect(restarted.readPref('soundtap.gateway')).toBe('http://10.23.42.2');
  });

  it('keep writing after a write failed', async () => {
    const before = await import('./storage.native');
    before.writePref('full', 'x');
    before.writePref('soundtap.welcomed', '1');
    vi.resetModules();
    const restarted = await import('./storage.native');
    // Reads only after what the app before still had to write.
    await before.hydratePrefs();
    await restarted.hydratePrefs();
    expect(restarted.readPref('soundtap.welcomed')).toBe('1');
  });
});
