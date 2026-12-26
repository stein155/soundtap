// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { afterEach, describe, expect, it, vi } from 'vitest';
import { act, fireEvent } from '@testing-library/react';
import { renderWithI18n } from '../../../../test/render';
import { room } from '../../../../hooks/testFixtures';
import { openUpdateScreen, runOf, setRun } from '../../../../hooks/updates';
import { UpdateNotice, UpdateScreen } from './UpdateScreen';

// The app's reload (reload.native.ts): its UI is its own, and reload() mounts every screen
// afresh, while the update the page follows stays where it was.
const reload = vi.hoisted(() => vi.fn());
vi.mock('../../../../ui/reload', () => ({ reload, updateBringsUi: () => false }));

const rooms = [room({ id: 'kitchen', name: 'Kitchen', model: 'SoundTouch 10' })];

afterEach(() => {
  vi.useRealTimers();
  reload.mockClear();
});

describe('UpdateScreen in the app', () => {
  // Mounting the app afresh finds the same finished update on show, which would start it
  // again a moment later, and again: the app only says Done.
  it('does not start the app again once the update is done', () => {
    vi.useFakeTimers();
    const { getByRole, queryByRole } = renderWithI18n(<UpdateScreen rooms={rooms} />);
    act(() => setRun('kitchen', { phase: 'busy', stage: 'download', progress: 42, text: '' }));
    act(() => openUpdateScreen('kitchen'));
    act(() => setRun('kitchen', { phase: 'updated', stage: 'check', text: 'Updated to 0.2.0' }));
    act(() => {
      vi.advanceTimersByTime(10_000);
    });
    expect(reload).not.toHaveBeenCalled();
    fireEvent.click(getByRole('button', { name: 'Done' }));
    expect(queryByRole('alertdialog')).toBeNull();
  });

  // Done ends it: the app loads nothing anew, so a notice of the finished update would stay
  // over the dock until the app is closed.
  it('drops the notice of a finished update once Done is tapped', () => {
    const { getByRole, queryByRole } = renderWithI18n(
      <>
        <UpdateScreen rooms={rooms} />
        <UpdateNotice rooms={rooms} />
      </>
    );
    act(() => setRun('kitchen', { phase: 'busy', stage: 'download', progress: 42, text: '' }));
    act(() => openUpdateScreen('kitchen'));
    act(() => setRun('kitchen', { phase: 'updated', stage: 'check', text: 'Updated to 0.2.0' }));
    fireEvent.click(getByRole('button', { name: 'Done' }));
    expect(queryByRole('button', { name: /^Update · Kitchen/u })).toBeNull();
  });

  // An update that finishes while its screen is closed is over too: nothing about it stays
  // over the dock or brings the screen back.
  it('forgets an update that finishes while its screen is closed', () => {
    const { container } = renderWithI18n(
      <>
        <UpdateScreen rooms={rooms} />
        <UpdateNotice rooms={rooms} />
      </>
    );
    act(() => setRun('kitchen', { phase: 'busy', stage: 'download', progress: 42, text: '' }));
    act(() => setRun('kitchen', { phase: 'updated', stage: 'check', text: 'Updated to 0.2.0' }));
    expect(container.textContent).toBe('');
    expect(runOf('kitchen').phase).toBe('idle');
  });
});
