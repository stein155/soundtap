// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { describe, it, expect, vi } from 'vitest';
import { act, fireEvent, waitFor } from '@testing-library/react';
import { renderWithI18n } from '../../../../test/render';
import * as api from '../../../../lib/api';
import { PairedApps } from '.';

vi.mock('../../../../lib/api', () => ({
  getPairedClients: vi.fn(),
  unpairClient: vi.fn().mockResolvedValue(undefined),
}));

const bench = { id: '0a1b2c3d', name: 'bench pi', created: '', lastUsed: '' };

describe('PairedApps', () => {
  it('lists the paired clients and removes one by its id', async () => {
    vi.mocked(api.getPairedClients).mockResolvedValueOnce([bench]).mockResolvedValue([]);
    const { findByText, getByRole } = renderWithI18n(<PairedApps speaker="Kitchen" />);
    expect(await findByText('bench pi')).toBeTruthy();
    await act(async () => fireEvent.click(getByRole('button', { name: 'Remove' })));
    expect(api.unpairClient).toHaveBeenCalledWith('0a1b2c3d', 'Kitchen');
    expect(await findByText('No apps paired')).toBeTruthy();
  });

  it('shows nothing for a speaker without the list', async () => {
    vi.mocked(api.getPairedClients).mockRejectedValue(new Error('404'));
    const { container } = renderWithI18n(<PairedApps speaker="" />);
    await waitFor(() => expect(container.textContent).toBe(''));
  });

  it('holds the place of the list while the speaker has not answered', () => {
    vi.mocked(api.getPairedClients).mockReturnValue(new Promise(vi.fn()));
    const { getByRole, queryByText } = renderWithI18n(<PairedApps speaker="Kitchen" />);
    expect(getByRole('status')).toHaveTextContent('Loading');
    expect(queryByText('No apps paired')).toBeNull();
  });

  it('says why an app could not be removed', async () => {
    vi.mocked(api.getPairedClients).mockResolvedValue([bench]);
    vi.mocked(api.unpairClient).mockRejectedValueOnce(
      Object.assign(new Error('press a button'), { status: 403, code: 'not_confirmed' })
    );
    const { findByText, getByRole } = renderWithI18n(<PairedApps speaker="Kitchen" />);
    expect(await findByText('bench pi')).toBeTruthy();
    await act(async () => fireEvent.click(getByRole('button', { name: 'Remove' })));
    expect(
      await findByText('Couldn’t remove bench pi (nobody held a button on the speaker in time)')
    ).toBeTruthy();
  });
});
