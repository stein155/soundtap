// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { describe, expect, it, vi } from 'vitest';
import { act, fireEvent, waitFor } from '@testing-library/react';
import { renderWithI18n } from '../../../test/render';
import { multiroomClient, room } from '../../../hooks/testFixtures';
import * as multiroom from '../../../lib/api/multiroom';
import type { MultiroomClient } from '../../../lib/types';
import { Others } from './Others';

vi.mock('../../../lib/api/multiroom', () => ({
  getMultiroom: vi.fn(),
  setClientMember: vi.fn(async () => ({})),
  setClientVolume: vi.fn(async () => ({})),
  forgetClient: vi.fn(async () => undefined),
  setClientDelay: vi.fn(async () => ({})),
  findOutputs: vi.fn(async () => undefined),
  findBluetoothOutputs: vi.fn(async () => 'started' as const),
}));

// A leader with Bluetooth, which could search for a Bluetooth speaker to add.
const lead = room({ id: 'zolder', name: 'Zolder', sources: ['BLUETOOTH'] });
const phone = multiroomClient({ id: 'phone', kind: 'snapcast', name: 'Telefoon', member: true });
const output = (kind: MultiroomClient['kind'], name: string) =>
  multiroomClient({ id: `${kind}-1`, kind, name, connected: true, member: true, state: 'playing' });

// In 1.0 the page shows no AirPlay, Cast or Bluetooth outputs: only the API sets them.
describe('Others in 1.0', () => {
  it('shows Snapcast devices only, with no output search and no Bluetooth search', async () => {
    vi.mocked(multiroom.getMultiroom).mockResolvedValue([
      phone,
      output('airplay', 'Keukenradio'),
      output('cast', 'Badkamer'),
      output('bluetooth', 'Koptelefoon'),
    ]);
    const view = renderWithI18n(<Others lead={lead} />);
    fireEvent.click(await view.findByRole('button', { name: /Other devices/u }));
    expect(view.getByRole('switch', { name: /Telefoon/u })).toBeChecked();
    expect(view.getAllByRole('switch')).toHaveLength(1);
    expect(view.queryByRole('button', { name: /Bluetooth/u })).toBeNull();
    expect(multiroom.findOutputs).not.toHaveBeenCalled();
  });

  it('shows nothing when only outputs play along', async () => {
    vi.mocked(multiroom.getMultiroom).mockResolvedValue([output('airplay', 'Keukenradio')]);
    const view = renderWithI18n(<Others lead={lead} />);
    await waitFor(() => expect(multiroom.getMultiroom).toHaveBeenCalledWith('zolder'));
    // Let the list come in before looking.
    await act(async () => Promise.resolve());
    expect(view.container.textContent).toBe('');
  });
});
