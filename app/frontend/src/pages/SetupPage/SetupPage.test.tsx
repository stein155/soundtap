// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { describe, it, expect, vi } from 'vitest';
import { fireEvent } from '@testing-library/react';
import { renderWithI18n } from '../../test/render';
import { settingsFixture } from '../../test/settings';
import { getSettings, getWifiJoinFailed, saveSettings, scanWifi, setWifi } from '../../lib/api';
import { httpError } from '../../lib/api/http';
import { SetupPage } from '.';

vi.mock('../../lib/api');

describe('SetupPage', () => {
  // People open soundtap.local and nothing else (ADR 0043): the speaker's own .local name
  // is not for them, and the router lists the speaker under its name, not under that one.
  it('sends the person to soundtap.local and names the speaker as the router lists it', async () => {
    vi.mocked(getWifiJoinFailed).mockResolvedValue('');
    vi.mocked(getSettings).mockResolvedValue(
      settingsFixture({ name: 'SoundTouch 10', host: 'soundtap-st10-a1b2c3.local' })
    );
    vi.mocked(saveSettings).mockResolvedValue(undefined);
    vi.mocked(scanWifi).mockResolvedValue([{ ssid: 'Home', secure: false, signal: 'good' }]);
    vi.mocked(setWifi).mockResolvedValue(undefined);
    const { container, findByDisplayValue, findByRole, findByText } = renderWithI18n(<SetupPage />);
    fireEvent.change(await findByDisplayValue('SoundTouch 10'), { target: { value: 'Kitchen' } });
    fireEvent.click(await findByRole('button', { name: 'Next' }));
    fireEvent.click(await findByRole('button', { name: 'Connect' }));
    expect(await findByText(/open http:\/\/soundtap\.local\./u)).toBeTruthy();
    expect(await findByText(/look for Kitchen in your router/u)).toBeTruthy();
    expect(container.textContent).not.toContain('soundtap-st10');
  });

  // A SoundTouch 20 or 30 Series I or II's network card finds only 2.4 GHz networks: say so when it found none.
  it('says a speaker that finds only 2.4 GHz networks may not see one on 5 GHz', async () => {
    vi.mocked(getWifiJoinFailed).mockResolvedValue('not_found_24');
    vi.mocked(getSettings).mockResolvedValue(settingsFixture({ name: 'SoundTouch 20' }));
    vi.mocked(scanWifi).mockResolvedValue([]);
    const { findByRole, findByText } = renderWithI18n(<SetupPage />);
    fireEvent.click(await findByRole('button', { name: 'Next' }));
    expect(await findByText(/finds only 2\.4 GHz networks/u)).toBeTruthy();
  });

  // A name the speaker refuses says why, in the page's language, and the Wi-Fi still goes.
  it('says why the speaker refused the name', async () => {
    vi.mocked(getWifiJoinFailed).mockResolvedValue('');
    vi.mocked(getSettings).mockResolvedValue(settingsFixture({ name: 'SoundTouch 10' }));
    vi.mocked(saveSettings).mockRejectedValue(
      httpError(
        400,
        JSON.stringify({ error: 'invalid name', code: 'invalid_request', reason: 'name_empty' }),
        'PUT'
      )
    );
    vi.mocked(scanWifi).mockResolvedValue([{ ssid: 'Home', secure: false, signal: 'good' }]);
    vi.mocked(setWifi).mockResolvedValue(undefined);
    const { findByDisplayValue, findByRole, findByText } = renderWithI18n(<SetupPage />);
    fireEvent.change(await findByDisplayValue('SoundTouch 10'), { target: { value: '\u200b' } });
    fireEvent.click(await findByRole('button', { name: 'Next' }));
    fireEvent.click(await findByRole('button', { name: 'Connect' }));
    expect(
      await findByText(
        'The name couldn’t be saved here; you can change it later under Settings. (the name has no visible character)'
      )
    ).toBeTruthy();
  });
});
