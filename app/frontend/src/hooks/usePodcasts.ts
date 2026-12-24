// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { useCallback, useEffect, useEffectEvent, useState } from 'react';
import {
  followPodcast,
  getNewEpisodes,
  getPodcast,
  getPodcasts,
  searchPodcasts,
  unfollowPodcast,
  type FoundShow,
} from '../lib/api/podcasts';
import { statusOf } from '../lib/failure';
import type { ShowRef } from '../lib/podcastRef';
import type { NewEpisode, Podcast, Podcasts } from '../lib/types';

const SEARCH_DEBOUNCE_MS = 350;

// loading: no answer yet. old: this speaker's SoundTap is from before podcasts.
export type ReadState = 'loading' | 'ready' | 'old' | 'failed';

// The last answer, with what it answers: one for something else counts as none.
interface Answer<T> {
  key: string;
  value?: T;
  status?: number | undefined;
}

export interface Read<T> {
  state: ReadState;
  value: T | undefined;
  retry: () => void;
}

const stateOf = <T>(answer: Answer<T> | null): ReadState => {
  if (answer === null) return 'loading';
  if (answer.value !== undefined) return 'ready';
  return answer.status === 404 ? 'old' : 'failed';
};

// Reads once per key, and again on retry; a null key reads nothing. A new `beat` reads again
// too, with the last answer kept on screen until the next is there.
function useRead<T>(key: string | null, read: () => Promise<T>, beat = ''): Read<T> {
  const [answer, setAnswer] = useState<Answer<T> | null>(null);
  const [attempt, setAttempt] = useState(0);
  // The key says what is read.
  const reading = useEffectEvent(read);
  useEffect(() => {
    if (key === null) return undefined;
    let current = true;
    void reading().then(
      (value) => current && setAnswer({ key, value }),
      (err: unknown) =>
        current &&
        // A refresh that failed leaves what was read before.
        setAnswer((was) =>
          was?.key === key && was.value !== undefined ? was : { key, status: statusOf(err) }
        )
    );
    return () => {
      current = false;
    };
  }, [key, beat, attempt]);
  const own = answer?.key === key ? answer : null;
  return {
    state: stateOf(own),
    value: own?.value,
    retry: useCallback(() => {
      setAnswer(null);
      setAttempt((n) => n + 1);
    }, []),
  };
}

export interface Household extends Read<Podcasts> {
  // The newest episodes of the shows followed.
  fresh: Read<NewEpisode[]>;
  follow: (show: ShowRef, on: boolean) => Promise<void>;
}

// The household's podcasts as one speaker holds them. `beat` changes with what plays, which
// is when an episode's place does. Without `news` the newest episodes are not read, as that
// asks every show's own server.
export function usePodcasts(speaker: string, beat: string, news: boolean): Household {
  const [changes, setChanges] = useState(0);
  const all = useRead(speaker, async () => getPodcasts(speaker), `${beat}|${changes}`);
  const shows = all.value?.shows.map((show) => show.feed).join(' ');
  const fresh = useRead(news && shows ? `${speaker} ${shows}` : null, async () =>
    getNewEpisodes(speaker)
  );
  return {
    ...all,
    fresh,
    follow: async (show, on) => {
      await (on ? followPodcast(show, speaker) : unfollowPodcast(show.feed, speaker));
      setChanges((n) => n + 1);
    },
  };
}

// A show with its newest episodes.
export const usePodcast = (speaker: string, feed: string): Read<Podcast> =>
  useRead(`${speaker} ${feed}`, async () => getPodcast(feed, speaker));

export interface PodcastSearch {
  query: string;
  setQuery: (query: string) => void;
  state: ReadState;
  shows: FoundShow[];
  retry: () => void;
}

// Shows by name, a moment after the last key.
export function usePodcastSearch(country: string): PodcastSearch {
  const [query, setQuery] = useState('');
  const typed = query.trim();
  const [term, setTerm] = useState('');
  useEffect(() => {
    const id = setTimeout(() => setTerm(typed), SEARCH_DEBOUNCE_MS);
    return () => clearTimeout(id);
  }, [typed]);
  const { state, value, retry } = useRead(term === '' ? null : `${country} ${term}`, async () =>
    searchPodcasts(term, country)
  );
  return { query, setQuery, state, shows: value ?? [], retry };
}
