// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { beforeEach, describe, it, expect, vi } from 'vitest';
import { act, render, screen } from '@testing-library/react';
import { flushSync } from 'react-dom';
import userEvent from '@testing-library/user-event';

vi.mock('../../../lib/api');
import * as api from '../../../lib/api';
import { SearchSheet } from '.';

const { sync } = vi.hoisted(() => ({ sync: vi.fn() }));
vi.mock('../../../ui/sync', () => ({ sync }));

beforeEach(() => {
  vi.mocked(api.browseTuneIn).mockResolvedValue(null);
  sync.mockImplementation(flushSync);
});

const renderSearch = (onPick = vi.fn(), onClose = vi.fn()) =>
  render(
    <SearchSheet
      mode={{ search: true }}
      speaker=""
      onMenu={vi.fn()}
      onPresets={vi.fn()}
      onClose={onClose}
      onPick={onPick}
      onSpotifyPlayed={vi.fn()}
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
        onSpotifyPlayed={vi.fn()}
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
});
