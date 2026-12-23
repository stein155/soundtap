// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { describe, it, expect, vi } from 'vitest';
import { act, render, screen, fireEvent } from '@testing-library/react';
import { SpotifyLibrary } from '.';
import type { LoadedPage, SpotifyLibrary as Library } from '../../../hooks/useSpotifyLibrary';
import type { SpotifyRecent } from '../../../lib/spotify';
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

// A ready library on one opened playlist; a test overrides what it looks at.
const library = (over: Partial<Library> = {}): Library => ({
  view: 'ready',
  statusLoaded: true,
  homeLoaded: true,
  playlists: [],
  recent: [],
  following: [],
  trail: [{ kind: 'playlist', uri: page.context, title: page.title }],
  loadingMore: false,
  page,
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
    render(<SpotifyLibrary library={home} player={IDLE} />);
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
    renderWithI18n(<SpotifyLibrary library={home} player={IDLE} />, { lang: 'nl' });
    expect(screen.getAllByText('Nummers die je leuk vindt')).toHaveLength(2);
    expect(screen.queryByText('Liked Songs')).toBeNull();
  });

  it('names the list, not the track, when a track starts it', () => {
    const l = library();
    render(<SpotifyLibrary library={l} player={IDLE} />);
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
    const { rerender } = render(<SpotifyLibrary library={l} player={on(page.context)} />);
    const row = (name: string) => screen.getByRole('button', { name });
    const plain = row('One').childElementCount;
    expect(row('Two').childElementCount).toBe(plain + 1);
    rerender(<SpotifyLibrary library={l} player={on(page.context, 'paused')} />);
    expect(row('Two').childElementCount).toBe(plain);
    rerender(<SpotifyLibrary library={l} player={on('spotify:playlist:other')} />);
    expect(row('Two').childElementCount).toBe(plain);
  });

  it('hands a held track to the preset page and does not play it', () => {
    vi.useFakeTimers();
    const hold = vi.fn();
    const l = library({ hold });
    render(<SpotifyLibrary library={l} player={IDLE} />);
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
    const { rerender } = render(<SpotifyLibrary library={l} player={IDLE} />);
    expect(screen.getAllByText('The Band')).toHaveLength(3);
    // Each track names the artist too; the list under them comes last.
    fireEvent.click(must(screen.getAllByText('The Band').at(-1), 'the artist row'));
    expect(open).toHaveBeenCalledWith({ kind: 'artist', uri: ref.uri, title: ref.name });

    const own = library({ open, page: { ...page, tracks, context: ref.uri } });
    rerender(<SpotifyLibrary library={own} player={IDLE} />);
    expect(screen.queryByText('Artists')).toBeNull();
  });
});
