// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { feedOf, PODCAST } from './podcastRef';
import type { RecentEntry } from './types';

// A recently-played entry that can be played again: a station (by its guide id, or its URL
// when it is a stream of the user's own) or a Spotify list or track started here (by its URI). Nothing else is offered: AirPlay,
// Bluetooth and Spotify from a phone leave no location, and a UPnP controller such as
// Music Assistant streams from a URL that is gone once it stops.
export interface RecentItem {
  key: string;
  name: string;
  art: string;
  tuneInId: string | null;
  spotifyUri: string | null;
  // The feed of a podcast.
  feed?: string | undefined;
  // The speaker's own entries this item stands for, to take them off its list.
  source: string;
  stoppedAt: string;
  locations: string[];
}

function stationOf(location: string): string | null {
  // A favorite holds the bare guide id, whatever its kind; history holds a playback path.
  if (/^https?:\/\//u.test(location) || /^[A-Za-z0-9]+$/u.test(location)) return location;
  return /(?:^|[/=])(?<id>s\d+)/u.exec(location)?.groups?.['id'] ?? null;
}

export function recentItems(list: RecentEntry[]): RecentItem[] {
  const seen = new Map<string, RecentItem>();
  const out: RecentItem[] = [];
  for (const entry of list) {
    const name = entry.name.trim();
    if (!name || !entry.location) continue;
    const tuneInId = entry.source === 'TUNEIN' ? stationOf(entry.location) : null;
    const spotifyUri =
      entry.source === 'SPOTIFY' && entry.location.startsWith('spotify:') ? entry.location : null;
    const feed = entry.source === PODCAST ? feedOf(entry.location) : undefined;
    // What plays, not what it is called: two stations can share a name.
    if (!tuneInId && !spotifyUri && !feed) continue;
    const key = tuneInId ? `tunein:${tuneInId}` : (spotifyUri ?? `podcast:${feed ?? ''}`);
    const known = seen.get(key);
    if (known) {
      known.locations.push(entry.location);
      continue;
    }
    const item = {
      key,
      name,
      art: entry.art,
      tuneInId,
      spotifyUri,
      feed,
      source: entry.source,
      stoppedAt: entry.stoppedAt,
      locations: [entry.location],
    };
    seen.set(key, item);
    out.push(item);
  }
  return out;
}

type Unit = [Intl.RelativeTimeFormatUnit, number];
const SECONDS: Unit = ['second', 1];
const UNITS: Unit[] = [
  ['year', 365 * 86400],
  ['month', 30 * 86400],
  ['week', 7 * 86400],
  ['day', 86400],
  ['hour', 3600],
  ['minute', 60],
  SECONDS,
];

// "2 hours ago" in the page's language, in the largest unit that fits; "now" under a
// minute, and "yesterday" on the date before today where the language has a word for it.
export function timeAgo(stoppedAt: string, lang: string, now = Date.now()): string {
  const seconds = Math.max(0, Math.round((now - Date.parse(stoppedAt)) / 1000));
  if (Number.isNaN(seconds)) return '';
  // An engine without a relative format (the app's Hermes fills it in: native/intl.ts):
  // the time of day, or the date for longer ago, in the same language.
  if (typeof Intl.RelativeTimeFormat !== 'function') return clockTime(stoppedAt, lang, seconds);
  const [unit, size] = UNITS.find(([, s]) => seconds >= s) ?? SECONDS;
  const ago = unit === 'second' ? 0 : -Math.floor(seconds / size);
  // The word for one back counts dates, not spans: 47 hours back is not "yesterday", and
  // "last week" or "last month" could be the one before. Numbers there.
  const before = new Date(now);
  before.setDate(before.getDate() - 1);
  const yesterday = unit === 'day' && new Date(stoppedAt).toDateString() === before.toDateString();
  const numeric = ago === 0 || (ago === -1 && yesterday) ? 'auto' : 'always';
  return new Intl.RelativeTimeFormat(lang, { numeric }).format(ago, unit);
}

// "in 23 hours", or in minutes in the last one: how long something still waits, rounded down so
// that it never promises more than there is.
export function timeLeft(endsAt: number, lang: string, now = Date.now()): string {
  const minutes = Math.max(1, Math.floor((endsAt - now) / 60_000));
  if (typeof Intl.RelativeTimeFormat !== 'function')
    return clockTime(new Date(endsAt).toISOString(), lang, 0);
  const words = new Intl.RelativeTimeFormat(lang, { numeric: 'always' });
  return minutes >= 60
    ? words.format(Math.floor(minutes / 60), 'hour')
    : words.format(minutes, 'minute');
}

function clockTime(stoppedAt: string, lang: string, seconds: number): string {
  const options: Intl.DateTimeFormatOptions =
    seconds < 86400 ? { hour: 'numeric', minute: '2-digit' } : { day: 'numeric', month: 'short' };
  return new Intl.DateTimeFormat(lang, options).format(new Date(stoppedAt));
}
