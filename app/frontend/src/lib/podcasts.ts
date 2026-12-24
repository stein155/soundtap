// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { tuneInLocale, type TranslateFn } from './i18n';
import { PODCAST, type ShowRef } from './podcastRef';
import type { Episode, FavoriteEntry, PodcastPick, PodcastProgress, PodcastShow } from './types';

const DAY_MS = 86_400_000;
const MINUTE_MS = 60_000;
// An episode left this short after its start is as good as new.
const BEGUN_MS = 10_000;

// A show as the things that hold any source take it: a preset, an alarm.
export const podcastEntry = (show: ShowRef, pick: PodcastPick): FavoriteEntry => ({
  source: PODCAST,
  name: show.name,
  location: `${pick}:${show.feed}`,
  art: show.art,
});

type Heard = readonly PodcastProgress[];

export const progressOf = (heard: Heard, feed: string, id: string): PodcastProgress | undefined =>
  heard.find((p) => p.feed === feed && p.id === id);

const begun = (p: PodcastProgress | undefined): p is PodcastProgress =>
  p !== undefined && p.done !== true && (p.positionMs ?? 0) >= BEGUN_MS;

// The episodes to go on with, the last heard first. The speaker keeps them in that order.
export const unfinished = (heard: Heard): PodcastProgress[] => heard.filter(begun);

// Whether an episode still is one to start with: not heard, and not one to go on with.
export const isNew = (heard: Heard, feed: string, id: string): boolean => {
  const progress = progressOf(heard, feed, id);
  return progress?.done !== true && !begun(progress);
};

// The newest episode not heard, or the newest once all are: what "new" starts on a preset
// (the speaker picks it the same way, internal/podcasts).
export const newestUnheard = (
  heard: Heard,
  feed: string,
  episodes: readonly Episode[]
): Episode | undefined =>
  episodes.find((e) => progressOf(heard, feed, e.id)?.done !== true) ?? episodes[0];

const minutes = (ms: number): number => Math.max(1, Math.round(ms / MINUTE_MS));

// "22 min"; nothing for an episode whose feed does not say how long it is.
export const lengthText = (ms: number | undefined, t: TranslateFn): string =>
  ms !== undefined && ms > 0 ? t('sleepMinutes', { n: minutes(ms) }) : '';

// How far an episode is, from 0 to 1; null where that is not known.
export function partOf(p: PodcastProgress | undefined): number | null {
  if (!begun(p)) return null;
  const { positionMs = 0, durationMs = 0 } = p;
  return durationMs > 0 ? Math.min(1, positionMs / durationMs) : null;
}

// "18 min left", or its whole length for an episode not begun, or that it was heard.
export function leftText(
  progress: PodcastProgress | undefined,
  durationMs: number | undefined,
  t: TranslateFn
): string {
  if (progress?.done === true) return t('podHeard');
  const whole = progress?.durationMs ?? 0;
  if (!begun(progress) || whole === 0) return lengthText(durationMs, t);
  return t('podLeft', { n: minutes(whole - (progress.positionMs ?? 0)) });
}

const startOfDay = (ms: number): number => new Date(ms).setHours(0, 0, 0, 0);

// When an episode came out: "today", "yesterday", or its date.
export function dayText(published: number | undefined, lang: string, now = Date.now()): string {
  if (published === undefined || published <= 0) return '';
  const days = Math.round((startOfDay(now) - startOfDay(published)) / DAY_MS);
  if ((days === 0 || days === 1) && typeof Intl.RelativeTimeFormat === 'function') {
    return new Intl.RelativeTimeFormat(lang, { numeric: 'auto' }).format(-days, 'day');
  }
  const thisYear = new Date(published).getFullYear() === new Date(now).getFullYear();
  return new Intl.DateTimeFormat(lang, {
    day: 'numeric',
    month: 'short',
    ...(thisYear ? {} : { year: 'numeric' }),
  }).format(published);
}

// The whole date, for an episode named by it: "Thursday, December 24".
export const dateText = (published: number | undefined, lang: string): string =>
  published === undefined || published <= 0
    ? ''
    : new Intl.DateTimeFormat(lang, { weekday: 'long', day: 'numeric', month: 'long' }).format(
        published
      );

export const line = (...parts: string[]): string => parts.filter(Boolean).join(' · ');

// How long a show's episodes are, as a rule: the middle one of those that say.
export function usualMinutes(episodes: readonly Episode[]): number | null {
  const lengths = episodes.flatMap(({ durationMs = 0 }) => (durationMs > 0 ? [durationMs] : []));
  lengths.sort((a, b) => a - b);
  const middle = lengths[Math.floor(lengths.length / 2)];
  return middle === undefined ? null : minutes(middle);
}

export const follows = (shows: readonly PodcastShow[], feed: string): boolean =>
  shows.some((show) => show.feed === feed);

// The app has no such tags, and goes by its language.
const browserTags = (): readonly string[] =>
  typeof navigator !== 'undefined' && 'languages' in navigator ? navigator.languages : [];

const regionOf = (tag: string): string | undefined =>
  /-(?<region>[A-Za-z]{2})$/u.exec(tag)?.groups?.['region'];

// The country whose podcasts the search looks through: that of the browser's own tag for the
// page's language ("nl-BE" is BE), else the one the language is TuneIn's for.
export function searchCountry(lang: string, tags = browserTags()): string {
  const own = `${lang.split('-')[0] ?? lang}-`;
  const regions = tags.flatMap((tag) => (tag.toLowerCase().startsWith(own) ? [regionOf(tag)] : []));
  const region = regions.find((each) => each !== undefined) ?? regionOf(tuneInLocale(lang));
  return (region ?? 'US').toUpperCase();
}
