// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { describe, it, expect, vi } from 'vitest';
import { render, screen } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { RecentList } from './RecentList';
import { HomeContent } from '.';
import type { RecentItem } from '../../../lib/recent';

const item: RecentItem = {
  key: 'tunein:s1',
  name: 'Qmusic',
  art: '',
  tuneInId: 's1',
  spotifyUri: null,
  source: 'TUNEIN',
  stoppedAt: '2026-10-04T09:00:00Z',
  locations: ['s1'],
};

describe('RecentList', () => {
  it('lists recent entries with their service, and plays the tapped one', async () => {
    const play = vi.fn();
    render(<RecentList recent={[item]} speaker="" onPlayRecent={play} onRemoveRecent={vi.fn()} />);
    expect(screen.getByText(/· TuneIn$/u)).toBeInTheDocument();
    await userEvent.click(screen.getByRole('button', { name: /^Qmusic/u }));
    expect(play).toHaveBeenCalledWith(item);
  });

  it('says what the page is for while nothing was played', () => {
    render(<RecentList recent={[]} speaker="" onPlayRecent={vi.fn()} onRemoveRecent={vi.fn()} />);
    expect(screen.getByText(/Speel iets af|Play something/u)).toBeInTheDocument();
  });
});

describe('HomeContent', () => {
  const props = {
    recent: [],
    speaker: '',
    speakerName: 'Woonkamer',
    onPlayRecent: vi.fn(),
    onRemoveRecent: vi.fn(),
    onAllRecent: vi.fn(),
    onSearch: vi.fn(),
  };

  // Before the speaker says whether Spotify is linked, the card must not claim either way.
  it('says nothing about Spotify until its status is known', () => {
    const { rerender } = render(<HomeContent {...props} spotifyReady={null} />);
    expect(screen.queryByText(/Spotify app|Spotify-app/u)).not.toBeInTheDocument();
    expect(screen.queryByText(/playlists/u)).not.toBeInTheDocument();
    rerender(<HomeContent {...props} spotifyReady={false} />);
    expect(screen.getByText(/Woonkamer/u)).toBeInTheDocument();
  });

  // TuneIn's mark on the Find new row: black and white in the text's colour, on no tile.
  it("shows TuneIn's mark on no tile colour, in the text's colour", () => {
    const { container } = render(<HomeContent {...props} spotifyReady />);
    const mark = container.querySelector<SVGSVGElement>('svg.tunein-logo');
    if (!mark?.parentElement) throw new Error('no TuneIn mark on the home page');
    for (const el of [mark, mark.parentElement]) {
      expect(getComputedStyle(el).backgroundColor).toMatch(
        /^(?:|transparent|rgba\(0, 0, 0, 0\))$/u
      );
    }
    expect(mark.style.color).toBe('var(--ink)');
  });
});
