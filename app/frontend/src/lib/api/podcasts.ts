// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { clean } from '../text';
import { contract, deadline, getJSON, send, SLOW_READ_TIMEOUT_MS, text } from './http';
import type { ShowRef } from '../podcastRef';
import type { NewEpisode, Podcast, Podcasts } from '../types';

// The household's podcasts as this speaker knows them. Rejects like every call below: a
// speaker with an older SoundTap answers 404, which the page tells apart from no answer.
export async function getPodcasts(speaker?: string): Promise<Podcasts> {
  return getJSON<Podcasts>('/api/podcasts', speaker);
}

export async function getNewEpisodes(speaker?: string): Promise<NewEpisode[]> {
  return getJSON<NewEpisode[]>('/api/podcasts/new', speaker, SLOW_READ_TIMEOUT_MS);
}

// A show with its newest episodes, which the speaker reads from the show's feed.
export async function getPodcast(feed: string, speaker?: string): Promise<Podcast> {
  return getJSON<Podcast>(
    `/api/podcasts/episodes?feed=${encodeURIComponent(feed)}`,
    speaker,
    SLOW_READ_TIMEOUT_MS
  );
}

export async function followPodcast(show: ShowRef, speaker?: string): Promise<unknown> {
  const { feed, name, art } = show;
  return send('/api/podcasts', 'POST', { feed, name: clean(name), art }, speaker);
}

export async function unfollowPodcast(feed: string, speaker?: string): Promise<unknown> {
  return send('/api/podcasts', 'DELETE', { feed }, speaker);
}

// A show the search found.
export interface FoundShow extends ShowRef {
  by: string;
}

const SEARCH = 'https://itunes.apple.com/search?media=podcast&limit=20';

interface Hit {
  feedUrl?: unknown;
  collectionName?: unknown;
  artistName?: unknown;
  artworkUrl600?: unknown;
}

function found(hit: unknown): FoundShow[] {
  if (typeof hit !== 'object' || hit === null) return [];
  const { feedUrl, collectionName, artistName, artworkUrl600 }: Hit = hit;
  const feed = text(feedUrl);
  const name = clean(collectionName);
  // Some shows are listed without a feed: only Apple's own app plays those.
  if (!/^https?:\/\//u.test(feed) || !name) return [];
  return [{ feed, name, by: clean(artistName), art: text(artworkUrl600) }];
}

// Apple's directory of podcasts, asked by this page itself: it needs no account and holds
// the feed of every show. Rejects when it does not answer.
export async function searchPodcasts(term: string, country: string): Promise<FoundShow[]> {
  const url = `${SEARCH}&country=${country}&term=${encodeURIComponent(term)}`;
  const r = await fetch(url, { signal: deadline(SLOW_READ_TIMEOUT_MS), credentials: 'omit' });
  if (!r.ok) throw new Error(`podcast search -> ${r.status}`);
  const { results } = await contract<{ results?: unknown }>(r.json());
  return Array.isArray(results) ? results.flatMap(found) : [];
}
