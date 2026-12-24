// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { describe, it, expect, vi, beforeEach } from 'vitest';
import { act, fireEvent } from '@testing-library/react';
import { renderWithI18n } from '../../../../test/render';
import * as api from '../../../../lib/api';
import type { UPnPItem } from '../../../../lib/types';
import { MediaServers } from '.';

vi.mock('../../../../lib/api', () => ({
  getUPnPServers: vi.fn().mockResolvedValue([{ usn: 'u', friendlyName: 'NAS' }]),
  searchUPnPServers: vi.fn().mockResolvedValue([{ usn: 'v', friendlyName: 'New NAS' }]),
  browseUPnP: vi.fn(),
  isUPnPContainer: (item: UPnPItem) => !item.url,
  playUPnP: vi.fn().mockResolvedValue(undefined),
}));

const folder = (id: string, title: string): UPnPItem => ({ id, title, class: '' });
const track = (id: string, title: string): UPnPItem => ({
  id,
  title,
  class: '',
  url: `http://nas/${id}`,
});

describe('MediaServers', () => {
  beforeEach(() => vi.clearAllMocks());

  it('names the top-level folders under each server, read once', async () => {
    vi.mocked(api.browseUPnP).mockImplementation(async (usn) =>
      usn === 'u'
        ? [folder('m', 'Music'), folder('a', 'Audiobooks'), track('t', 'Loose track')]
        : [folder('p', 'Podcasts')]
    );
    const { findByText, getByRole } = renderWithI18n(
      <MediaServers speaker="Kitchen" speakerName="Kitchen" />
    );
    expect(await findByText('Music, Audiobooks')).toBeTruthy();
    expect(api.browseUPnP).toHaveBeenCalledTimes(1);
    expect(api.browseUPnP).toHaveBeenCalledWith('u', '0', 'Kitchen');
    fireEvent.click(getByRole('button', { name: 'Search again' }));
    await findByText('New NAS');
    // Wait for New NAS's line, not only for its read: the answer sets state, and when it
    // landed after the test's last await it was an update outside act.
    expect(await findByText('Podcasts')).toBeTruthy();
    expect(api.browseUPnP).toHaveBeenCalledTimes(2);
    expect(api.browseUPnP).toHaveBeenLastCalledWith('v', '0', 'Kitchen');
  });

  it('shows no line under a server while its root is read or when that fails', async () => {
    vi.mocked(api.browseUPnP).mockResolvedValue(null);
    const { findByText } = renderWithI18n(<MediaServers speaker="" speakerName="Kitchen" />);
    const row = (await findByText('NAS')).closest('button');
    await vi.waitFor(() => expect(api.browseUPnP).toHaveBeenCalledTimes(1));
    expect(row?.textContent).toBe('NAS');
  });

  it('opens a server on a page of its own and goes deeper and back up', async () => {
    vi.mocked(api.browseUPnP).mockImplementation(async (_usn, id) =>
      id === '0' ? [folder('m', 'Music'), folder('a', 'Audiobooks')] : [track('t', 'So What')]
    );
    const { findByText, findByRole, queryByText } = renderWithI18n(
      <MediaServers speaker="" speakerName="Kitchen" />
    );
    fireEvent.click(await findByText('NAS'));
    fireEvent.click(await findByText('Music'));
    expect(await findByText('So What')).toBeTruthy();
    expect(api.browseUPnP).toHaveBeenLastCalledWith('u', 'm', '');
    fireEvent.click(await findByRole('button', { name: 'Back' }));
    expect(await findByText('Music')).toBeTruthy();
    expect(queryByText('So What')).toBeNull();
  });

  it('plays a track without a toast to say so', async () => {
    vi.mocked(api.browseUPnP).mockResolvedValue([track('t', 'So What')]);
    const { findByText, queryByText } = renderWithI18n(
      <MediaServers speaker="" speakerName="Kitchen" />
    );
    fireEvent.click(await findByText('NAS'));
    const row = await findByText('So What');
    // The play's answer lands before the test looks.
    await act(async () => {
      fireEvent.click(row);
    });
    expect(api.playUPnP).toHaveBeenCalledTimes(1);
    expect(queryByText(/Playing/u)).toBeNull();
  });

  it('searches on "search again" instead of rereading the list', async () => {
    // Its own answer, not one an earlier test left: one with folders would set state late.
    vi.mocked(api.browseUPnP).mockResolvedValue(null);
    const { findByText, getByRole } = renderWithI18n(
      <MediaServers speaker="" speakerName="Kitchen" />
    );
    await findByText('NAS');
    fireEvent.click(getByRole('button', { name: 'Search again' }));
    expect(await findByText('New NAS')).toBeTruthy();
    expect(api.searchUPnPServers).toHaveBeenCalledTimes(1);
  });

  it('says the speaker did not answer, not that no server was found, and asks again', async () => {
    vi.mocked(api.getUPnPServers).mockResolvedValueOnce(null);
    vi.mocked(api.searchUPnPServers).mockResolvedValueOnce([]);
    const { findByText, getByRole, queryByText } = renderWithI18n(
      <MediaServers speaker="Kitchen" speakerName="Kitchen" />
    );
    expect(await findByText('Kitchen isn’t reachable. Try again.')).toBeTruthy();
    expect(queryByText('No media servers found')).toBeNull();
    fireEvent.click(getByRole('button', { name: 'Search again' }));
    expect(await findByText('No media servers found')).toBeTruthy();
    expect(api.searchUPnPServers).toHaveBeenCalledWith('Kitchen');
  });

  it('says it is searching, with no search again until it is done', async () => {
    let answer: (servers: []) => void = vi.fn();
    vi.mocked(api.getUPnPServers).mockReturnValueOnce(
      new Promise((r) => {
        answer = r;
      })
    );
    const { getByRole, queryByRole, findByText } = renderWithI18n(
      <MediaServers speaker="" speakerName="Kitchen" />
    );
    expect(getByRole('heading', { name: 'Searching for media servers…' })).toBeTruthy();
    expect(getByRole('status').textContent).toBe('Loading…');
    expect(queryByRole('button', { name: 'Search again' })).toBeNull();
    await act(async () => answer([]));
    expect(await findByText('No media servers found')).toBeTruthy();
    expect(
      await findByText(
        'Turn on the media server on your NAS or computer, on the same Wi-Fi network.'
      )
    ).toBeTruthy();
    expect(getByRole('button', { name: 'Search again' })).toBeTruthy();
  });
});
