// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { afterEach, describe, it, expect, vi } from 'vitest';
import { fireEvent, waitFor } from '@testing-library/react';
import { renderWithI18n } from '../../../../test/render';
import * as api from '../../../../lib/api';
import { Checks } from '.';

vi.mock('../../../../lib/api', () => ({
  getChecks: vi.fn(),
  reboot: vi.fn(),
}));

function show(onOpen = vi.fn(), onSupport = vi.fn()) {
  return renderWithI18n(<Checks speaker="kitchen" onOpen={onOpen} onSupport={onSupport} />);
}

describe('Checks', () => {
  afterEach(() => {
    vi.resetAllMocks();
  });

  it('says so when nothing is wrong, and lists no passing check', async () => {
    vi.mocked(api.getChecks).mockResolvedValue([
      { id: 'wifi', status: 'ok' },
      { id: 'clock', status: 'ok' },
    ]);
    const { findByText, queryByRole } = show();
    expect(await findByText('Nothing wrong found.')).toBeTruthy();
    expect(api.getChecks).toHaveBeenCalledWith('kitchen');
    expect(queryByRole('group')).toBeNull();
  });

  it('says what is wrong and what to do, in plain words', async () => {
    vi.mocked(api.getChecks).mockResolvedValue([
      { id: 'amp', status: 'fail', action: 'restart' },
      { id: 'battery-low', status: 'warn' },
      { id: 'wifi', status: 'ok' },
    ]);
    const { findAllByRole } = show();
    const groups = await findAllByRole('group');
    expect(groups).toHaveLength(2);
    expect(groups[0]?.textContent).toContain(
      'The amplifier switched itself off, so there is no sound. Restart the speaker.'
    );
    expect(groups[1]?.textContent).toBe('The battery is low. Plug in the charger.');
    // Its name says whether it is a fault or a warning, as its icon and colour do.
    expect(groups.map((g) => g.getAttribute('aria-label'))).toEqual([
      'Problem: The amplifier switched itself off, so there is no sound.',
      'Warning: The battery is low.',
    ]);
  });

  // An alarm due while the clock is not set is skipped, not rung late (web/alarm.go), as the
  // Alarms page says too.
  it('says that alarms do not ring without the time, not that they wait for it', async () => {
    vi.mocked(api.getChecks).mockResolvedValue([{ id: 'clock', status: 'warn', action: 'wifi' }]);
    const { findByRole } = show();
    const text = (await findByRole('group')).textContent;
    expect(text).toContain('Alarms will not ring until it has');
    expect(text).not.toContain('wait');
  });

  // A fail was told from a warning by its red alone, which not everyone sees.
  it('draws a fail in another shape than a warning, not only in red', async () => {
    vi.mocked(api.getChecks).mockResolvedValue([
      { id: 'amp', status: 'fail', action: 'restart' },
      { id: 'battery-low', status: 'warn' },
    ]);
    const { findAllByRole } = show();
    const [fail, warn] = (await findAllByRole('group')).map((g) => g.querySelector('svg'));
    expect(fail?.innerHTML).toBeTruthy();
    expect(warn?.innerHTML).toBeTruthy();
    expect(fail?.innerHTML).not.toBe(warn?.innerHTML);
  });

  it('opens the page a check points to', async () => {
    vi.mocked(api.getChecks).mockResolvedValue([
      { id: 'wifi', status: 'warn', action: 'wifi' },
      { id: 'update', status: 'warn', action: 'update' },
    ]);
    const onOpen = vi.fn();
    const { findByRole, getByRole } = show(onOpen);
    fireEvent.click(await findByRole('button', { name: 'Open Wi-Fi' }));
    fireEvent.click(getByRole('button', { name: 'Open updates' }));
    expect(onOpen.mock.calls).toEqual([['wifi'], ['updates']]);
  });

  it('downloads the support bundle from a check', async () => {
    vi.mocked(api.getChecks).mockResolvedValue([
      { id: 'storage', status: 'fail', action: 'support' },
    ]);
    const onSupport = vi.fn();
    const { findByRole } = show(vi.fn(), onSupport);
    fireEvent.click(await findByRole('button', { name: 'Download support bundle' }));
    expect(onSupport).toHaveBeenCalledOnce();
  });

  // Nothing restarts until the button is pressed, and then the speaker asks for its own press.
  it('restarts the speaker only on a press, and says why when it did not', async () => {
    vi.mocked(api.getChecks).mockResolvedValue([
      { id: 'spotify', status: 'fail', action: 'restart' },
    ]);
    vi.mocked(api.reboot).mockRejectedValue(
      Object.assign(new Error('press a button'), { status: 403, code: 'not_confirmed' })
    );
    const { findByRole } = show();
    const button = await findByRole('button', { name: 'Restart speaker' });
    expect(api.reboot).not.toHaveBeenCalled();
    fireEvent.click(button);
    await waitFor(() => expect(api.reboot).toHaveBeenCalledWith('kitchen'));
    expect((await findByRole('alert')).textContent).toContain('The speaker did not restart.');
  });

  // A newer speaker can send a check this app cannot word yet.
  it('leaves out a check or a button it does not know', async () => {
    vi.mocked(api.getChecks).mockResolvedValue([
      // eslint-disable-next-line @typescript-eslint/no-unsafe-type-assertion -- an id from a newer speaker
      { id: 'later' as 'wifi', status: 'fail' },
      // eslint-disable-next-line @typescript-eslint/no-unsafe-type-assertion -- and an action
      { id: 'fault', status: 'warn', action: 'later' as 'restart' },
    ]);
    const { findAllByRole } = show();
    const groups = await findAllByRole('group');
    expect(groups.map((g) => g.getAttribute('aria-label'))).toEqual([
      'Warning: SoundTap found a fault in itself.',
    ]);
    expect(groups[0]?.querySelector('button')).toBeNull();
  });

  // An app older than the speaker must not say nothing is wrong when the speaker says otherwise.
  it('never says nothing is wrong when only a check it does not know fails', async () => {
    vi.mocked(api.getChecks).mockResolvedValue([
      // eslint-disable-next-line @typescript-eslint/no-unsafe-type-assertion -- an id from a newer speaker
      { id: 'later' as 'wifi', status: 'fail', action: 'restart' },
      { id: 'wifi', status: 'ok' },
    ]);
    const { findAllByRole, queryByText, getByRole } = show();
    const groups = await findAllByRole('group');
    expect(queryByText('Nothing wrong found.')).toBeNull();
    expect(groups.map((g) => g.textContent)).toEqual([
      'SoundTap found a fault in itself. Send the support bundle with a bug report.Download support bundle',
    ]);
    expect(getByRole('button', { name: 'Download support bundle' })).toBeTruthy();
  });

  it('says so when the speaker did not answer', async () => {
    vi.mocked(api.getChecks).mockResolvedValue(null);
    const { findByText } = show();
    expect(await findByText('The speaker could not be checked.')).toBeTruthy();
  });
});
