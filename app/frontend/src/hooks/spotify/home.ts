// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { useEffect, useState } from 'react';
import {
  spotifyFollowedShows,
  spotifyFollowing,
  spotifyMyPlaylists,
  spotifyRecent,
  type SpotifyArtist,
  type SpotifyPage,
  type SpotifyPlaylist,
  type SpotifyRecent,
  type SpotifyShow,
} from '../../lib/spotify';

// How long after a failed first rootlist page it is read again.
const ROOTLIST_RETRY_MS = 15000;
// 20 pages of 50 = 1000 rootlist entries; add a More button if anyone has more.
const MAX_PLAYLIST_PAGES = 20;

// The whole rootlist, page by page: the home list has no More button, so a
// playlist past the first page would otherwise be unreachable.
function usePlaylists(ready: boolean) {
  const [playlists, setPlaylists] = useState<SpotifyPlaylist[]>([]);
  // The first page answered, or failed: until then the home list shows the loader.
  const [homeLoaded, setHomeLoaded] = useState(false);
  useEffect(() => {
    if (!ready) return undefined;
    let alive = true;
    let retry: ReturnType<typeof setTimeout> | undefined;
    let all: SpotifyPlaylist[] = [];
    let offset: number | undefined = 0;
    let page = 0;
    const load = async () => {
      while (offset !== undefined && page < MAX_PLAYLIST_PAGES) {
        // eslint-disable-next-line no-await-in-loop -- each page starts where the last one ended
        const r: SpotifyPage<SpotifyPlaylist> | null = await spotifyMyPlaylists(offset).catch(
          () => null
        );
        if (!alive) return;
        setHomeLoaded(true);
        if (!r) {
          // A failed page is tried again, keeping the ones before it; nothing would ask for
          // it otherwise.
          if (page === 0) setPlaylists([]);
          retry = setTimeout(() => {
            void load();
          }, ROOTLIST_RETRY_MS);
          return;
        }
        all = [...all, ...r.items];
        setPlaylists(all);
        // eslint-disable-next-line require-atomic-updates -- one load runs at a time: a retry starts after it returned
        offset = r.next !== undefined && r.next > offset ? r.next : undefined;
        page += 1;
      }
    };
    void load();
    return () => {
      alive = false;
      clearTimeout(retry);
    };
  }, [ready]);
  return { playlists, homeLoaded };
}

export interface SpotifyHome {
  playlists: SpotifyPlaylist[];
  homeLoaded: boolean;
  recent: SpotifyRecent[];
  following: SpotifyArtist[];
  shows: SpotifyShow[];
}

interface Extras {
  recent: SpotifyRecent[];
  following: SpotifyArtist[];
}

// The home list: the playlists, and as extras the recent plays and followed artists. A
// failed extra hides its group; the rest of the library still works. The list counts as
// loaded once the extras have answered too: the recent plays came in above the playlists,
// and the artists below them, after the page had shown, and pushed it about. The followed
// podcasts do not hold it up: each needs a request of its own, which for many shows takes
// seconds; their row comes in below the artists when they are there.
export function useSpotifyHome(ready: boolean): SpotifyHome {
  const { playlists, homeLoaded } = usePlaylists(ready);
  const [extras, setExtras] = useState<Extras | null>(null);
  const [shows, setShows] = useState<SpotifyShow[]>([]);
  useEffect(() => {
    if (!ready) return undefined;
    let alive = true;
    void Promise.all([spotifyRecent().catch(() => []), spotifyFollowing().catch(() => [])]).then(
      ([recent, following]) => {
        if (alive) setExtras({ recent, following });
      }
    );
    void spotifyFollowedShows().then(
      (followed) => alive && setShows(followed),
      // Another account may have been linked since: its shows are not the ones last read.
      () => alive && setShows([])
    );
    return () => {
      alive = false;
    };
  }, [ready]);
  return {
    playlists,
    homeLoaded: homeLoaded && extras !== null,
    recent: extras?.recent ?? [],
    following: extras?.following ?? [],
    shows,
  };
}
