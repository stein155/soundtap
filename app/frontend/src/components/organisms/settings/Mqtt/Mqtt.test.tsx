// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { describe, it, expect, vi, beforeEach } from 'vitest';
import { act, fireEvent } from '@testing-library/react';
import { renderWithI18n } from '../../../../test/render';
import { settingsFixture } from '../../../../test/settings';
import { room } from '../../../../hooks/testFixtures';
import * as api from '../../../../lib/api';
import { Mqtt } from '.';

vi.mock('../../../../lib/api', () => ({
  getSettings: vi.fn(),
  getMqttStatus: vi.fn(),
  saveSettings: vi.fn(),
}));

const rooms = [room({ id: 'a', name: 'Kitchen', self: true, online: true })];

// The speaker's link to the broker, as GET /api/mqtt/status reports it; a save sets what
// it becomes (`after`).
let link = { connected: false, lastError: '' };
let after = { connected: true, lastError: '' };

// Long enough for the set-up's first look at the link after a save (once a second).
const WAIT = { timeout: 3000 };

const saved = () => vi.mocked(api.saveSettings).mock.lastCall?.[0]['mqtt'];

beforeEach(() => {
  vi.clearAllMocks();
  link = { connected: false, lastError: '' };
  after = { connected: true, lastError: '' };
  vi.mocked(api.getSettings).mockResolvedValue(settingsFixture());
  vi.mocked(api.getMqttStatus).mockImplementation(async () => link);
  vi.mocked(api.saveSettings).mockImplementation(async () => {
    link = after;
    return undefined;
  });
});

// From the page that is off to the last step: the broker, then the login.
async function setUpTo3(q: ReturnType<typeof renderWithI18n>, skip = false) {
  fireEvent.click(await q.findByRole('button', { name: 'Set up' }));
  expect(q.getByText('Step 1 of 3')).toBeTruthy();
  expect(q.getByRole('button', { name: 'Next' })).toHaveProperty('disabled', true);
  fireEvent.change(q.getByLabelText('Host'), { target: { value: '192.168.1.10' } });
  fireEvent.click(q.getByRole('button', { name: 'Next' }));
  expect(q.getByText('Step 2 of 3')).toBeTruthy();
  fireEvent.change(q.getByLabelText('Username'), { target: { value: 'soundtap' } });
  // The save that starts lands before the caller looks; the link is read a second later.
  await act(async () => {
    fireEvent.click(q.getByRole('button', { name: skip ? 'Skip' : 'Next' }));
  });
}

describe('Mqtt', () => {
  it('is off with what it is for, and sets up in three steps until connected', async () => {
    const q = renderWithI18n(<Mqtt rooms={rooms} />);
    expect(await q.findByText('For home automation, such as Node-RED or openHAB.')).toBeTruthy();
    expect(q.getByText('Off')).toBeTruthy();
    await setUpTo3(q);
    expect(q.getByText('Step 3 of 3')).toBeTruthy();
    expect(q.getByText('Connecting to 192.168.1.10…')).toBeTruthy();
    expect(await q.findByText('Connected to your broker', {}, WAIT)).toBeTruthy();
    expect(q.getByText('192.168.1.10:1883')).toBeTruthy();
    expect(saved()).toMatchObject({ enabled: true, host: '192.168.1.10', username: 'soundtap' });
    fireEvent.click(q.getByRole('button', { name: 'Done' }));
    expect(await q.findByRole('button', { name: 'Turn off MQTT' })).toBeTruthy();
    expect(q.getByText('Broker')).toBeTruthy();
  });

  it('shows the speaker’s own reason when it cannot connect, and tries again', async () => {
    after = { connected: false, lastError: 'connection refused' };
    const q = renderWithI18n(<Mqtt rooms={rooms} />);
    await setUpTo3(q);
    expect(await q.findByText('connection refused', {}, WAIT)).toBeTruthy();
    expect(q.getByText('Not connected')).toBeTruthy();
    after = { connected: true, lastError: '' };
    link = { connected: false, lastError: 'connection refused' };
    fireEvent.click(q.getByRole('button', { name: 'Try again' }));
    expect(await q.findByText('Connected to your broker', {}, WAIT)).toBeTruthy();
    expect(api.saveSettings).toHaveBeenCalledTimes(2);
  });

  it('goes back to the login from a failed connection', async () => {
    after = { connected: false, lastError: 'not authorised' };
    const q = renderWithI18n(<Mqtt rooms={rooms} />);
    await setUpTo3(q);
    await q.findByText('not authorised', {}, WAIT);
    fireEvent.click(q.getByRole('button', { name: 'Back' }));
    expect(q.getByText('Step 2 of 3')).toBeTruthy();
  });

  it('skips the login without a username', async () => {
    const q = renderWithI18n(<Mqtt rooms={rooms} />);
    await setUpTo3(q, true);
    await q.findByText('Connected to your broker', {}, WAIT);
    expect(saved()).toMatchObject({ enabled: true, username: '' });
  });

  it('says so when no speaker took the settings', async () => {
    vi.mocked(api.saveSettings).mockRejectedValue(new Error('offline'));
    const q = renderWithI18n(<Mqtt rooms={rooms} />);
    await setUpTo3(q);
    expect(
      await q.findByText('The speakers didn’t take the settings. Try again.', {}, WAIT)
    ).toBeTruthy();
  });

  it('shows the broker and its link when on, and turns off', async () => {
    link = { connected: true, lastError: '' };
    vi.mocked(api.getSettings).mockResolvedValue(
      settingsFixture({ mqtt: { enabled: true, host: 'broker.local', username: 'st' } })
    );
    const q = renderWithI18n(<Mqtt rooms={rooms} />);
    expect(await q.findByText('broker.local:1883')).toBeTruthy();
    expect(await q.findByText('Connected', {}, WAIT)).toBeTruthy();
    expect(q.getByText('st')).toBeTruthy();
    fireEvent.click(q.getByRole('button', { name: 'Turn off MQTT' }));
    expect(await q.findByRole('button', { name: 'Set up' })).toBeTruthy();
    expect(saved()).toMatchObject({ enabled: false, host: 'broker.local' });
  });

  it('saves the discovery prefix on the advanced page', async () => {
    vi.mocked(api.getSettings).mockResolvedValue(
      settingsFixture({ mqtt: { enabled: true, host: 'broker.local' } })
    );
    const q = renderWithI18n(<Mqtt rooms={rooms} />);
    fireEvent.click(await q.findByRole('button', { name: /^Advanced/u }));
    const save = q.getByRole('button', { name: 'Save' });
    expect(save).toHaveProperty('disabled', true);
    fireEvent.change(q.getByLabelText('Discovery prefix'), { target: { value: 'hubs' } });
    fireEvent.click(q.getByRole('button', { name: 'Save' }));
    expect(await q.findByRole('button', { name: 'Turn off MQTT' })).toBeTruthy();
    expect(saved()).toMatchObject({ discoveryPrefix: 'hubs' });
  });

  it('never names Home Assistant', async () => {
    const q = renderWithI18n(<Mqtt rooms={rooms} />);
    await q.findByRole('button', { name: 'Set up' });
    expect(q.container.textContent).not.toMatch(/Home Assistant/u);
  });
});
