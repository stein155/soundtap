// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import AsyncStorage from '@react-native-async-storage/async-storage';

// The app's preferences (storage.ts): read from memory, so a read stays synchronous as on
// the web, and written through to AsyncStorage. hydratePrefs fills memory before the first
// render (native/App.tsx).
const memory = new Map<string, string>();

// Writes and removals reach AsyncStorage one at a time, in the order they were made: on
// Android it runs each call on its own thread, where a removal made before a write of the same
// key can land after it (connect in Gateway.native.tsx does just that). A failed call does not
// hold up the ones after it.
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

// A widget may read them again in a running app: after what is still being written.
export async function hydratePrefs(): Promise<void> {
  await saved;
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
