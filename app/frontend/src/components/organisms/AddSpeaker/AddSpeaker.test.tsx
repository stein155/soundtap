// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { beforeEach, expect, it, vi } from 'vitest';
import userEvent from '@testing-library/user-event';
import { renderWithI18n } from '../../../test/render';
import { getJSON, sendWithin } from '../../../lib/api/http';
import type { Room } from '../../../hooks/useRooms';
import { AddSpeaker } from '.';

vi.mock('../../../lib/api/http', () => ({ getJSON: vi.fn(), sendWithin: vi.fn() }));

const self: Room = {
  id: 'A0F6FD000009',
  name: 'Living room',
  model: 'SoundTouch 10',
  ip: '192.0.2.9',
  online: true,
  self: true,
  now: null,
  volume: 20,
  sources: [],
  linkedTo: null,
};
const study = { name: 'Study', type: 'SoundTouch 10', ip: '192.0.2.2', deviceID: 'A0F6FD000001' };

beforeEach(() => {
  vi.mocked(getJSON).mockReset();
  vi.mocked(sendWithin).mockReset();
});

it('installs only after the owner agrees, and then goes to the speaker', async () => {
  const user = userEvent.setup();
  const onOpen = vi.fn();
  vi.mocked(getJSON)
    .mockResolvedValueOnce([study, { ...self, type: self.model, deviceID: self.id }])
    .mockResolvedValueOnce({ xml: `<clockTime utcTime="${Math.floor(Date.now() / 1000)}"/>` })
    .mockResolvedValueOnce({ xml: '<state>COMPLETED</state>' })
    .mockResolvedValueOnce({ done: true });
  const view = renderWithI18n(
    <AddSpeaker rooms={[self]} speakerName="Living room" onOpen={onOpen} />
  );
  expect(await view.findByText('Still with Bose software')).toBeVisible();
  // A speaker with SoundTap is in Speakers already, not to install.
  expect(view.getByText('This speaker')).toBeVisible();
  expect(view.getAllByText('Install')).toHaveLength(1);
  await user.click(view.getByText('Install'));
  expect(view.getByText(/Bose app no longer works/u)).toBeVisible();
  await user.click(view.getByText('Install SoundTap'));
  expect(sendWithin).not.toHaveBeenCalled();
  await user.click(view.getByRole('checkbox'));
  await user.click(view.getByText('Install SoundTap'));
  expect(await view.findByText('SoundTap is installed!')).toBeVisible();
  expect(sendWithin).toHaveBeenCalledWith(
    '/api/stock/A0F6FD000001',
    'POST',
    expect.objectContaining({ body: { confirm: true }, speaker: '' })
  );
  await user.click(view.getByText('Go to Study'));
  expect(onOpen).toHaveBeenCalledWith(expect.objectContaining({ deviceID: 'A0F6FD000001' }));
});

it('says when it finds nothing, and shows the way to setup mode', async () => {
  const user = userEvent.setup();
  vi.mocked(getJSON).mockResolvedValueOnce([]);
  const view = renderWithI18n(
    <AddSpeaker rooms={[self]} speakerName="Living room" onOpen={vi.fn()} />
  );
  expect(await view.findByText('No SoundTouch speakers found')).toBeVisible();
  expect(view.getByText(/same Wi-Fi network as Living room/u)).toBeVisible();
  await user.click(view.getByText('My speaker is not listed'));
  expect(view.getByText('Put the speaker in setup mode')).toBeVisible();
  expect(view.getByText('Hold Preset 2 and Volume − for 10 seconds.')).toBeVisible();
  await user.click(view.getByText('SoundTouch 300'));
  expect(view.getByText(/has no key for this/u)).toBeVisible();
});
