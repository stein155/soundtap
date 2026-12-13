// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { expect, it, vi } from 'vitest';
import userEvent from '@testing-library/user-event';
import { renderWithI18n } from '../../../test/render';
import { getJSON, sendWithin } from '../../../lib/api/http';
import AddSpeaker from './AddSpeaker';

vi.mock('../../../lib/api/http', () => ({ getJSON: vi.fn(), sendWithin: vi.fn() }));

it('only starts after confirmation and waits for SoundTap after Bose finishes', async () => {
  const user = userEvent.setup();
  vi.mocked(getJSON)
    .mockResolvedValueOnce([
      { name: 'Study', type: 'SoundTouch 10', ip: '192.0.2.2', deviceID: 'A0F6FD000001' },
    ])
    .mockResolvedValueOnce({ xml: `<clockTime utcTime="${Math.floor(Date.now() / 1000)}"/>` })
    .mockResolvedValueOnce({ xml: '<state>COMPLETED</state>' })
    .mockResolvedValueOnce({ done: true });
  const view = renderWithI18n(<AddSpeaker />);
  await user.click(view.getByText('Install another speaker'));
  await user.click(await view.findByText(/Study/u));
  expect(view.getByText(/replaces Bose/u)).toBeVisible();
  expect(sendWithin).not.toHaveBeenCalled();
  await user.click(view.getByText('Install SoundTap'));
  expect(await view.findByText('SoundTap is installed!')).toBeVisible();
  expect(sendWithin).toHaveBeenCalledWith(
    '/api/stock/A0F6FD000001',
    'POST',
    expect.objectContaining({ body: { confirm: true }, speaker: '' })
  );
  expect(getJSON).toHaveBeenLastCalledWith('/api/stock/A0F6FD000001?restart=true', '');
});
