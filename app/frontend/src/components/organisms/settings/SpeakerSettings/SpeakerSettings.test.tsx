// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { beforeEach, describe, expect, it, vi } from 'vitest';
import userEvent from '@testing-library/user-event';
import { act, fireEvent, screen } from '@testing-library/react';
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
  // The row said an alarm was set that would never go off.
  it('keeps the alarm the speaker has in its row until a new one is saved', async () => {
    show();
    await userEvent.click(await screen.findByRole('button', { name: /^Alarm.*Off/u }));
    await userEvent.click(screen.getByRole('switch', { name: /^Alarm on/u }));
    expect(screen.getByRole('button', { name: 'Save' })).toBeEnabled();
    expect(screen.getByText('Off')).toBeInTheDocument();
    expect(screen.queryByText('07:00 · Jazz')).toBeNull();
    await userEvent.click(screen.getByRole('button', { name: 'Save' }));
    expect(await screen.findByText('07:00 · Jazz')).toBeInTheDocument();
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
});
