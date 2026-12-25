// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { beforeEach, describe, expect, it, vi } from 'vitest';
import { CopyPresets } from './CopyPresets';
import * as api from '../../../lib/api';
import { spotifyStatus } from '../../../lib/spotify';
import { NotifyContext } from '../../../hooks/useNotify';
import { room, preset, spotifyStatus as status } from '../../../hooks/testFixtures';
import { act, fireEvent, renderWithI18n, screen, waitFor, within } from '../../../test/render';
import { settingsFixture as settings } from '../../../test/settings';
import type { Preset } from '../../../lib/types';

vi.mock('../../../lib/api', () => ({
  getPresets: vi.fn(),
  getSettings: vi.fn(),
  storePreset: vi.fn(),
  storeSpotifyPreset: vi.fn(),
  clearPreset: vi.fn(),
  getBluetooth: vi.fn(),
  getCrashReport: vi.fn(),
  getSelfTest: vi.fn(),
  getVersion: vi.fn(),
}));
// The sheet as the app has it, on board; the browser tests load it on demand.
vi.mock('./loadCopySheet', async () => import('./CopySheet'));
vi.mock('../../../lib/spotify', async (orig) => ({
  ...(await orig<typeof import('../../../lib/spotify')>()),
  spotifyStatus: vi.fn(),
}));

const kink = preset({ slot: 1, name: 'KINK', tuneInId: 's1' });
const mix = preset({
  slot: 2,
  source: 'SPOTIFY',
  name: 'Mix',
  tuneInId: null,
  location: 'spotify:playlist:x',
});
const old = preset({ slot: 1, name: 'Old', tuneInId: 's9' });
const kitchen = room({ id: 'kitchen', name: 'Kitchen' });
const bedroom = room({ id: 'bedroom', name: 'Bedroom' });

// What each speaker holds; the mocks below read and write it, as the speakers would.
let held: Partial<Record<string, (Preset | null)[]>>;

beforeEach(() => {
  held = { kitchen: [old, null, null], bedroom: [kink, mix, null] };
  vi.mocked(api.getPresets).mockImplementation(async (id = '') =>
    Promise.resolve(held[id] ? [...held[id]] : null)
  );
  vi.mocked(api.getSettings).mockResolvedValue(settings());
  vi.mocked(spotifyStatus).mockResolvedValue(status({ available: true, connected: true }));
  const put = (slot: number, id: string, value: Preset | null) => {
    held[id] = (held[id] ?? []).map((p, i) => (i === slot - 1 ? value : p));
  };
  vi.mocked(api.storePreset).mockImplementation(async (slot, { tuneInId, name }, id = '') => {
    put(slot, id, preset({ slot, name, tuneInId }));
    return Promise.resolve(null);
  });
  vi.mocked(api.storeSpotifyPreset).mockImplementation(async (slot, { uri, name }, id = '') => {
    put(slot, id, preset({ slot, name, source: 'SPOTIFY', tuneInId: null, location: uri }));
    return Promise.resolve(null);
  });
  vi.mocked(api.clearPreset).mockImplementation(async (slot, id = '') => {
    put(slot, id, null);
    return Promise.resolve(null);
  });
});

const notify = vi.fn();
const openSheet = (rooms = [kitchen, bedroom]) => {
  const view = renderWithI18n(
    <NotifyContext.Provider value={notify}>
      <CopyPresets presets={[kink, mix, null]} rooms={rooms} />
    </NotifyContext.Provider>
  );
  fireEvent.click(screen.getByRole('button', { name: 'Copy to other speakers' }));
  return view;
};
// A speaker's row once it says this. A Pressable that was off takes a press only after the
// effects of the render that turned it on, so those run first.
const row = async (name: RegExp) => {
  const found = await screen.findByRole('checkbox', { name });
  await act(async () => Promise.resolve());
  return found;
};
const copyButton = () =>
  within(screen.getByRole('dialog', { name: 'Copy presets' })).getByRole('button', {
    name: 'Copy',
  });

