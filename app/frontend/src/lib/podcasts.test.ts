// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { describe, expect, it } from 'vitest';
import { makeT } from './i18n';
import { feedOf } from './podcastRef';
import {
  dayText,
  isNew,
  leftText,
  lengthText,
  newestUnheard,
  partOf,
  podcastEntry,
  searchCountry,
  unfinished,
  usualMinutes,
} from './podcasts';
import type { Episode, PodcastProgress } from './types';

const t = makeT('en');
const MINUTE = 60_000;
const FEED = 'https://pod.example/feed?a=1:2';

const episode = (id: string, minutes?: number): Episode => ({
  id,
  title: id,
  url: `https://pod.example/${id}.mp3`,
  ...(minutes === undefined ? {} : { durationMs: minutes * MINUTE }),
});
const heard = (id: string, over: Partial<PodcastProgress> = {}): PodcastProgress => ({
  feed: FEED,
  id,
  updated: 1,
  ...over,
});
const half = heard('b', { positionMs: 10 * MINUTE, durationMs: 40 * MINUTE });

describe('how a podcast is kept', () => {
  it('holds what starts and the whole address of its feed', () => {
    const entry = podcastEntry({ feed: FEED, name: 'Show', art: 'x.jpg' }, 'new');
    expect(entry).toEqual({
      source: 'PODCAST',
      name: 'Show',
      location: `new:${FEED}`,
      art: 'x.jpg',
    });
    expect(feedOf(entry.location)).toBe(FEED);
  });
});

describe('episodes', () => {
  it('says how far one is', () => {
    expect(partOf(half)).toBe(0.25);
    expect(leftText(half, 40 * MINUTE, t)).toBe('30 min left');
    expect(partOf(heard('b', { positionMs: 10 * MINUTE }))).toBeNull();
    expect(partOf(undefined)).toBeNull();
  });

  it('gives the whole length of one not begun, and says one was heard', () => {
    expect(leftText(undefined, 22 * MINUTE, t)).toBe('22 min');
    expect(leftText(heard('b', { done: true }), 22 * MINUTE, t)).toBe('Played');
    expect(lengthText(undefined, t)).toBe('');
  });

  it('goes on with what was begun and not finished', () => {
    const all = [half, heard('c', { done: true }), heard('d', { positionMs: 2000 })];
    expect(unfinished(all)).toEqual([half]);
    expect(isNew(all, FEED, 'b')).toBe(false);
    expect(isNew(all, FEED, 'c')).toBe(false);
    expect(isNew(all, FEED, 'd')).toBe(true);
    expect(isNew(all, 'https://other.example', 'c')).toBe(true);
  });

  it('starts the newest not heard, or the newest again', () => {
    const episodes = [episode('c'), episode('b'), episode('a')];
    expect(newestUnheard([heard('c', { done: true })], FEED, episodes)?.id).toBe('b');
    const all = episodes.map(({ id }) => heard(id, { done: true }));
    expect(newestUnheard(all, FEED, episodes)?.id).toBe('c');
    expect(newestUnheard([], FEED, [])).toBeUndefined();
  });

  it('knows the usual length from the episodes that say', () => {
    expect(usualMinutes([episode('a', 20), episode('b', 90), episode('c', 22), episode('d')])).toBe(
      22
    );
    expect(usualMinutes([episode('a')])).toBeNull();
  });
});

describe('dayText', () => {
  const now = new Date(2026, 11, 24, 8).getTime();
  it('says today and yesterday by the calendar, and else the date', () => {
    expect(dayText(new Date(2026, 11, 24, 1).getTime(), 'en', now)).toBe('today');
    expect(dayText(new Date(2026, 11, 23, 23).getTime(), 'en', now)).toBe('yesterday');
    expect(dayText(new Date(2026, 11, 20).getTime(), 'en', now)).toBe('Dec 20');
    expect(dayText(new Date(2025, 11, 20).getTime(), 'en', now)).toBe('Dec 20, 2025');
    expect(dayText(undefined, 'en', now)).toBe('');
  });
});

describe('searchCountry', () => {
  it("goes by the browser's region of the page's language", () => {
    expect(searchCountry('nl', ['en-US', 'nl-BE'])).toBe('BE');
  });

  it("falls back on the language's own country", () => {
    expect(searchCountry('nl', ['nl', 'en-US'])).toBe('NL');
    expect(searchCountry('de', [])).toBe('DE');
  });
});
