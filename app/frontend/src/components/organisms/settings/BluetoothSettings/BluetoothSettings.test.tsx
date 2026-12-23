// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { describe, it, expect, vi } from 'vitest';
import { act, fireEvent, within } from '@testing-library/react';
import { renderWithI18n } from '../../../../test/render';
import * as api from '../../../../lib/api';
import type { BluetoothStatus } from '../../../../lib/api/settings';
import { BluetoothSettings } from '.';

vi.mock('../../../../lib/api', () => ({
  getBluetooth: vi.fn(),
  forgetBluetoothDevice: vi.fn().mockResolvedValue(undefined),
  pairBluetooth: vi.fn().mockResolvedValue(undefined),
}));

// What the speaker answers: no name and not findable unless a test says so.
const status = (over: Partial<BluetoothStatus> = {}): BluetoothStatus => ({
  adapter: true,
  alias: '',
  powered: true,
  discoverable: false,
  devices: [],
  ...over,
});

const phoneDevice = { address: '60:F4:45:11:22:33', name: 'Phone', connected: true };
const two = status({
  alias: 'Kitchen',
  devices: [phoneDevice, { address: 'AA:BB:CC:DD:EE:FF', name: 'Tablet', connected: false }],
});

// Opens the paired devices and asks to forget one: its "…", then Forget in the sheet.
async function forgetVia(
  q: Pick<ReturnType<typeof renderWithI18n>, 'getByRole' | 'findByRole'>,
  name: string
) {
  fireEvent.click(q.getByRole('button', { name: /^Paired devices/u }));
  fireEvent.click(q.getByRole('button', { name: `More for ${name}` }));
  const sheet = await q.findByRole('dialog', { name: `Forget ${name}?` });
  await act(async () => fireEvent.click(within(sheet).getByRole('button', { name: 'Forget' })));
}

