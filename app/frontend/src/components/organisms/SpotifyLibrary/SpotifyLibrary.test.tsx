// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { describe, it, expect, vi } from 'vitest';
import { act, render, screen, fireEvent } from '@testing-library/react';
import { SpotifyLibrary } from '.';
import type { LoadedPage, SpotifyLibrary as Library } from '../../../hooks/useSpotifyLibrary';
import type { SpotifyEpisode, SpotifyFound, SpotifyRecent } from '../../../lib/spotify';
import type { Player } from '../../../lib/types';
import { must } from '../../../test/must';
import { renderWithI18n } from '../../../test/render';
import { loadLanguage } from '../../../lib/i18n';

const IDLE: Player = { status: 'idle', station: null };

const page: LoadedPage = {
  title: 'Road trip',
  artwork: 'cover.jpg',
  context: 'spotify:playlist:37i9dQZF1DXcBWIGoYBM5M',
  tracks: [
    { uri: 'spotify:track:4Wz1qVlDlRdG4iyDxORgSw', name: 'My Name', artists: [], durationMs: 0 },
  ],
};

// A search with nothing typed; a test overrides what it looks at.
const search = (over: Partial<Library['search']> = {}): Library['search'] => ({
  query: '',
  setQuery: vi.fn(),
  found: null,
  searching: false,
  failed: false,
  empty: false,
  retry: vi.fn(),
  ...over,
});

const atHome = { searching: false, search: { open: vi.fn(), takeFocus: false } };
const inSearch = { ...atHome, searching: true };

// A ready library on one opened playlist; a test overrides what it looks at.
const library = (over: Partial<Library> = {}): Library => ({
  view: 'ready',
  statusLoaded: true,
  homeLoaded: true,
  playlists: [],
  recent: [],
  following: [],
  shows: [],
  trail: [{ kind: 'playlist', uri: page.context, title: page.title }],
  loadingMore: false,
  page,
  search: search(),
  error: '',
  hold: undefined,
  open: vi.fn(),
  canGoUp: true,
  goUp: vi.fn(),
  retry: vi.fn(),
  loadMore: vi.fn(),
  play: vi.fn(),
  disconnect: vi.fn(),
  ...over,
});

