// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { describe, it, expect } from 'vitest';
import { recentItems, timeAgo, timeLeft } from './recent';

describe('recentItems', () => {
  it('keeps replayable entries once, newest first', () => {
    const at = '2026-10-04T08:00:00Z';
    const items = recentItems([
      {
        source: 'TUNEIN',
        name: 'NPO 3FM',
        location: '/v1/playback/station/s6707',
        art: '',
        stoppedAt: at,
      },
      { source: 'SPOTIFY', name: 'Song', location: '', art: '', stoppedAt: at },
      {
        source: 'TUNEIN',
        name: 'npo 3fm',
        location: '/v1/playback/station/s6707',
        art: '',
        stoppedAt: at,
      },
      {
        source: 'UPNP',
        name: 'Music Assistant',
        location: 'http://ma/flow/1.mp3',
        art: '',
        stoppedAt: at,
      },
      {
        source: 'SPOTIFY',
        name: 'Road trip',
        location: 'spotify:playlist:37i9dQZF1DXcBWIGoYBM5M',
        art: '',
        stoppedAt: at,
      },
    ]);
    expect(items.map((i) => [i.name, i.tuneInId, i.spotifyUri])).toEqual([
      ['NPO 3FM', 's6707', null],
      ['Road trip', null, 'spotify:playlist:37i9dQZF1DXcBWIGoYBM5M'],
    ]);
  });

  it('keeps different stations that share a name', () => {
    const at = '2026-10-04T08:00:00Z';
    const jazz = (source: string, location: string) => ({
      source,
      name: 'Jazz',
      location,
      art: '',
      stoppedAt: at,
    });
    const items = recentItems([
      jazz('TUNEIN', '/v1/playback/station/s111'),
      jazz('TUNEIN', '/v1/playback/station/s222'),
    ]);
    expect(items.map((i) => i.key)).toEqual(['tunein:s111', 'tunein:s222']);
  });
});

describe('recentItems locations', () => {
  it('keeps every entry a card stands for, so removing it leaves none behind', () => {
    const items = recentItems([
      {
        source: 'TUNEIN',
        name: 'Jazz',
        location: '/v1/playback/station/s1',
        art: '',
        stoppedAt: '',
      },
      { source: 'TUNEIN', name: 'Jazz', location: 's1', art: '', stoppedAt: '' },
    ]);
    expect(items).toHaveLength(1);
    expect(items[0]?.source).toBe('TUNEIN');
    expect(items[0]?.locations).toEqual(['/v1/playback/station/s1', 's1']);
  });

  it('starts a stream of the own URL again by that URL', () => {
    const url = 'https://radio.example/live';
    const [item] = recentItems([
      { source: 'TUNEIN', name: 'Mine', location: url, art: '', stoppedAt: '' },
    ]);
    expect(item?.tuneInId).toBe(url);
  });
});

describe('timeAgo', () => {
  const now = Date.parse('2026-10-04T12:00:00Z');
  it('uses the largest unit that fits', () => {
    expect(timeAgo('2026-10-04T11:58:30Z', 'en', now)).toBe('1 minute ago');
    expect(timeAgo('2026-10-04T09:30:00Z', 'en', now)).toBe('2 hours ago');
    expect(timeAgo('2026-10-02T12:00:00Z', 'en', now)).toBe('2 days ago');
    expect(timeAgo('2026-09-20T12:00:00Z', 'en', now)).toBe('2 weeks ago');
    expect(timeAgo('2026-07-04T12:00:00Z', 'en', now)).toBe('3 months ago');
    expect(timeAgo('2024-10-04T12:00:00Z', 'en', now)).toBe('2 years ago');
  });
  // Not "0 seconds ago", "30 seconds ago" or "1 day ago".
  it('says now and yesterday in words', () => {
    expect(timeAgo('2026-10-04T12:00:00Z', 'en', now)).toBe('now');
    expect(timeAgo('2026-10-04T11:59:30Z', 'en', now)).toBe('now');
    // In the page's time zone: the date before today, whatever the zone the test runs in.
    const noon = new Date(2026, 9, 4, 12).getTime();
    const at = (day: number, hour: number) => new Date(2026, 9, day, hour).toISOString();
    expect(timeAgo(at(3, 11), 'en', noon)).toBe('yesterday');
    expect(timeAgo(at(3, 11), 'nl', noon)).toBe('gisteren');
  });
  // 47 hours back is two dates back: not yesterday. A week or a month back is not "last
  // week" or "last month", which could be the one before.
  it('counts in numbers where a word would name the wrong day, week or month', () => {
    const noon = new Date(2026, 9, 5, 12).getTime();
    expect(timeAgo(new Date(2026, 9, 3, 13).toISOString(), 'en', noon)).toBe('1 day ago');
    expect(timeAgo('2026-09-26T12:00:00Z', 'en', now)).toBe('1 week ago');
    expect(timeAgo('2026-08-06T12:00:00Z', 'en', now)).toBe('1 month ago');
  });
  it('says nothing about an unreadable time', () => {
    expect(timeAgo('', 'en', now)).toBe('');
  });
});

describe('timeLeft', () => {
  const now = Date.parse('2026-10-04T12:00:00Z');
  const minutes = (n: number) => now + n * 60_000;
  it('counts hours, and minutes in the last one, never more than there is', () => {
    expect(timeLeft(minutes(24 * 60), 'en', now)).toBe('in 24 hours');
    expect(timeLeft(minutes(23 * 60 + 59), 'en', now)).toBe('in 23 hours');
    expect(timeLeft(minutes(60), 'en', now)).toBe('in 1 hour');
    expect(timeLeft(minutes(59.9), 'nl', now)).toBe('over 59 minuten');
    expect(timeLeft(minutes(-3), 'en', now)).toBe('in 1 minute');
  });
});

describe('a podcast in the recent list', () => {
  it('goes by its feed, and once per show', () => {
    const played = (location: string) => ({
      source: 'PODCAST',
      name: 'De Ochtend',
      location,
      art: 'o.jpg',
      stoppedAt: '2026-12-24T08:00:00Z',
    });
    const items = recentItems([
      played('resume:https://pod.example/feed'),
      played('new:https://pod.example/feed'),
    ]);
    expect(items.map(({ key, feed, source }) => [key, feed, source])).toEqual([
      ['podcast:https://pod.example/feed', 'https://pod.example/feed', 'PODCAST'],
    ]);
  });
});
