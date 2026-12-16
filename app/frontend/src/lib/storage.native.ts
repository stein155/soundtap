// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import AsyncStorage from '@react-native-async-storage/async-storage';

// The app's preferences (storage.ts): read from memory, so a read stays synchronous as on
// the web, and written through to AsyncStorage. hydratePrefs fills memory before the first
// render (native/App.tsx).
const memory = new Map<string, string>();

export const PREF = {
  lang: 'soundtap-lang',
  theme: 'soundtap-theme',
  device: 'soundtap.device',
  rooms: 'soundtap.rooms',
  swipeTip: 'soundtap.swipe-tip',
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
  void AsyncStorage.setItem(key, value).catch(() => null);
}

export function removePref(key: string): void {
  memory.delete(key);
  void AsyncStorage.removeItem(key).catch(() => null);
}