describe('SpotifyLibrary', () => {
  it('opens what was played lately and the artists followed from the home list', () => {
    const open = vi.fn();
    const recent: SpotifyRecent[] = [{ kind: 'album', uri: 'spotify:album:1', name: 'Discovery' }];
    const following = [{ uri: 'spotify:artist:1', name: 'Daft Punk' }];
    const home = library({ trail: [], recent, following, open });
    render(<SpotifyLibrary library={home} player={IDLE} {...atHome} />);
    fireEvent.click(screen.getByText('Discovery'));
    expect(open).toHaveBeenLastCalledWith({
      kind: 'album',
      uri: 'spotify:album:1',
      title: 'Discovery',
    });
    fireEvent.click(screen.getByText('Daft Punk'));
    expect(open).toHaveBeenLastCalledWith({
      kind: 'artist',
      uri: 'spotify:artist:1',
      title: 'Daft Punk',
    });
  });

  it('uses the current language for the stored Liked Songs name in the recent ribbon', async () => {
    await loadLanguage('nl');
    const recent: SpotifyRecent[] = [
      { kind: 'playlist', uri: 'spotify:playlist:1', name: 'Liked Songs' },
    ];
    const home = library({ trail: [], recent });
    renderWithI18n(<SpotifyLibrary library={home} player={IDLE} {...atHome} />, { lang: 'nl' });
    expect(screen.getAllByText('Nummers die je leuk vindt')).toHaveLength(2);
    expect(screen.queryByText('Liked Songs')).toBeNull();
  });

  it('names the list, not the track, when a track starts it', () => {
    const l = library();
    render(<SpotifyLibrary library={l} player={IDLE} {...atHome} />);
    fireEvent.click(screen.getByText('My Name'));
    expect(l.play).toHaveBeenCalledWith(
      must(page.tracks[0], 'a track').uri,
      page.context,
      { uri: page.context, name: 'Road trip', artwork: 'cover.jpg' },
      { name: 'My Name', artist: '', artwork: undefined }
    );
  });

  it('marks the track that plays, and only while this list is what plays', () => {
    const tracks = [
      { uri: 'spotify:track:1', name: 'One', artists: [], durationMs: 0 },
      { uri: 'spotify:track:2', name: 'Two', artists: [], durationMs: 0 },
    ];
    const l = library({ page: { ...page, tracks } });
    const on = (tuneInId: string, status: Player['status'] = 'playing'): Player => ({
      status,
      station: { name: 'Road trip', art: '', tuneInId, track: 'Two', artist: '' },
    });
    const { rerender } = render(
      <SpotifyLibrary library={l} player={on(page.context)} {...atHome} />
    );
    const row = (name: string) => screen.getByRole('button', { name });
    const plain = row('One').childElementCount;
    expect(row('Two').childElementCount).toBe(plain + 1);
    rerender(<SpotifyLibrary library={l} player={on(page.context, 'paused')} {...atHome} />);
    expect(row('Two').childElementCount).toBe(plain);
    rerender(<SpotifyLibrary library={l} player={on('spotify:playlist:other')} {...atHome} />);
    expect(row('Two').childElementCount).toBe(plain);
  });

  it('hands a held track to the preset page and does not play it', () => {
    vi.useFakeTimers();
    const hold = vi.fn();
    const l = library({ hold });
    render(<SpotifyLibrary library={l} player={IDLE} {...atHome} />);
    const row = screen.getByText('My Name');
    // react-native-web's press responder: a held mouse button, released after the hold.
    fireEvent.mouseDown(row, { button: 0 });
    act(() => {
      vi.advanceTimersByTime(600);
    });
    fireEvent.mouseUp(row, { button: 0 });
    fireEvent.click(row);
    vi.useRealTimers();
    expect(hold).toHaveBeenCalledWith({
      uri: must(page.tracks[0], 'a track').uri,
      name: 'My Name',
      artwork: undefined,
    });
    expect(l.play).not.toHaveBeenCalled();
  });

  it('opens an artist of the page, once each, and not from their own page', () => {
    const ref = { uri: 'spotify:artist:1', name: 'The Band' };
    const tracks = [
      { uri: 'spotify:track:1', name: 'One', artists: [ref], durationMs: 0 },
      { uri: 'spotify:track:2', name: 'Two', artists: [ref], durationMs: 0 },
    ];
    const open = vi.fn();
    const l = library({ open, page: { ...page, tracks } });
    const { rerender } = render(<SpotifyLibrary library={l} player={IDLE} {...atHome} />);
    expect(screen.getAllByText('The Band')).toHaveLength(3);
    // Each track names the artist too; the list under them comes last.
    fireEvent.click(must(screen.getAllByText('The Band').at(-1), 'the artist row'));
    expect(open).toHaveBeenCalledWith({ kind: 'artist', uri: ref.uri, title: ref.name });

    const own = library({ open, page: { ...page, tracks, context: ref.uri } });
    rerender(<SpotifyLibrary library={own} player={IDLE} {...atHome} />);
    expect(screen.queryByText('Artists')).toBeNull();
  });

  const FOUND: SpotifyFound = {
    tracks: [
      {
        uri: 'spotify:track:1',
        name: 'Aerodynamic',
        artists: [{ uri: 'spotify:artist:1', name: 'Daft Punk' }],
        artwork: 'song.jpg',
        durationMs: 0,
      },
    ],
    artists: [{ uri: 'spotify:artist:1', name: 'Daft Punk' }],
    albums: [{ uri: 'spotify:album:1', name: 'Discovery', artists: [] }],
    playlists: [{ uri: 'spotify:playlist:1', name: 'French Touch', owner: 'Ada', total: 9 }],
  };

  it('plays a song that was found, and marks it while it plays', () => {
    const l = library({ trail: [], page: null, search: search({ query: 'daft', found: FOUND }) });
    const { rerender } = render(<SpotifyLibrary library={l} player={IDLE} {...inSearch} />);
    const row = () => screen.getByRole('button', { name: /^Aerodynamic/u });
    const plain = row().childElementCount;
    fireEvent.click(row());
    expect(l.play).toHaveBeenCalledWith(
      'spotify:track:1',
      undefined,
      { uri: 'spotify:track:1', name: 'Aerodynamic', artwork: 'song.jpg' },
      { name: 'Aerodynamic', artist: 'Daft Punk', artwork: 'song.jpg' }
    );
    const playing: Player = {
      status: 'playing',
      station: { name: 'Aerodynamic', art: '', tuneInId: 'spotify:track:1', track: '', artist: '' },
    };
    rerender(<SpotifyLibrary library={l} player={playing} {...inSearch} />);
    expect(row().childElementCount).toBe(plain + 1);
  });

  it('opens an artist, album or playlist that was found', () => {
    const open = vi.fn();
    const l = library({
      trail: [],
      page: null,
      // The home still loads: that does not hold up a search.
      homeLoaded: false,
      open,
      search: search({ query: 'daft', found: FOUND }),
    });
    render(<SpotifyLibrary library={l} player={IDLE} {...inSearch} />);
    fireEvent.click(screen.getByRole('button', { name: /^Daft Punk/u }));
    fireEvent.click(screen.getByRole('button', { name: /^Discovery/u }));
    fireEvent.click(screen.getByRole('button', { name: /^French Touch/u }));
    expect(open.mock.calls).toEqual([
      [{ kind: 'artist', uri: 'spotify:artist:1', title: 'Daft Punk' }],
      [{ kind: 'album', uri: 'spotify:album:1', title: 'Discovery' }],
      [{ kind: 'playlist', uri: 'spotify:playlist:1', title: 'French Touch' }],
    ]);
  });

  it('offers a retry and Spotify’s own search when a search fails', () => {
    const found = search({ query: ' daft punk ', failed: true });
    const l = library({ trail: [], page: null, search: found });
    render(<SpotifyLibrary library={l} player={IDLE} {...inSearch} />);
    expect(screen.getByText(/You can still browse and play/u)).toBeInTheDocument();
    expect(screen.getByRole('link', { name: 'Search in the Spotify app' })).toHaveAttribute(
      'href',
      'https://open.spotify.com/search/daft%20punk'
    );
    fireEvent.click(screen.getByRole('button', { name: 'Retry' }));
    expect(found.retry).toHaveBeenCalled();
  });

  it('says so when nothing was found', () => {
    const l = library({ trail: [], page: null, search: search({ query: 'qqq', empty: true }) });
    render(<SpotifyLibrary library={l} player={IDLE} {...inSearch} />);
    expect(screen.getByText('Nothing found.')).toBeInTheDocument();
    expect(screen.queryByRole('button', { name: 'Retry' })).toBeNull();
  });

  const LEX = { uri: 'spotify:show:2MAi0BvDc6GTFvKFPXnkCL', name: 'Lex Fridman Podcast' };
  const EPISODE: SpotifyEpisode = {
    uri: 'spotify:episode:0t3NFoql3jFVlFW5iTWfIN',
    name: '#507 – Boris Cherny',
    show: LEX,
    artwork: '/api/spotify/images/ep',
    releaseDate: '2025-03-01',
    durationMs: 9_604_862,
  };

  it('opens a podcast you follow from the home list', () => {
    const open = vi.fn();
    const shows = [{ ...LEX, publisher: 'Lex Fridman' }];
    render(
      <SpotifyLibrary library={library({ trail: [], shows, open })} player={IDLE} {...atHome} />
    );
    expect(screen.getByText('Podcasts you follow')).toBeInTheDocument();
    fireEvent.click(screen.getByRole('button', { name: /^Lex Fridman Podcast/u }));
    expect(open).toHaveBeenCalledWith({ kind: 'show', uri: LEX.uri, title: LEX.name });
  });

  it('opens a podcast and plays an episode on its own from a search', () => {
    const open = vi.fn();
    const found = { ...FOUND, shows: [LEX], episodes: [EPISODE] };
    const l = library({ trail: [], page: null, open, search: search({ query: 'lex', found }) });
    render(<SpotifyLibrary library={l} player={IDLE} {...inSearch} />);
    fireEvent.click(screen.getByRole('button', { name: /^Lex Fridman Podcast/u }));
    expect(open).toHaveBeenCalledWith({ kind: 'show', uri: LEX.uri, title: LEX.name });
    // The row names its show: a search mixes them.
    const row = screen.getByRole('button', { name: /^#507/u });
    expect(row).toHaveTextContent('Lex Fridman Podcast · Mar 1, 2025 · 160 min');
    fireEvent.click(row);
    expect(l.play).toHaveBeenCalledWith(
      EPISODE.uri,
      undefined,
      { uri: EPISODE.uri, name: EPISODE.name, artwork: EPISODE.artwork },
      { name: EPISODE.name, artist: LEX.name, artwork: EPISODE.artwork }
    );
  });

  it('marks only the playing show’s episode when two shows name one alike', () => {
    const other = { ...EPISODE, uri: 'spotify:episode:other', show: { uri: 'x', name: 'Other' } };
    const found = { ...FOUND, episodes: [EPISODE, other] };
    const l = library({ trail: [], page: null, search: search({ query: 'lex', found }) });
    const { rerender } = render(<SpotifyLibrary library={l} player={IDLE} {...inSearch} />);
    const rows = () => screen.getAllByRole('button', { name: /^#507/u });
    const plain = rows().map((row) => row.childElementCount);
    const playing: Player = {
      status: 'playing',
      station: { name: EPISODE.name, art: '', tuneInId: '', track: EPISODE.name, artist: LEX.name },
    };
    rerender(<SpotifyLibrary library={l} player={playing} {...inSearch} />);
    expect(rows().map((row) => row.childElementCount)).toEqual([(plain[0] ?? 0) + 1, plain[1]]);
  });

  // The speaker's artist need not be the show: its publisher, or nothing at all.
  it.each(['Lex Fridman', ''])(
    'marks the one episode of that name whatever the speaker calls its artist (%s)',
    (artist) => {
      const found = { ...FOUND, episodes: [EPISODE] };
      const l = library({ trail: [], page: null, search: search({ query: 'lex', found }) });
      const { rerender } = render(<SpotifyLibrary library={l} player={IDLE} {...inSearch} />);
      const row = () => screen.getByRole('button', { name: /^#507/u });
      const plain = row().childElementCount;
      const playing: Player = {
        status: 'playing',
        station: { name: EPISODE.name, art: '', tuneInId: '', track: EPISODE.name, artist },
      };
      rerender(<SpotifyLibrary library={l} player={playing} {...inSearch} />);
      expect(row().childElementCount).toBe(plain + 1);
    }
  );

  it('leaves the podcasts out of a pick for an alarm', () => {
    const found = { ...FOUND, shows: [LEX], episodes: [EPISODE] };
    const l = library({
      trail: [],
      page: null,
      shows: [LEX],
      search: search({ query: 'x', found }),
    });
    const { rerender } = render(<SpotifyLibrary library={l} player={IDLE} {...inSearch} picking />);
    expect(screen.queryByText(LEX.name)).toBeNull();
    expect(screen.queryByText(EPISODE.name)).toBeNull();
    rerender(<SpotifyLibrary library={l} player={IDLE} {...atHome} picking />);
    expect(screen.queryByText('Podcasts you follow')).toBeNull();
  });

  it('lists a podcast’s episodes without a Play for the whole show, with more to load', () => {
    const show: LoadedPage = {
      title: LEX.name,
      sub: 'Lex Fridman',
      context: LEX.uri,
      tracks: [],
      episodes: [EPISODE],
      next: 50,
    };
    const l = library({ trail: [{ kind: 'show', uri: LEX.uri, title: LEX.name }], page: show });
    const { rerender } = render(<SpotifyLibrary library={l} player={IDLE} {...atHome} />);
    expect(screen.queryByRole('button', { name: 'Play' })).toBeNull();
    expect(screen.queryByText('Songs')).toBeNull();
    const row = screen.getByRole('button', { name: /^#507/u });
    expect(row).toHaveTextContent('Mar 1, 2025 · 160 min');
    expect(row).not.toHaveTextContent('Lex Fridman Podcast');
    fireEvent.click(row);
    expect(l.play).toHaveBeenCalledWith(
      EPISODE.uri,
      undefined,
      expect.objectContaining({ uri: EPISODE.uri }),
      expect.objectContaining({ artist: LEX.name })
    );
    fireEvent.click(screen.getByRole('button', { name: 'Load more' }));
    expect(l.loadMore).toHaveBeenCalled();
    // The speaker has no URI for an episode: its name marks the row that plays.
    const plain = row.childElementCount;
    const playing: Player = {
      status: 'playing',
      station: { name: EPISODE.name, art: '', tuneInId: '', track: EPISODE.name, artist: LEX.name },
    };
    rerender(<SpotifyLibrary library={l} player={playing} {...atHome} />);
    expect(screen.getByRole('button', { name: /^#507/u }).childElementCount).toBe(plain + 1);
  });
});
