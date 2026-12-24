// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { useEffect, useState } from 'react';
import { SpotifyError, spotifySearch, type SpotifyFound } from '../../lib/spotify';

// Longer than TuneIn's: every search is six requests to Spotify.
const SEARCH_DEBOUNCE_MS = 500;

// found null: Spotify did not answer that query.
interface Answer {
  query: string;
  found: SpotifyFound | null;
}

const NOTHING: Answer = { query: '', found: null };

const isEmpty = (found: SpotifyFound): boolean =>
  found.tracks.length +
    found.artists.length +
    found.albums.length +
    found.playlists.length +
    (found.shows?.length ?? 0) +
    (found.episodes?.length ?? 0) ===
  0;

export interface SpotifySearch {
  query: string;
  setQuery: (query: string) => void;
  // What was found, or null while there is nothing to show.
  found: SpotifyFound | null;
  searching: boolean;
  failed: boolean;
  empty: boolean;
  retry: () => void;
}

// Live search through the speaker's Spotify session. The last answer stays while the next
// one is on its way, as in TuneIn's search. A session that is lost is no failure to show:
// `renew` polls it, and the search goes out again once it is `ready`.
export function useSpotifySearch(ready: boolean, renew: () => void): SpotifySearch {
  const [query, setQuery] = useState('');
  const [answer, setAnswer] = useState<Answer>(NOTHING);
  // Bumped by "try again".
  const [attempt, setAttempt] = useState(0);
  const q = query.trim();
  useEffect(() => {
    if (!q || !ready) return undefined;
    let current = true;
    const id = setTimeout(() => {
      spotifySearch(q).then(
        (found) => current && setAnswer({ query: q, found }),
        (e: unknown) => {
          if (!current) return;
          const code = e instanceof SpotifyError ? e.code : '';
          if (code === 'spotify_not_authenticated' || code === 'spotify_not_connected') renew();
          else setAnswer({ query: q, found: null });
        }
      );
    }, SEARCH_DEBOUNCE_MS);
    return () => {
      current = false;
      clearTimeout(id);
    };
  }, [q, ready, renew, attempt]);

  const answered = answer.query === q;
  const kept = answer.found && !isEmpty(answer.found) ? answer.found : null;
  return {
    query,
    setQuery,
    found: q ? kept : null,
    searching: q !== '' && !answered && !kept,
    failed: q !== '' && answered && answer.found === null,
    empty: q !== '' && answered && answer.found !== null && !kept,
    retry: () => {
      setAnswer(NOTHING);
      setAttempt((n) => n + 1);
    },
  };
}
