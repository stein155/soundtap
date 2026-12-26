// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { describe, it, expect, vi, beforeEach, beforeAll } from 'vitest';
import { fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';

vi.mock('../../lib/api');
import * as apiModule from '../../lib/api';

const api = vi.mocked(apiModule);

import App from '../../App';
import { settingsFixture } from '../../test/settings';
import { station, version } from '../../hooks/testFixtures';
import { must } from '../../test/must';

const PRESETS = [{ slot: 1, name: 'Radio Foo', tuneInId: 's1', location: '', logo: '' }, null];

const PLAYING = {
  standby: false,
  source: 'TUNEIN',
  playStatus: 'PLAY_STATE',
  stationName: 'Radio Foo',
  tuneInId: 's1',
  track: '',
  artist: '',
  art: '',
};

// The source pages (TuneIn, the search, Settings) load when first opened. Compiling their code
// cold under load outlasts a find's 10 s, so it is loaded once here, and a find waits only for
// the page.
beforeAll(async () => {
  await import('./SourcePage');
}, 120000);

beforeEach(() => {
  vi.clearAllMocks();
  window.history.replaceState({}, '', '/');
  Object.defineProperty(window.navigator, 'languages', { configurable: true, value: ['en-US'] });
  api.getNowPlaying.mockResolvedValue({ standby: true });
  api.getVolume.mockResolvedValue(30);
  api.getDevices.mockResolvedValue([]);
  api.getMultiroom.mockResolvedValue([]);
  api.getPresets.mockResolvedValue(PRESETS);
  api.getSettings.mockResolvedValue(
    settingsFixture({ name: 'Kitchen', model: 'ST20', language: 'en' })
  );
  api.getVersion.mockResolvedValue(
    version({ version: '1.2.3', os: '', app: '', updatable: false, updateMode: 'unmanaged' })
  );
  api.getReleases.mockResolvedValue({
    current: '1.2.3',
    updatable: false,
    stable: null,
  });
  api.getBluetooth.mockResolvedValue({
    adapter: false,
    alias: '',
    powered: false,
    discoverable: false,
    devices: [],
  });
  api.getMqttStatus.mockResolvedValue({ connected: false, lastError: '' });
  api.browseTuneIn.mockResolvedValue({ categories: [], stations: [] });
  api.getRecent.mockResolvedValue([]);
  api.getFavorites.mockResolvedValue([]);
  api.getUserSources.mockResolvedValue(['AUX']);
  api.getSleep.mockResolvedValue({ minutes: 0, endsAt: '' });
  api.playPreset.mockResolvedValue(null);
  api.stopPlayback.mockResolvedValue(null);
  api.setPower.mockResolvedValue(null);
  api.selectUserSource.mockResolvedValue(null);
});

// Settings through the menu, once its page is there. The first time, a placeholder with the
// same name and its own Menu button stands in while the page's code loads (PageLoading), and a
// press on that button is lost when the page replaces it.
async function openSettings() {
  await userEvent.click(await screen.findByRole('button', { name: 'Menu' }));
  await userEvent.click(await screen.findByRole('button', { name: 'Settings' }));
  await screen.findByRole('button', { name: /^About SoundTap/u });
}

describe('HomePage', () => {
  it('opens the presets from the idle bar and plays the tapped slot', async () => {
    render(<App />);
    await userEvent.click(await screen.findByRole('button', { name: /Pick something to play/u }));
    const presets = await screen.findByRole('dialog', { name: 'Presets & favorites' });
    await userEvent.click(await screen.findByText('Radio Foo'));
    await waitFor(() => expect(api.playPreset).toHaveBeenCalledTimes(1));
    expect(must(api.playPreset.mock.calls[0], 'the play')[0]).toBe(1);
    // Playing closes the sheet.
    await waitFor(() => expect(presets).not.toBeInTheDocument());
  }, 30000);

  it('stays on TuneIn after a station is picked there', async () => {
    const jazz = station({ tuneInId: 's9', name: 'Jazz' });
    api.browseTuneIn.mockResolvedValue({ categories: [], stations: [jazz] });
    api.selectStation.mockResolvedValue(null);
    render(<App />);
    await userEvent.click(await screen.findByRole('button', { name: 'Menu' }));
    await userEvent.click(await screen.findByRole('button', { name: /^TuneIn/u }));
    await userEvent.click(await screen.findByRole('button', { name: 'Jazz' }));
    await waitFor(() => expect(api.selectStation).toHaveBeenCalledWith('s9', 'Jazz', ''));
    // The bar names it, over the page it was picked on.
    expect(
      await screen.findByRole('button', { name: /^Open player: Jazz(?:, |$)/u })
    ).toBeVisible();
    expect(screen.getByRole('heading', { level: 1, name: 'TuneIn' })).toBeInTheDocument();
  }, 30000);

  // As a station that plays: no page in between that asks what a press starts.
  it('puts the podcast that plays on a held preset at once', async () => {
    const feed = 'https://pod.example/feed';
    api.getNowPlaying.mockResolvedValue({
      ...PLAYING,
      source: 'UPNP',
      stationName: 'De Ochtend',
      tuneInId: null,
      track: 'Kerst',
      podcast: { feed, episode: 'e2' },
    });
    api.storePodcastPreset.mockResolvedValue(null);
    render(<App />);
    // The bar names the episode.
    expect(
      await screen.findByRole('button', { name: /^Open player: Kerst(?:, |$)/u })
    ).toBeVisible();
    await userEvent.click(await screen.findByRole('button', { name: 'Presets' }));
    const presets = await screen.findByRole('dialog', { name: 'Presets & favorites' });
    // What a held pointer does, from the keyboard.
    fireEvent.keyDown(await within(presets).findByText('Radio Foo'), { key: 'ContextMenu' });
    await waitFor(() =>
      expect(api.storePodcastPreset).toHaveBeenCalledWith(
        1,
        { name: 'De Ochtend', location: `resume:${feed}`, logo: '' },
        ''
      )
    );
    expect(screen.queryByRole('dialog', { name: 'Put on a preset' })).not.toBeInTheDocument();
  }, 30000);

  it('stops what plays from the mini bar', async () => {
    api.getNowPlaying.mockResolvedValue(PLAYING);
    render(<App />);
    expect(
      await screen.findByRole('button', { name: /^Open player: Radio Foo(?:, |$)/u })
    ).toBeVisible();
    await userEvent.click(await screen.findByRole('button', { name: /^Stop · /u }));
    await waitFor(() => expect(api.stopPlayback).toHaveBeenCalled());
  }, 30000);

  it('powers the speaker and switches its source from the speakers sheet', async () => {
    api.getNowPlaying.mockResolvedValue(PLAYING);
    render(<App />);
    await userEvent.click(await screen.findByRole('button', { name: /^Speaker: /u }));
    const sheet = await screen.findByRole('dialog', { name: 'Speakers' });
    // Both sit behind the ··· on the speaker's own row.
    await userEvent.click(await within(sheet).findByRole('button', { name: /^More for /u }));
    await userEvent.click(await screen.findByRole('button', { name: /^Source/u }));
    await userEvent.click(await screen.findByRole('radio', { name: 'AUX' }));
    await waitFor(() => expect(api.selectUserSource).toHaveBeenCalledWith('AUX', ''));
    await userEvent.click(within(sheet).getByRole('button', { name: /^More for /u }));
    await userEvent.click(await screen.findByRole('button', { name: /^Turn off/u }));
    await waitFor(() => expect(api.setPower).toHaveBeenCalledWith(false, ''));
  }, 30000);

  it('reaches the settings through the menu', async () => {
    render(<App />);
    await openSettings();
    expect(screen.getByRole('region', { name: 'Settings' })).toBeInTheDocument();
  }, 30000);

  it('the menu marks Settings, not Just for You, while the settings are open', async () => {
    render(<App />);
    await openSettings();
    await userEvent.click(await screen.findByRole('button', { name: 'Menu' }));
    const menu = await screen.findByRole('dialog', { name: 'Menu' });
    expect(within(menu).getByRole('button', { name: 'Settings' })).toHaveAttribute(
      'aria-current',
      'page'
    );
    expect(within(menu).getByRole('button', { name: 'Just for You' })).not.toHaveAttribute(
      'aria-current'
    );
  }, 30000);

  it('the volume icon on the speaker bar opens the volume panel, not the speakers', async () => {
    render(<App />);
    await userEvent.click(await screen.findByRole('button', { name: /^Volume /u }));
    const panel = await screen.findByRole('dialog', { name: /^Volume /u });
    expect(within(panel).getAllByRole('slider')).not.toHaveLength(0);
    expect(screen.queryByRole('button', { name: /^Power/u })).toBeNull();
  });
});