describe('CopyPresets', () => {
  it('is not offered with one speaker, or with nothing to copy', () => {
    renderWithI18n(<CopyPresets presets={[kink]} rooms={[]} />);
    renderWithI18n(<CopyPresets presets={[null]} rooms={[kitchen]} />);
    expect(screen.queryByRole('button')).not.toBeInTheDocument();
  });

  it('says what changes on each speaker, and which one has them already', async () => {
    openSheet();
    expect(await row(/Kitchen.*Will change: #1, #2/u)).toBeEnabled();
    expect(await row(/Bedroom.*Already has these presets/u)).toHaveAttribute(
      'aria-disabled',
      'true'
    );
    expect(copyButton()).toHaveAttribute('aria-disabled', 'true');
  });

  it('cannot pick a speaker that is away or does not answer', async () => {
    held = {};
    openSheet([kitchen, { ...bedroom, online: false }]);
    expect(await row(/Kitchen.*Not responding/u)).toHaveAttribute('aria-disabled', 'true');
    expect(await row(/Bedroom.*Not responding/u)).toHaveAttribute('aria-disabled', 'true');
  });

  it('says what an alarm there will play, and that Spotify is not linked there', async () => {
    vi.mocked(api.getSettings).mockResolvedValue(
      settings({ alarms: [{ id: 'a', enabled: true, time: '07:00', days: [1], slot: 1 }] })
    );
    vi.mocked(spotifyStatus).mockResolvedValue(status({ available: true }));
    openSheet([kitchen]);
    const kitchenRow = await row(/The 07:00 alarm will then play KINK/u);
    expect(kitchenRow).toHaveTextContent('once this speaker is linked to Spotify too');
  });

  it('copies to the picked speaker and puts it back', async () => {
    openSheet();
    fireEvent.click(await row(/Kitchen.*Will change/u));
    fireEvent.click(copyButton());
    expect(await screen.findByText('Copied: #1, #2')).toBeInTheDocument();
    expect(held['kitchen']?.map((p) => p?.name)).toEqual(['KINK', 'Mix', undefined]);
    expect(screen.queryByText('Bedroom')).not.toBeInTheDocument();

    fireEvent.click(screen.getByRole('button', { name: 'Undo Kitchen' }));
    expect(await screen.findByText('Put back: #1, #2')).toBeInTheDocument();
    expect(held['kitchen']?.map((p) => p?.name)).toEqual(['Old', undefined, undefined]);
    expect(screen.queryByRole('button', { name: 'Undo Kitchen' })).not.toBeInTheDocument();
  });

  it('leaves a preset alone in Undo that was changed since', async () => {
    openSheet([kitchen]);
    fireEvent.click(await row(/Kitchen.*Will change/u));
    fireEvent.click(copyButton());
    await screen.findByText('Copied: #1, #2');
    held['kitchen'] = [preset({ slot: 1, name: 'New', tuneInId: 's7' }), mix, null];
    fireEvent.click(screen.getByRole('button', { name: 'Undo Kitchen' }));
    expect(await screen.findByText(/#1 was changed in the meantime/u)).toBeInTheDocument();
    expect(held['kitchen'].map((p) => p?.name)).toEqual(['New', undefined, undefined]);
  });

  it('names the presets that failed', async () => {
    vi.mocked(api.storeSpotifyPreset).mockRejectedValue(new Error('timeout'));
    openSheet([kitchen]);
    fireEvent.click(await row(/Kitchen.*Will change/u));
    fireEvent.click(copyButton());
    expect(await screen.findByText('Copied: #1')).toBeInTheDocument();
    expect(screen.getByText('Not copied: #2')).toBeInTheDocument();
  });

  it('says how it went in the toast when the sheet closed first, with Undo', async () => {
    let land = vi.fn();
    vi.mocked(api.storePreset).mockImplementation(
      async () =>
        new Promise((resolve) => {
          land = vi.fn(() => resolve(null));
        })
    );
    const view = openSheet([kitchen]);
    fireEvent.click(await row(/Kitchen.*Will change/u));
    fireEvent.click(copyButton());
    await waitFor(() => expect(api.storePreset).toHaveBeenCalled());
    view.unmount();
    land();
    await waitFor(() =>
      expect(notify).toHaveBeenCalledWith('Kitchen: Copied: #1, #2', expect.any(Function))
    );
  });
});
