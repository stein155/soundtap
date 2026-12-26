// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { beforeEach, describe, expect, it, vi } from 'vitest';
import userEvent from '@testing-library/user-event';
import { act, fireEvent, screen, waitFor } from '@testing-library/react';
import { renderWithI18n } from '../../../../test/render';
import { settingsFixture } from '../../../../test/settings';
import { preset, room } from '../../../../hooks/testFixtures';
import * as api from '../../../../lib/api';
import { SpeakerSettings } from '.';

vi.mock('../../../../lib/api');

beforeEach(() => {
  vi.mocked(api.getSettings).mockResolvedValue(settingsFixture({ name: 'Kitchen' }));
  vi.mocked(api.getPresets).mockResolvedValue([preset({ name: 'Jazz' })]);
  vi.mocked(api.getBluetooth).mockResolvedValue(null);
  vi.mocked(api.getVersion).mockResolvedValue(null);
  vi.mocked(api.getCrashReport).mockResolvedValue(null);
  vi.mocked(api.saveSettings).mockResolvedValue(undefined);
});

const show = () => {
  const only = room({ name: 'Kitchen' });
  return renderWithI18n(<SpeakerSettings room={only} rooms={[only]} onRenamed={vi.fn()} />);
};

describe('SpeakerSettings', () => {
  it('names the alarms that are on in their row, and opens them', async () => {
    vi.mocked(api.getSettings).mockResolvedValue(
      settingsFixture({
        name: 'Kitchen',
        alarms: [
          { id: 'a', enabled: true, time: '07:00', days: [1], slot: 1 },
          { id: 'b', enabled: false, time: '09:00', days: [], slot: 1 },
        ],
      })
    );
    show();
    await userEvent.click(await screen.findByRole('button', { name: /^Alarms.*7:00$/u }));
    expect(await screen.findByRole('switch', { name: 'Alarm 9:00' })).not.toBeChecked();
  });

  it('keeps the name the speaker has above the page until a new one is saved', async () => {
    show();
    const heading = await screen.findByRole('button', { name: /Kitchen/u });
    await userEvent.click(heading);
    await act(async () => {
      fireEvent.change(screen.getByRole('textbox'), { target: { value: 'Attic' } });
    });
    expect(screen.getAllByText('Kitchen').length).toBeGreaterThan(0);
    expect(screen.queryByText('Attic')).toBeNull();
  });

  it('sends a name cut to the 63 bytes the speaker takes, in whole characters', async () => {
    show();
    await userEvent.click(await screen.findByRole('button', { name: /Kitchen/u }));
    // Cyrillic letters take two bytes each: 40 of them fit the field's 63 characters, not
    // the speaker's 63 bytes.
    await act(async () => {
      fireEvent.change(screen.getByRole('textbox'), { target: { value: 'Ж'.repeat(40) } });
    });
    await userEvent.click(screen.getByRole('button', { name: 'Save' }));
    await waitFor(() => {
      expect(api.saveSettings).toHaveBeenCalledWith({ name: 'Ж'.repeat(31) }, 'kitchen');
    });
    expect(screen.getByRole('textbox')).toHaveValue('Ж'.repeat(31));
  });

  it('names a speaker that does not answer, and asks it again on Try again', async () => {
    vi.mocked(api.getSettings).mockRejectedValue(new Error('offline'));
    show();
    expect(await screen.findByRole('heading', { name: 'Kitchen' })).toBeInTheDocument();
    expect(screen.getByText('Not responding')).toBeInTheDocument();
    expect(screen.getByText('Check power and Wi-Fi')).toBeInTheDocument();
    await userEvent.click(screen.getByRole('button', { name: 'Try again' }));
    expect(screen.getByText('Not responding')).toBeInTheDocument();

    vi.mocked(api.getSettings).mockResolvedValue(settingsFixture({ name: 'Kitchen' }));
    await userEvent.click(screen.getByRole('button', { name: 'Try again' }));
    expect(await screen.findByRole('button', { name: /^Alarm/u })).toBeInTheDocument();
    expect(screen.queryByText('Not responding')).toBeNull();
  });

  it('switches the maximum volume on at 60 and off again, off by default', async () => {
    show();
    await userEvent.click(await screen.findByRole('button', { name: /^Maximum volume.*Off$/u }));
    const cap = screen.getByRole('switch', { name: 'Maximum volume' });
    expect(cap).not.toBeChecked();
    expect(screen.queryByRole('slider')).toBeNull();

    await userEvent.click(cap);
    expect(await screen.findByRole('slider', { name: 'Maximum volume' })).toBeInTheDocument();
    await waitFor(() => {
      expect(api.saveSettings).toHaveBeenLastCalledWith({ maxVolume: 60 }, expect.anything());
    });

    await userEvent.click(screen.getByRole('switch', { name: 'Maximum volume' }));
    expect(screen.queryByRole('slider')).toBeNull();
    await waitFor(() => {
      expect(api.saveSettings).toHaveBeenLastCalledWith({ maxVolume: 0 }, expect.anything());
    });
  });

  it('names a maximum volume that is on in its row', async () => {
    vi.mocked(api.getSettings).mockResolvedValue(
      settingsFixture({ name: 'Kitchen', maxVolume: 40 })
    );
    show();
    expect(
      await screen.findByRole('button', { name: /^Maximum volume.*40$/u })
    ).toBeInTheDocument();
  });

  it('offers no maximum volume on a speaker whose firmware has none', async () => {
    const { maxVolume: _, ...older } = settingsFixture({ name: 'Kitchen' });
    vi.mocked(api.getSettings).mockResolvedValue(older);
    show();
    expect(await screen.findByRole('button', { name: /^Alarm/u })).toBeInTheDocument();
    expect(screen.queryByRole('button', { name: /^Maximum volume/u })).toBeNull();
  });

  it('opens at the stereo pair page, also for half a pair with no other speaker left', async () => {
    vi.mocked(api.getChannel).mockResolvedValue('left');
    const only = room({ name: 'Kitchen' });
    renderWithI18n(
      <SpeakerSettings room={only} rooms={[only]} section="stereo" onRenamed={vi.fn()} />
    );
    expect(await screen.findByRole('button', { name: 'Unpair' })).toBeInTheDocument();
    expect(screen.getByText(/plays only left/u)).toBeInTheDocument();
  });
});
