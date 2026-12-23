// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import AsyncStorage from '@react-native-async-storage/async-storage';
import type { WidgetView } from './view';

// The pictures on a widget. The library would load each one again for every drawing, twice
// (light and dark), and wait for it before anything shows: they are loaded once here, kept on
// the phone, and handed over as data. A picture that is not there yet leaves its lettermark.

const keyOf = (speaker: string, url: string) => `soundtap.widget-cover.${speaker}|${url}`;
const WAIT_MS = 5000;
// Room for a large album cover; a logo is a few kilobytes.
const MOST_BYTES = 400_000;

export type Covers = ReadonlyMap<string, string>;

function picturesOf(view: WidgetView): string[] {
  const all = [view.art, ...view.presets.map((p) => p?.logo ?? null)];
  return [...new Set(all.filter((url) => url !== null))];
}

// The view's pictures that are on the phone already.
export async function keptCovers(speaker: string, view: WidgetView): Promise<Covers> {
  const found = await Promise.all(
    picturesOf(view).map(async (url) => {
      const data = await AsyncStorage.getItem(keyOf(speaker, url)).catch(() => null);
      return [url, data] as const;
    })
  );
  return new Map(found.filter((pair): pair is [string, string] => pair[1] !== null));
}

const asData = async (blob: Blob) =>
  new Promise<string>((done, fail) => {
    const reader = new FileReader();
    reader.onload = () => done(typeof reader.result === 'string' ? reader.result : '');
    reader.onerror = () => fail(new Error('unreadable picture'));
    reader.readAsDataURL(blob);
  });

// One picture as data; null for one that does not come, is too large, or is a drawing (SVG),
// which Android's bitmaps cannot show.
async function load(url: string): Promise<string | null> {
  const stop = new AbortController();
  const timer = setTimeout(() => stop.abort(), WAIT_MS);
  try {
    const res = await fetch(url, { signal: stop.signal });
    const type = res.headers.get('Content-Type') ?? '';
    if (!res.ok || !/^image\/(?!svg)/u.test(type)) return null;
    const blob = await res.blob();
    return blob.size > MOST_BYTES ? null : await asData(blob);
  } catch {
    return null;
  } finally {
    clearTimeout(timer);
  }
}

// Loads the pictures the view has and the phone does not, and drops the speaker's others.
// Says whether a new one came.
export async function loadCovers(speaker: string, view: WidgetView): Promise<boolean> {
  const wanted = picturesOf(view);
  const kept = await keptCovers(speaker, view);
  const came = await Promise.all(
    wanted
      .filter((url) => !kept.has(url))
      .map(async (url) => {
        const data = await load(url);
        if (data !== null) await AsyncStorage.setItem(keyOf(speaker, url), data);
        return data !== null;
      })
  );
  const keep = new Set(wanted.map((url) => keyOf(speaker, url)));
  const stale = (await AsyncStorage.getAllKeys()).filter(
    (key) => key.startsWith(keyOf(speaker, '')) && !keep.has(key)
  );
  await Promise.all(stale.map(async (key) => AsyncStorage.removeItem(key)));
  return came.includes(true);
}
