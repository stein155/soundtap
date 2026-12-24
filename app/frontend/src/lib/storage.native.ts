// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import AsyncStorage from '@react-native-async-storage/async-storage';

// The app's preferences (storage.ts): read from memory, so a read stays synchronous as on
// the web, and written through to AsyncStorage. hydratePrefs fills memory before the first
// render (native/App.tsx).
const memory = new Map<string, string>();

// AsyncStorage 3 runs each call on its own thread on Android, so a write made right after a
// removal of the same key could land first, and the removal then took it off the disk: the app
// forgot the speaker it had just found (connect in Gateway.native.tsx). One call at a time
// keeps them in the order they were made.
let saved: Promise<unknown> = Promise.resolve();
function save(change: () => Promise<unknown>): void {
  saved = saved.then(change).catch(() => null);
}

export const PREF = {
  lang: 'soundtap-lang',
  theme: 'soundtap-theme',
  device: 'soundtap.device',
  rooms: 'soundtap.rooms',
} as const;

// Read at start as well, though not a page preference: the app's last gateway (Gateway.tsx),
// so the app opens on it at once instead of searching first.
const APP_KEYS = ['soundtap.gateway', 'soundtap.welcomed'] as const;

export async function hydratePrefs(): Promise<void> {
  const prefs = await AsyncStorage.getMany([...Object.values(PREF), ...APP_KEYS]);
  for (const [key, value] of Object.entries(prefs)) if (value !== null) memory.set(key, value);
}

export function readPref(key: string): string | null {
  return memory.get(key) ?? null;
}

export function writePref(key: string, value: string): void {
  memory.set(key, value);
  save(async () => AsyncStorage.setItem(key, value));
}

export function removePref(key: string): void {
  memory.delete(key);
  save(async () => AsyncStorage.removeItem(key));
}
