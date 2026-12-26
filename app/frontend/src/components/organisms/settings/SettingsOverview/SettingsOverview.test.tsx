// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { describe, expect, it, vi } from 'vitest';
import { act, fireEvent, renderWithI18n } from '../../../../test/render';
import { settingsFixture } from '../../../../test/settings';
import { getReleases, getSettings, getVersion, saveSettings } from '../../../../lib/api';
import type { Room } from '../../../../hooks/useRooms';
import { Integration, SettingsOverview } from '.';
import { room as roomFixture, releaseRef, releases, version } from '../../../../hooks/testFixtures';

vi.mock('../../../../lib/api', async (actual) => ({
  ...(await actual<typeof import('../../../../lib/api')>()),
  getSettings: vi.fn(),
  getVersion: vi.fn(),
  getReleases: vi.fn(),
  saveSettings: vi.fn(),
}));

const room = (id: string, model: string, self = false, online = true): Room =>
  roomFixture({ id, name: id, model, ip: '192.0.2.1', online, self });

describe('SettingsOverview', () => {
  // The owner: the names of what is on do not belong on this page, as About shows none.
  it('shows the Integrations row with its title alone, no names of what is on', async () => {
    vi.mocked(getSettings).mockResolvedValue(
      settingsFixture({ integrations: { spotify: true, airplay: true } })
    );
    vi.mocked(getVersion).mockResolvedValue(null);
    const { getByRole, queryByText } = renderWithI18n(
      <SettingsOverview
        rooms={[room('Kitchen', 'SoundTouch 20', true)]}
        onSpeaker={vi.fn()}
        onIntegrations={vi.fn()}
      />
    );
    // Whatever the page reads on opening has arrived before it looks.
    await act(async () => {
      await new Promise((resolve) => {
        setTimeout(resolve, 0);
      });
    });
    expect(getByRole('button', { name: 'Integrations' })).toBeVisible();
    expect(queryByText(/Spotify|AirPlay|MQTT/u)).toBeNull();
  });

  it('lists every speaker alike, the one serving the page too, and marks one with an update waiting', async () => {
    vi.mocked(getSettings).mockResolvedValue(null);
    vi.mocked(getVersion).mockImplementation(async (speaker) =>
      version({ version: speaker === 'Living room' ? 'app-v1.1.0' : 'app-v1.0.0' })
    );
    vi.mocked(getReleases).mockImplementation(async (speaker) =>
      releases({
        current: speaker === 'Living room' ? '1.1.0' : '1.0.0',
        core: {
          current: speaker === 'Living room' ? '1.1.0' : '1.0.0',
          latest: speaker === 'Living room' ? null : releaseRef({ tag: 'os-v1.1.0' }),
        },
      })
    );
    const rooms = [
      room('Living room', 'SoundTouch 10', true),
      room('Bedroom', 'SoundTouch Wireless Link Adapter'),
      room('Kitchen', 'SoundTouch 20', false, false),
    ];
    const { findByRole, getByRole } = renderWithI18n(
      <SettingsOverview rooms={rooms} onSpeaker={vi.fn()} onIntegrations={vi.fn()} />
    );
    const living = getByRole('button', { name: /Living room.*SoundTouch 10/u });
    expect(living.textContent).not.toMatch(/this speaker/u);
    expect(getByRole('button', { name: /Kitchen.*Not responding/u })).toBeTruthy();
    expect(await findByRole('button', { name: /Bedroom.*Wireless Link.*Update/u })).toBeTruthy();
    expect(getByRole('button', { name: /Living room/u }).textContent).not.toMatch(/Update/u);
  });

  it('reads the versions on the About page once, not again for every new rooms array', async () => {
    vi.mocked(getSettings).mockResolvedValue(null);
    vi.mocked(getVersion).mockResolvedValue(version({ os: '0.2.0', app: '0.2.0' }));
    vi.mocked(getReleases).mockResolvedValue(null);
    const rooms = () => [
      room('Living room', 'SoundTouch 10', true),
      room('Bedroom', 'SoundTouch 20'),
    ];
    const ui = (list: Room[]) => (
      <SettingsOverview rooms={list} onSpeaker={vi.fn()} onIntegrations={vi.fn()} />
    );
    const { getByRole, findAllByText, rerender } = renderWithI18n(ui(rooms()));
    fireEvent.click(getByRole('button', { name: /About SoundTap/u }));
    expect(await findAllByText('SoundTap 0.2.0')).toHaveLength(2);
    const asked = vi.mocked(getVersion).mock.calls.length;
    // The page renders again with the same rooms in a new array, as it does on every push.
    rerender(ui(rooms()));
    rerender(ui(rooms()));
    expect(vi.mocked(getVersion).mock.calls.length).toBe(asked);
    expect(await findAllByText('SoundTap 0.2.0')).toHaveLength(2);
  });
});

describe('Integration', () => {
  // The switch going back by itself, without a word, looks like a dead switch.
  it('says so when no speaker took the change', async () => {
    vi.mocked(getSettings).mockResolvedValue(
      settingsFixture({ integrations: { spotify: true, airplay: true } })
    );
    vi.mocked(saveSettings).mockRejectedValue(new Error('offline'));
    const { findByRole } = renderWithI18n(
      <Integration rooms={[room('Kitchen', 'SoundTouch 20', true)]} which="airplay" />
    );
    fireEvent.click(await findByRole('switch', { name: 'AirPlay' }));
    expect(await findByRole('alert')).toHaveTextContent('Couldn’t save');
    expect(await findByRole('switch', { name: 'AirPlay' })).toBeChecked();
  });

  // Two phones on the Integrations pages: one switched AirPlay off while the other had the
  // Spotify page open. The Spotify switch must send only itself, or it turns AirPlay back on in
  // the whole household.
  it('sends only its own switch, not what the page read of the other', async () => {
    vi.mocked(getSettings).mockResolvedValue(
      settingsFixture({ integrations: { spotify: true, airplay: true } })
    );
    vi.mocked(saveSettings).mockReset();
    vi.mocked(saveSettings).mockResolvedValue(undefined);
    const { findByRole } = renderWithI18n(
      <Integration rooms={[room('Kitchen', 'SoundTouch 20', true)]} which="spotify" />
    );
    fireEvent.click(await findByRole('switch', { name: 'Spotify Connect' }));
    await act(async () => Promise.resolve());
    expect(saveSettings).toHaveBeenCalledWith({ integrations: { spotify: false } }, 'Kitchen');
    expect(await findByRole('switch', { name: 'Spotify Connect' })).not.toBeChecked();
  });
});
