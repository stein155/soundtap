// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2027 SoundTap contributors

import { describe, it, expect, vi, beforeEach } from 'vitest';
import { act, fireEvent } from '@testing-library/react';
import { renderWithI18n } from '../../../../test/render';
import { settingsFixture } from '../../../../test/settings';
import { room } from '../../../../hooks/testFixtures';
import * as api from '../../../../lib/api';
import type { Answer } from '../../../../hooks/useHouseholdSpotify';
import type { SpotifySetup } from '../../../../lib/types';
import { Spotify } from '.';

vi.mock('../../../../lib/api', async (actual) => ({
  keyLooksRight: (await actual<typeof import('../../../../lib/api')>()).keyLooksRight,
  getSettings: vi.fn(),
  saveSettings: vi.fn(),
  getSpotifySetup: vi.fn(),
  setSpotifyKey: vi.fn(),
}));

const KEY = 'k3y-0f-s0l0ist';
const kitchen = room({ id: 'a', name: 'Kitchen', self: true });
const study = room({ id: 'b', name: 'Study', model: 'SoundTouch 20' });

// Each speaker's setup, as GET /api/spotify/setup answers it; the tests move it on.
let setups: Record<string, Answer> = {};
// A speaker the key does not reach (POST fails).
let unreachable = new Set<string>();

// Long enough for the page's next look at the speakers (every 2 s).
const WAIT = { timeout: 3500 };

beforeEach(() => {
  vi.clearAllMocks();
  setups = { a: { state: 'noKey' }, b: { state: 'noKey' } };
  unreachable = new Set();
  vi.mocked(api.getSettings).mockResolvedValue(settingsFixture());
  vi.mocked(api.getSpotifySetup).mockImplementation(async (id) => setups[id ?? ''] ?? null);
  vi.mocked(api.setSpotifyKey).mockImplementation(async (_key, id) => {
    if (unreachable.has(id ?? '')) throw new Error('unreachable');
    const setup: SpotifySetup = { state: 'downloading', done: 0, total: 0 };
    setups[id ?? ''] = setup;
    return setup;
  });
});

describe('Spotify', () => {
  it('sets up two speakers: key, speakers, install with one failing, and linking', async () => {
    unreachable.add('b');
    const q = renderWithI18n(<Spotify rooms={[kitchen, study]} />);
    fireEvent.click(await q.findByRole('button', { name: 'Set up Spotify' }));
    expect(q.getByText('Step 1 of 5')).toBeTruthy();
    expect(q.getByText('Make your own key')).toBeTruthy();
    fireEvent.click(q.getByRole('button', { name: 'I have my key' }));

    expect(q.getByText('Step 2 of 5')).toBeTruthy();
    fireEvent.change(q.getByLabelText('API key'), { target: { value: 'not a key' } });
    expect(
      q.getByText('That doesn’t look like a whole key. Copy it again, without spaces.')
    ).toBeTruthy();
    expect(q.getByRole('button', { name: 'Next' })).toHaveProperty('disabled', true);
    fireEvent.change(q.getByLabelText('API key'), { target: { value: ` ${KEY}\n` } });
    fireEvent.click(q.getByRole('button', { name: 'Next' }));

    expect(q.getByText('On which speakers?')).toBeTruthy();
    expect(q.getAllByRole('checkbox').map((c) => c.getAttribute('aria-checked'))).toEqual([
      'true',
      'true',
    ]);
    await act(async () => {
      fireEvent.click(q.getByRole('button', { name: 'Install on 2 speakers' }));
    });
    expect(vi.mocked(api.setSpotifyKey).mock.calls).toEqual([
      [KEY, 'a'],
      [KEY, 'b'],
    ]);
    expect(q.getByText('Installing Spotify')).toBeTruthy();
    expect(q.getByText('The key didn’t reach this speaker')).toBeTruthy();

    setups['a'] = { state: 'ready', build: '1.2.3' };
    expect(await q.findByText('Didn’t work on 1 speaker', {}, WAIT)).toBeTruthy();
    fireEvent.click(q.getByRole('button', { name: 'Continue with 1 speaker' }));

    expect(q.getByText('Choose each speaker once')).toBeTruthy();
    expect(q.getByText('0 of 1 linked')).toBeTruthy();
    expect(q.getByText('Waiting until you choose it in Spotify')).toBeTruthy();
    setups['a'] = { state: 'connected', build: '1.2.3' };
    expect(await q.findByText('Spotify is ready', {}, WAIT)).toBeTruthy();
    expect(q.getByText('Kitchen is now in the Spotify app under Devices.')).toBeTruthy();
  });

  it('skips choosing the speakers with one, and says when Spotify refuses the key', async () => {
    const q = renderWithI18n(<Spotify rooms={[kitchen]} />);
    fireEvent.click(await q.findByRole('button', { name: 'Set up Spotify' }));
    expect(q.getByText('Step 1 of 4')).toBeTruthy();
    fireEvent.click(q.getByRole('button', { name: 'I have my key' }));
    fireEvent.change(q.getByLabelText('API key'), { target: { value: KEY } });
    await act(async () => {
      fireEvent.click(q.getByRole('button', { name: 'Next' }));
    });
    expect(q.getByText('Step 3 of 4')).toBeTruthy();
    setups['a'] = { state: 'ready' };
    expect(await q.findByText('Installed', {}, WAIT)).toBeTruthy();
    fireEvent.click(q.getByRole('button', { name: 'Continue' }));
    setups['a'] = { state: 'failed', reason: 'refused' };
    expect(await q.findByText('Spotify refuses your key', {}, WAIT)).toBeTruthy();
    fireEvent.click(q.getByRole('button', { name: 'Paste key again' }));
    expect(q.getByText('Paste your key')).toBeTruthy();
    expect(q.getByLabelText('API key')).toHaveProperty('value', '');
  });

  it('manages the speakers with Spotify: link one, add one, replace the key', async () => {
    setups = { a: { state: 'ready', build: '1.2.3' }, b: { state: 'noKey' } };
    const q = renderWithI18n(<Spotify rooms={[kitchen, study]} />);
    expect(await q.findByText('Not chosen in Spotify yet')).toBeTruthy();
    expect(q.queryByText('Study')).toBeNull();
    expect(q.getByText('Up to date')).toBeTruthy();

    fireEvent.click(q.getByRole('button', { name: 'Link' }));
    expect(q.getByText('Choose each speaker once')).toBeTruthy();
    fireEvent.click(q.getByRole('button', { name: 'Do the rest later' }));

    fireEvent.click(q.getByRole('button', { name: 'Add' }));
    fireEvent.change(q.getByLabelText('API key'), { target: { value: KEY } });
    await act(async () => {
      fireEvent.click(q.getByRole('button', { name: 'Next' }));
    });
    expect(vi.mocked(api.setSpotifyKey).mock.calls).toEqual([[KEY, 'b']]);
  });

  it('keeps only the switch where every speaker is older than the set-up', async () => {
    setups = { a: 'old', b: 'old' };
    const q = renderWithI18n(<Spotify rooms={[kitchen, study]} />);
    expect(await q.findByRole('switch', { name: 'Spotify Connect' })).toBeTruthy();
    expect(q.queryByRole('button', { name: 'Set up Spotify' })).toBeNull();
  });
});