describe('BluetoothSettings', () => {
  it('names what phones see, and counts down while findable after Pair', async () => {
    vi.mocked(api.getBluetooth).mockResolvedValueOnce(
      status({ alias: 'Kitchen', discoverable: true })
    );
    const { getByText, findByRole, findByText, queryByRole } = renderWithI18n(
      <BluetoothSettings speaker="pair-a" initial={status({ alias: 'Kitchen' })} />
    );
    expect(getByText('Kitchen')).toBeTruthy();
    fireEvent.click(await findByRole('button', { name: 'Pair' }));
    expect(await findByText(/left$/u)).toBeTruthy();
    expect(getByText('Choose ‘Kitchen’ in your phone’s Bluetooth settings')).toBeTruthy();
    // The speaker cannot be made unfindable early: no Stop, and no Pair while it lasts.
    expect(queryByRole('button', { name: 'Pair' })).toBeNull();
    expect(queryByRole('button', { name: /stop/iu })).toBeNull();
  });

  it('stops saying it is findable when the window closes', async () => {
    vi.mocked(api.getBluetooth).mockResolvedValueOnce(status({ discoverable: true }));
    const { findByRole, findByText, queryByText } = renderWithI18n(
      <BluetoothSettings speaker="pair-b" initial={status()} />
    );
    fireEvent.click(await findByRole('button', { name: 'Pair' }));
    expect(await findByText(/left$/u)).toBeTruthy();
    vi.mocked(api.getBluetooth).mockResolvedValue(status());
    await findByRole('button', { name: 'Pair' }, { timeout: 6000 });
    expect(queryByText(/left$/u)).toBeNull();
  }, 8000);

  it('says only that it is findable when the window was opened on the speaker', () => {
    const { getByText, queryByText } = renderWithI18n(
      <BluetoothSettings speaker="key" initial={status({ discoverable: true })} />
    );
    expect(getByText('Findable')).toBeTruthy();
    expect(queryByText(/left$/u)).toBeNull();
  });

  it('folds the paired devices under a row with their count', () => {
    const { getByRole, getByText, queryByText } = renderWithI18n(
      <BluetoothSettings speaker="Kitchen" initial={two} />
    );
    const row = getByRole('button', { name: /^Paired devices/u });
    expect(row.textContent).toContain('2');
    expect(queryByText('Phone')).toBeNull();
    fireEvent.click(row);
    expect(getByText('Connected')).toBeTruthy();
    expect(getByText('Paired before')).toBeTruthy();
  });

  it('says None, without a fold, when nothing is paired', () => {
    const { getByText, queryByRole } = renderWithI18n(
      <BluetoothSettings speaker="" initial={status()} />
    );
    expect(getByText('None')).toBeTruthy();
    expect(queryByRole('button', { name: /^Paired devices/u })).toBeNull();
  });

  it('asks first, then forgets one device by its address and offers no forget-all', async () => {
    vi.mocked(api.getBluetooth).mockResolvedValue({ ...two, devices: [phoneDevice] });
    const q = renderWithI18n(<BluetoothSettings speaker="Kitchen" initial={two} />);
    expect(q.queryByText(/forget all/iu)).toBeNull();
    await forgetVia(q, 'Tablet');
    expect(api.forgetBluetoothDevice).toHaveBeenCalledWith('AA:BB:CC:DD:EE:FF', 'Kitchen');
    expect(await q.findByText('Phone')).toBeTruthy();
    expect(q.queryByText('Tablet')).toBeNull();
  });

  it('forgets nothing on Cancel', async () => {
    vi.mocked(api.forgetBluetoothDevice).mockClear();
    const { getByRole, findByRole } = renderWithI18n(
      <BluetoothSettings speaker="" initial={two} />
    );
    fireEvent.click(getByRole('button', { name: /^Paired devices/u }));
    fireEvent.click(getByRole('button', { name: 'More for Phone' }));
    const sheet = await findByRole('dialog', { name: 'Forget Phone?' });
    fireEvent.click(within(sheet).getByRole('button', { name: 'Cancel' }));
    expect(api.forgetBluetoothDevice).not.toHaveBeenCalled();
  });

  it('says so when a device could not be forgotten', async () => {
    vi.mocked(api.forgetBluetoothDevice).mockRejectedValueOnce(new Error('refused'));
    vi.mocked(api.getBluetooth).mockResolvedValue(two);
    const q = renderWithI18n(<BluetoothSettings speaker="" initial={two} />);
    await forgetVia(q, 'Phone');
    expect(await q.findByText('Couldn’t forget Phone')).toBeTruthy();
  });

  it('keeps a forgotten device gone when an older poll answers late', async () => {
    vi.useFakeTimers();
    const phone = status({ devices: [{ address: 'aa', name: 'Phone', connected: false }] });
    let late: (s: BluetoothStatus) => void = vi.fn();
    vi.mocked(api.getBluetooth)
      .mockReturnValueOnce(
        new Promise((r) => {
          late = r;
        })
      )
      .mockResolvedValue(status());
    const q = renderWithI18n(<BluetoothSettings speaker="" initial={phone} />);
    await act(async () => vi.advanceTimersByTimeAsync(5000)); // the poll that will answer late
    // Fake timers: the sheet is looked up at once rather than waited for.
    fireEvent.click(q.getByRole('button', { name: /^Paired devices/u }));
    fireEvent.click(q.getByRole('button', { name: 'More for Phone' }));
    const sheet = q.getByRole('dialog', { name: 'Forget Phone?' });
    await act(async () => fireEvent.click(within(sheet).getByRole('button', { name: 'Forget' })));
    expect(q.queryByText('Phone')).toBeNull();
    await act(async () => late(phone));
    expect(q.queryByText('Phone')).toBeNull();
    vi.useRealTimers();
  });

  it('says why a device could not be forgotten', async () => {
    vi.mocked(api.forgetBluetoothDevice).mockRejectedValueOnce(
      Object.assign(new Error('press a button'), { status: 403, code: 'not_confirmed' })
    );
    vi.mocked(api.getBluetooth).mockResolvedValue(two);
    const q = renderWithI18n(<BluetoothSettings speaker="" initial={two} />);
    await forgetVia(q, 'Phone');
    expect(
      await q.findByText('Couldn’t forget Phone (nobody held a button on the speaker in time)')
    ).toBeTruthy();
  });

  it('says why pairing could not start', async () => {
    vi.mocked(api.pairBluetooth).mockRejectedValueOnce(
      Object.assign(new Error('busy'), { status: 409, code: 'busy' })
    );
    vi.mocked(api.getBluetooth).mockResolvedValue(status());
    const q = renderWithI18n(<BluetoothSettings speaker="pair-b" initial={status()} />);
    fireEvent.click(await q.findByRole('button', { name: 'Pair' }));
    expect(
      await q.findByText('Couldn’t start pairing (the speaker is busy with another task)')
    ).toBeTruthy();
  });
});
