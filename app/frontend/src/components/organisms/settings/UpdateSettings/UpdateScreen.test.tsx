// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { afterEach, describe, expect, it, vi } from 'vitest';
import { act, fireEvent } from '@testing-library/react';
import { renderWithI18n } from '../../../../test/render';
import { room } from '../../../../hooks/testFixtures';
import { openUpdateScreen, runOf, setRun } from '../../../../hooks/updates';
import type { VersionInfo } from '../../../../lib/types';
import { UpdateNotice, UpdateScreen } from './UpdateScreen';
import { UpdateSettings } from '.';

const reload = vi.hoisted(() => vi.fn());
vi.mock('../../../../ui/reload', () => ({ reload, updateBringsUi: () => true }));
afterEach(() => reload.mockClear());

vi.mock('../../../../lib/api', () => ({
  getReleases: vi.fn().mockResolvedValue(null),
  getVersion: vi.fn().mockResolvedValue(null),
}));

const rooms = [
  room({ id: 'kitchen', name: 'Kitchen', model: 'SoundTouch 10' }),
  room({ id: 'office', name: 'Office', model: 'SoundTouch 20' }),
];
const title = { name: 'The speaker is updating itself' };

// The app's layer: the screen over every page, the notice on the dock.
const app = (onOther = vi.fn()) =>
  renderWithI18n(
    <>
      <UpdateScreen rooms={rooms} onOther={onOther} />
      <UpdateNotice rooms={rooms} />
    </>
  );

const downloading = (speaker: string, progress: number | null = 42) =>
  act(() => setRun(speaker, { phase: 'busy', stage: 'download', progress, text: '' }));

describe('UpdateScreen', () => {
  it('shows nothing while no speaker updates', () => {
    const { container } = app();
    expect(container.textContent).toBe('');
  });

  it('follows the speaker it is open for, with its name and how far it is', () => {
    const { getByRole, getByText } = app();
    downloading('kitchen');
    act(() => openUpdateScreen('kitchen'));
    expect(getByRole('alertdialog', title)).toBeTruthy();
    expect(getByRole('heading', { name: 'Updating Kitchen' })).toBeTruthy();
    expect(getByRole('progressbar').getAttribute('aria-valuenow')).toBe('42');
    expect(getByText('42%')).toBeTruthy();
  });

  // Leaving the screen leaves the update running: the notice says how far it is, and
  // brings the screen back.
  it('can be closed while the update goes on, and comes back from the notice', () => {
    const { getByRole, queryByRole } = app();
    downloading('kitchen');
    act(() => openUpdateScreen('kitchen'));
    expect(queryByRole('button', { name: /^Update · Kitchen/u })).toBeNull();
    fireEvent.click(getByRole('button', { name: 'Close' }));
    expect(queryByRole('alertdialog')).toBeNull();
    downloading('kitchen', 57);
    const notice = getByRole('button', { name: 'Update · Kitchen · 57% done' });
    fireEvent.click(notice);
    expect(getByRole('alertdialog', title)).toBeTruthy();
  });

  it('goes on to the speakers, closing the screen', () => {
    const onOther = vi.fn();
    const { getByRole, queryByRole } = app(onOther);
    downloading('kitchen');
    act(() => openUpdateScreen('kitchen'));
    fireEvent.click(getByRole('button', { name: 'Choose another speaker' }));
    expect(onOther).toHaveBeenCalledOnce();
    expect(queryByRole('alertdialog')).toBeNull();
    expect(getByRole('button', { name: /^Update · Kitchen/u })).toBeTruthy();
  });

  // No notice says that an update has finished: the notice goes once the update is done.
  it('takes the notice off the dock once the update is done', () => {
    const { container } = app();
    downloading('office');
    act(() => setRun('office', { phase: 'updated', stage: 'check', text: 'Updated to 0.2.0' }));
    expect(container.textContent).toBe('');
  });

  // Two speakers updated from one page: the one still under way is the one to follow, and
  // loading the page anew for the first would lose the second.
  it('follows a speaker still updating before one that is done, and waits for it', () => {
    vi.useFakeTimers();
    try {
      const { getByRole } = app();
      downloading('office', 30);
      act(() => setRun('kitchen', { phase: 'updated', stage: 'check', text: 'Updated to 0.2.0' }));
      expect(getByRole('button', { name: 'Update · Office · 30% done' })).toBeTruthy();
      act(() => openUpdateScreen('kitchen'));
      act(() => {
        vi.advanceTimersByTime(10_000);
      });
      expect(reload).not.toHaveBeenCalled();
      act(() => setRun('office', { phase: 'updated', stage: 'check', text: 'Updated to 0.2.0' }));
      act(() => {
        vi.advanceTimersByTime(10_000);
      });
      expect(reload).toHaveBeenCalledOnce();
    } finally {
      vi.useRealTimers();
    }
  });

  it('leaves no notice of a finished update once its screen is closed', () => {
    const { getByRole, container } = app();
    act(() => setRun('kitchen', { phase: 'updated', stage: 'check', text: 'Updated to 0.2.0' }));
    act(() => openUpdateScreen('kitchen'));
    fireEvent.click(getByRole('button', { name: 'Close' }));
    expect(container.textContent).toBe('');
    // Kept on the web: the speaker's Updates page shows its screen once more and loads the
    // new UI.
    expect(runOf('kitchen').phase).toBe('updated');
  });

  it('forgets a failed update: no screen, no notice', () => {
    const { container } = app();
    downloading('kitchen');
    act(() => openUpdateScreen('kitchen'));
    act(() => setRun('kitchen', { phase: 'error', text: 'Update failed.' }));
    expect(container.textContent).toBe('');
  });
});

const firmware: VersionInfo = {
  version: '0.1.0',
  os: '0.1.0',
  app: '0.1.0',
  commit: '',
  updatable: true,
  updateMode: 'firmware',
  api: 1,
  capabilities: [],
};

// The release lists the Updates page asks for have answered.
const settled = async () =>
  act(async () => {
    await Promise.resolve();
  });

describe('UpdateSettings and the update screen', () => {
  // The speaker's Updates page is a way back to the screen of the update it runs.
  it('opens the screen again when the speaker’s Updates page is opened mid-update', async () => {
    downloading('kitchen');
    const { getByRole } = renderWithI18n(
      <>
        <UpdateScreen rooms={rooms} />
        <UpdateSettings speaker="kitchen" version={firmware} />
      </>
    );
    await settled();
    expect(getByRole('alertdialog', title)).toBeTruthy();
  });

  it('leaves the screen shut on the Updates page of a speaker that does not update', async () => {
    downloading('kitchen');
    const { queryByRole } = renderWithI18n(
      <>
        <UpdateScreen rooms={rooms} />
        <UpdateSettings speaker="office" version={firmware} />
      </>
    );
    await settled();
    expect(queryByRole('alertdialog')).toBeNull();
  });
});
