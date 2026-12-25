// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { beforeEach, describe, it, expect, vi } from 'vitest';
import { act, fireEvent, render, screen } from '@testing-library/react';
import { flushSync } from 'react-dom';
import userEvent from '@testing-library/user-event';

vi.mock('../../../lib/api');
import * as api from '../../../lib/api';
import * as spotify from '../../../lib/spotify';
import type { Player } from '../../../lib/types';
import { station } from '../../../hooks/testFixtures';
import { SearchSheet } from '.';

const { sync } = vi.hoisted(() => ({ sync: vi.fn() }));
vi.mock('../../../ui/sync', () => ({ sync }));

beforeEach(() => {
  vi.mocked(api.browseTuneIn).mockResolvedValue(null);
  sync.mockImplementation(flushSync);
});

const IDLE: Player = { status: 'idle', station: null };

const renderSearch = (onPick = vi.fn(), onClose = vi.fn()) =>
  render(
    <SearchSheet
      mode={{ search: true }}
      speaker=""
      onMenu={vi.fn()}
      onPresets={vi.fn()}
      onClose={onClose}
      onPick={onPick}
      onPlaySpotify={vi.fn()}
      player={IDLE}
    />
  );

// No I18nProvider here, so the labels are English.
describe('SearchSheet', () => {
  // The app's twin of ui/sync cannot draw at once: the field was not there yet to focus.
  it('puts the cursor in the field, where the page cannot draw at once either', async () => {
    sync.mockImplementation((change: () => void) => change());
    render(
      <SearchSheet
        mode={{}}
        speaker=""
        onMenu={vi.fn()}
        onPresets={vi.fn()}
        onClose={vi.fn()}
        onPick={vi.fn()}
        onPlaySpotify={vi.fn()}
        player={IDLE}
      />
    );
    await userEvent.click(await screen.findByRole('button', { name: /^Search/u }));
    expect(screen.getByRole('searchbox')).toHaveFocus();
  });

  it('names the search in its bar, with the field under it', async () => {
    // The directory it reads behind the search answers before the test looks.
    await act(async () => {
      renderSearch();
    });
    expect(screen.getByRole('heading', { level: 1, name: 'Search' })).toBeInTheDocument();
    expect(screen.getByRole('searchbox')).toBeInTheDocument();
  });

  // The owner wants TuneIn's mark plain: black and white in the text's colour, never on a
  // tile or badge of TuneIn's own colours.
  it("shows TuneIn's mark in the bar in the text's colour, on no background", async () => {
    await act(async () => {
      renderSearch();
    });
    const heading = screen.getByRole('heading', { level: 1, name: 'Search' });
    const mark = heading.querySelector<SVGSVGElement>('svg.tunein-logo');
    expect(mark).not.toBeNull();
    for (let el: Element | null = mark; el && el !== heading; el = el.parentElement) {
      expect(getComputedStyle(el).backgroundColor).toMatch(
        /^(?:|transparent|rgba\(0, 0, 0, 0\))$/u
      );
    }
    expect(mark?.style.color).toBe('var(--ink)');
  });

  it('stays on the results after a pick, puts the keyboard away and marks what plays', async () => {
    const jazz = station({ tuneInId: 's1', name: 'Jazz' });
    const news = station({ tuneInId: 's2', name: 'News' });
    vi.mocked(api.searchTuneIn).mockResolvedValue([jazz, news]);
    const onPick = vi.fn();
    const onClose = vi.fn();
    const sheet = (player: Player) => (
      <SearchSheet
        mode={{ search: true }}
        speaker=""
        onMenu={vi.fn()}
        onPresets={vi.fn()}
        onClose={onClose}
        onPick={onPick}
        onPlaySpotify={vi.fn()}
        player={player}
      />
    );
    const { rerender } = render(sheet(IDLE));
    await userEvent.type(screen.getByRole('searchbox'), 'radio');
    const row = await screen.findByRole('button', { name: 'Jazz' });
    const plain = row.childElementCount;
    screen.getByRole('searchbox').focus();
    fireEvent.click(row);
    expect(onPick).toHaveBeenCalledWith(jazz);
    expect(onClose).not.toHaveBeenCalled();
    expect(screen.getByRole('searchbox')).toHaveValue('radio');
    expect(screen.getByRole('searchbox')).not.toHaveFocus();

    const playing = { name: 'Jazz', art: '', tuneInId: 's1', track: '', artist: '' };
    rerender(sheet({ status: 'playing', station: playing }));
    expect(screen.getByRole('button', { name: 'Jazz' }).childElementCount).toBe(plain + 1);
    expect(screen.getByRole('button', { name: 'News' }).childElementCount).toBe(plain);
  });

  it('plays a station from a link, on a page of its own', async () => {
    const onPick = vi.fn();
    renderSearch(onPick);
    await userEvent.click(screen.getByRole('button', { name: /^Play from a link/u }));
    const page = await screen.findByRole('dialog', { name: 'Play from a link' });
    expect(page).toBeInTheDocument();
    await userEvent.type(
      screen.getByLabelText('Link to the stream'),
      'https://radio.test/live.mp3'
    );
    await userEvent.type(screen.getByLabelText('Name'), 'My radio');
    await userEvent.click(screen.getByRole('button', { name: 'Play station' }));
    expect(onPick).toHaveBeenCalledWith(
      expect.objectContaining({ tuneInId: 'https://radio.test/live.mp3', name: 'My radio' })
    );
  });

  it('folds the help for a stream that does not play away until asked for', async () => {
    renderSearch();
    await userEvent.click(screen.getByRole('button', { name: /^Play from a link/u }));
    const help = await screen.findByRole('button', { name: 'Stream not working?' });
    expect(help).toHaveAttribute('aria-expanded', 'false');
    expect(screen.queryByText('Wrong link')).not.toBeInTheDocument();
    await userEvent.click(help);
    expect(help).toHaveAttribute('aria-expanded', 'true');
    expect(screen.getByText('Wrong link')).toBeVisible();
  });

  // The field opens over Spotify's home; a page opened from the results covers it, and back
  // walks the same way: page, results, home.
  it('searches Spotify and comes back to the results from a page', async () => {
    vi.spyOn(spotify, 'spotifyStatus').mockResolvedValue({
      available: true,
      authenticated: true,
      connected: true,
      reauthRequired: false,
      state: 'connected',
    });
    vi.spyOn(spotify, 'spotifyMyPlaylists').mockResolvedValue({ items: [], total: 0 });
    vi.spyOn(spotify, 'spotifyRecent').mockResolvedValue([]);
    vi.spyOn(spotify, 'spotifyFollowing').mockResolvedValue([]);
    const search = vi.spyOn(spotify, 'spotifySearch').mockResolvedValue({
      tracks: [],
      artists: [{ uri: 'spotify:artist:1', name: 'Daft Punk' }],
      albums: [],
      playlists: [],
    });
    vi.spyOn(spotify, 'spotifyArtist').mockResolvedValue({
      artist: { uri: 'spotify:artist:1', name: 'Daft Punk' },
      topTracks: [],
      albums: [],
    });
    const onClose = vi.fn();
    render(
      <SearchSheet
        mode={{ service: 'spotify' }}
        speaker=""
        onMenu={vi.fn()}
        onPresets={vi.fn()}
        onClose={onClose}
        onPick={vi.fn()}
        onPlaySpotify={vi.fn()}
        player={IDLE}
      />
    );
    await userEvent.click(await screen.findByRole('button', { name: 'Search Spotify' }));
    const field = screen.getByRole('searchbox', { name: 'Songs, artists, albums…' });
    expect(field).toHaveFocus();
    await userEvent.type(field, 'daft');
    await userEvent.click(await screen.findByRole('button', { name: /^Daft Punk/u }));
    expect(search.mock.calls).toEqual([['daft']]);
    expect(screen.queryByRole('searchbox')).toBeNull();
    expect(await screen.findByRole('button', { name: 'Play' })).toBeInTheDocument();

    await userEvent.click(screen.getByRole('button', { name: 'Back' }));
    expect(screen.getByRole('searchbox')).toHaveValue('daft');
    expect(screen.getByRole('button', { name: /^Daft Punk/u })).toBeInTheDocument();
    await userEvent.click(screen.getByRole('button', { name: 'Back' }));
    expect(await screen.findByRole('button', { name: 'Search Spotify' })).toBeInTheDocument();
    expect(onClose).not.toHaveBeenCalled();
  });
});
