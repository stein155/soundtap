// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import type {
  SpotifyArtist,
  SpotifyPlaylist,
  SpotifyRecent,
  SpotifyShow,
  SpotifyView,
} from '../lib/spotify';
import { useSpotifyHome } from './spotify/home';
import { useLibraryPages, type LibraryPage, type LoadedPage } from './spotify/pages';
import { useSpotifySearch, type SpotifySearch } from './spotify/search';
import { useSpotifyError, useSpotifySession } from './spotify/session';

export type { LibraryPage, LoadedPage } from './spotify/pages';

export interface PlayItem {
  uri: string;
  name: string;
  artwork?: string | undefined;
}

// The song a list starts at, for the bars to name while it starts.
export interface PlayTrack {
  name: string;
  artist: string;
  artwork?: string | undefined;
}

// Plays a track (uri), a list (context), or a list from one of its tracks. `item` is what
// then plays by name and what a held preset key stores.
export type PlaySpotify = (
  uri: string | undefined,
  context: string | undefined,
  item: PlayItem,
  track?: PlayTrack
) => Promise<void>;

export interface SpotifyLibrary {
  view: SpotifyView;
  statusLoaded: boolean;
  playlists: SpotifyPlaylist[];
  homeLoaded: boolean;
  recent: SpotifyRecent[];
  following: SpotifyArtist[];
  shows: SpotifyShow[];
  trail: LibraryPage[];
  loadingMore: boolean;
  page: LoadedPage | null;
  search: SpotifySearch;
  error: string;
  hold: ((item: PlayItem) => void) | undefined;
  open: (next: LibraryPage) => void;
  canGoUp: boolean;
  goUp: () => void;
  retry: () => void;
  loadMore: () => Promise<void>;
  play: PlaySpotify;
  disconnect: () => Promise<void>;
}

// The selected speaker's own Spotify library (its librespot session, ADR 0014): Liked
// Songs, playlists, recent plays, followed artists and podcasts, drilled into tracks,
// albums, artists and episodes, and a search over all of Spotify. `hold` saves what a row
// holds on a preset.
// `start` plays on that speaker; the library stays where it is and only says why it failed.
// `opened`: the sheet is open. Closing it resets the library; switching to the TuneIn tab
// and back does not.
export function useSpotifyLibrary(
  active: boolean,
  hold: ((item: PlayItem) => void) | undefined,
  start: PlaySpotify,
  opened = active
): SpotifyLibrary {
  const { view, statusLoaded, renew, disconnect } = useSpotifySession(active);
  const home = useSpotifyHome(active && view === 'ready');
  const { error, setError, showError } = useSpotifyError(renew);
  const search = useSpotifySearch(active && view === 'ready', renew);
  const pages = useLibraryPages(opened, { setError, showError });
  const { trail, show, openingRef } = pages;

  const play: PlaySpotify = async (uri, context, item, track) => {
    setError('');
    // The request finishes on the speaker either way, but a sheet closed meanwhile has
    // nothing to hear about it.
    const open = openingRef.current;
    try {
      await start(uri, context, item, track);
    } catch (e) {
      if (open === openingRef.current) showError(e);
    }
  };

  return {
    view,
    statusLoaded,
    ...home,
    trail,
    loadingMore: pages.loadingMore,
    page: pages.page,
    search,
    error,
    hold,
    open: (next: LibraryPage) => show([...trail, next]),
    canGoUp: trail.length > 0,
    goUp: () => show(trail.slice(0, -1)),
    retry: () => show(trail),
    loadMore: pages.loadMore,
    play,
    disconnect,
  };
}
