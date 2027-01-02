// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { act, render, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { setSpotifyShuffle, spotifyModes } from '../../../lib/api/playback';
import { ModesFor, TransportControls, type TransportModes } from './parts';
import { must } from '../../../test/must';

vi.mock('../../../lib/api/playback', () => ({
  spotifyModes: vi.fn(),
  setSpotifyShuffle: vi.fn().mockResolvedValue(null),
}));

// Spotify's modes on their own: shuffle, and no repeat.
function SpotifyModes({ speaker }: { readonly speaker?: string }) {
  return (
    <ModesFor now={{ standby: false, source: 'SPOTIFY' }} speaker={speaker}>
      {(m) =>
        m && (
          <>
            {m.shuffle}
            {m.repeat}
          </>
        )
      }
    </ModesFor>
  );
}

const transport = (modes: TransportModes | null) => (
  <TransportControls
    action="pause"
    label="Pause"
    canControl
    skips
    onPress={vi.fn()}
    onSkip={vi.fn()}
    modes={modes}
  />
);

describe('the transport row', () => {
  beforeEach(() => vi.clearAllMocks());

  // Spotify has no repeat: its place stays empty, so the row stays centred.
  it('puts shuffle left of previous, and no repeat for Spotify', async () => {
    vi.mocked(spotifyModes).mockResolvedValue({ shuffle: false, repeat: 'off' });
    render(
      <ModesFor now={{ standby: false, source: 'SPOTIFY' }} speaker="a">
        {transport}
      </ModesFor>
    );
    await waitFor(() => expect(spotifyModes).toHaveBeenCalledWith('a'));
    const names = screen.getAllByRole('button').map((b) => b.getAttribute('aria-label'));
    expect(names).toEqual(['Shuffle', 'Previous track', 'Pause', 'Next track']);
    // Off: shown dimmed, and said so.
    expect(screen.getByRole('button', { name: 'Shuffle' })).toHaveAttribute(
      'aria-pressed',
      'false'
    );
  });

  it('keeps radio to its own buttons', () => {
    render(
      <ModesFor now={{ standby: false, source: 'TUNEIN' }} speaker="a">
        {transport}
      </ModesFor>
    );
    const names = screen.getAllByRole('button').map((b) => b.getAttribute('aria-label'));
    expect(names).toEqual(['Previous track', 'Pause', 'Next track']);
    expect(spotifyModes).not.toHaveBeenCalled();
  });
});

describe('Spotify modes', () => {
  beforeEach(() => vi.clearAllMocks());

  it('shows what the session has and sends the change', async () => {
    vi.mocked(spotifyModes).mockResolvedValue({ shuffle: true, repeat: 'off' });
    render(<SpotifyModes speaker="a" />);
    const buttons = screen.getAllByRole('button');
    expect(buttons).toHaveLength(1);
    const shuffle = must(buttons[0], 'shuffle');
    await waitFor(() => expect(shuffle).toHaveAttribute('aria-pressed', 'true'));

    await userEvent.click(shuffle);
    expect(setSpotifyShuffle).toHaveBeenCalledWith(false, 'a');
  });

  it('keeps a tap when a poll that left before it answers late', async () => {
    let answer: (modes: { shuffle: boolean; repeat: 'off' }) => void = vi.fn();
    vi.mocked(spotifyModes)
      .mockImplementationOnce(
        async () =>
          new Promise((resolve) => {
            answer = resolve;
          })
      )
      .mockResolvedValue({ shuffle: true, repeat: 'off' });
    vi.mocked(setSpotifyShuffle).mockReturnValueOnce(new Promise(vi.fn()));
    render(<SpotifyModes />);
    const shuffle = must(screen.getAllByRole('button')[0], 'shuffle');
    await userEvent.click(shuffle);
    expect(shuffle).toHaveAttribute('aria-pressed', 'true');
    await act(async () => {
      answer({ shuffle: false, repeat: 'off' });
      await Promise.resolve();
    });
    expect(shuffle).toHaveAttribute('aria-pressed', 'true');
  });
});

describe('the skips of a podcast', () => {
  it('move within the episode, and say how far', async () => {
    const skip = vi.fn();
    render(
      <TransportControls
        action="pause"
        label="Pause"
        canControl
        skips
        jumps
        onPress={vi.fn()}
        onSkip={skip}
        modes={null}
      />
    );
    await userEvent.click(screen.getByRole('button', { name: 'Back 15 seconds' }));
    await userEvent.click(screen.getByRole('button', { name: 'Forward 30 seconds' }));
    expect(skip.mock.calls).toEqual([['previous'], ['next']]);
    expect(screen.queryByRole('button', { name: 'Next' })).not.toBeInTheDocument();
  });
});
