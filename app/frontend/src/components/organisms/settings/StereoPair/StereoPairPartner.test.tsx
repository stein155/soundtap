// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { beforeEach, describe, expect, it, vi } from 'vitest';
import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { StereoPair } from './index';
import { followSpeaker, getChannel, setChannel, type Channel } from '../../../../lib/api/multiroom';
import { room as roomFixture } from '../../../../hooks/testFixtures';

vi.mock('../../../../lib/api/multiroom', async (actual) => ({
  ...(await actual<typeof import('../../../../lib/api/multiroom')>()),
  getChannel: vi.fn(),
  followSpeaker: vi.fn(async () => undefined),
  setChannel: vi.fn(async () => undefined),
}));

// Woonkamer (left) leads its pair with Hal (right), and Keuken plays along with the pair.
const woonkamer = roomFixture({ id: 'woonkamer', name: 'Woonkamer' });
const keuken = roomFixture({ id: 'keuken', name: 'Keuken', linkedTo: 'woonkamer' });
const hal = roomFixture({ id: 'hal', name: 'Hal', linkedTo: 'woonkamer' });
const sides: Record<string, Channel> = { woonkamer: 'left', hal: 'right' };

describe('StereoPair of a pair that leads another speaker too', () => {
  beforeEach(() => vi.clearAllMocks());

  // The page took the first speaker grouped with this one for its partner: it named Keuken,
  // and unpairing let Keuken go, while Hal kept following on its one side.
  it('names the partner and unpairs it, not the other speaker', async () => {
    vi.mocked(getChannel).mockImplementation(async (speaker) => sides[speaker ?? ''] ?? 'stereo');
    render(<StereoPair room={woonkamer} rooms={[woonkamer, keuken, hal]} onChanged={vi.fn()} />);
    expect(await screen.findByText('Paired with Hal. This speaker plays left.')).toBeTruthy();
    fireEvent.click(screen.getByRole('button', { name: 'Unpair' }));
    fireEvent.click(await screen.findByRole('button', { name: 'Unpair' }));
    await waitFor(() => expect(followSpeaker).toHaveBeenCalledWith('', 'hal'));
    expect(followSpeaker).not.toHaveBeenCalledWith('', 'keuken');
    expect(setChannel).toHaveBeenCalledWith('stereo', 'hal');
  });

  // Hal is away but still counts as following: it is the partner to let go, not Keuken.
  it('unpairs a partner that is away', async () => {
    vi.mocked(getChannel).mockImplementation(async (speaker) => sides[speaker ?? ''] ?? 'stereo');
    const away = { ...hal, online: false };
    render(<StereoPair room={woonkamer} rooms={[woonkamer, keuken, away]} onChanged={vi.fn()} />);
    expect(await screen.findByText('Paired with Hal. This speaker plays left.')).toBeTruthy();
  });

  it('does not guess the partner before the others answered', async () => {
    vi.mocked(getChannel).mockImplementation(async (speaker) =>
      speaker === 'woonkamer'
        ? 'left'
        : new Promise<Channel>(() => {
            // never answers
          })
    );
    render(<StereoPair room={woonkamer} rooms={[woonkamer, keuken, hal]} onChanged={vi.fn()} />);
    await waitFor(() => expect(getChannel).toHaveBeenCalledTimes(4));
    expect(screen.queryByText(/Paired with/u)).toBeNull();
    expect(screen.queryByRole('button', { name: 'Unpair' })).toBeNull();
  });

  // A half whose partner is gone and that leads one other speaker: that speaker was taken for
  // the partner until it answered.
  it('does not take the one speaker left for the partner before it answered', async () => {
    vi.mocked(getChannel).mockImplementation(async (speaker) =>
      speaker === 'woonkamer'
        ? 'left'
        : new Promise<Channel>(() => {
            // never answers
          })
    );
    render(<StereoPair room={woonkamer} rooms={[woonkamer, keuken]} onChanged={vi.fn()} />);
    await waitFor(() => expect(getChannel).toHaveBeenCalledTimes(3));
    expect(screen.queryByText(/Paired with/u)).toBeNull();
  });
});
