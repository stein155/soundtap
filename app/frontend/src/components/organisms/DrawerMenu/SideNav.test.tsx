// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { describe, expect, it, vi } from 'vitest';
import { loadLanguage } from '../../../lib/i18n';
import { fireEvent, renderWithI18n } from '../../../test/render';
import { SideNav } from './SideNav';

const targets = () => ({
  onRecent: vi.fn(),
  onSpotify: vi.fn(),
  onTuneIn: vi.fn(),
  onPodcasts: vi.fn(),
  onMediaServers: vi.fn(),
  onAddSpeaker: vi.fn(),
  onSettings: vi.fn(),
});

describe('SideNav', () => {
  // The sidebar's rows go at once: there is no drawer to leave first.
  it('goes straight to a row picked in the sidebar', () => {
    const on = targets();
    const view = renderWithI18n(<SideNav mode="sidebar" at="spotify" {...on} />);
    expect(view.getByRole('navigation', { name: 'Menu' })).toBeTruthy();
    fireEvent.click(view.getByText('Add speaker'));
    expect(on.onAddSpeaker).toHaveBeenCalledTimes(1);
    expect(view.getByText('Spotify').closest('[aria-current]')).toBeTruthy();
  });

  // The rail's icons carry their names as labels; the tooltip shows only under the pointer.
  it('names each icon in the rail and shows the name on hover', () => {
    const on = targets();
    const view = renderWithI18n(<SideNav mode="rail" {...on} />);
    const add = view.getByRole('button', { name: 'Add speaker' });
    expect(view.queryByText('Add speaker')).toBeNull();
    fireEvent.pointerEnter(add);
    expect(view.getByText('Add speaker')).toBeTruthy();
    fireEvent.click(view.getByRole('button', { name: 'Settings' }));
    expect(on.onSettings).toHaveBeenCalledTimes(1);
  });

  it('names the podcasts in the page’s language', async () => {
    await loadLanguage('ru');
    const on = targets();
    const view = renderWithI18n(<SideNav mode="sidebar" {...on} />, { lang: 'ru' });
    fireEvent.click(view.getByText('Подкасты'));
    expect(on.onPodcasts).toHaveBeenCalledTimes(1);
    expect(view.queryByText('Podcasts')).toBeNull();
  });
});
