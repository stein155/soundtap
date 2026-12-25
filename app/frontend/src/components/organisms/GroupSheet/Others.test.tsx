// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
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
}));

const lead = room({ id: 'zolder', name: 'Zolder' });
const own = multiroomClient({ id: 'soundtap-zolder', current: true, member: true });
const kitchen = multiroomClient({ id: 'soundtap-keuken', deviceId: 'keuken', member: true });
const phone = multiroomClient({
  id: 'phone',
  kind: 'snapcast',
  name: 'Telefoon',
  connected: true,
  member: true,
  percent: 40,
});
const pc = multiroomClient({ id: 'pc', kind: 'snapcast', name: 'werkkamer', connected: false });
const airplay = multiroomClient({
  id: 'airplay-0011223344aa',
  kind: 'airplay',
  name: 'Keukenradio',
  connected: true,
  member: true,
  percent: 20,
  state: 'busy',
  delayMs: 40,
});
const cast = multiroomClient({
  id: 'cast-0123456789abcdef0123456789abcdef',
  kind: 'cast',
  name: 'Badkamer',
  connected: true,
  member: true,
  percent: 20,
  state: 'late',
});
const moved = multiroomClient({
  id: 'cast-ffffffffffffffffffffffffffffffff',
  kind: 'cast',
  name: 'Zolderradio',
  connected: true,
  member: false,
  percent: 20,
  state: 'moved',
});
// A leader from before kind lists its speakers without one.
const olderSpeaker = multiroomClient({ id: 'soundtap-oud', deviceId: 'oud', member: true });
Reflect.deleteProperty(olderSpeaker, 'kind');

const open = async (view: ReturnType<typeof renderWithI18n>) => {
  const button = await view.findByRole('button', { name: /Other devices/u });
  expect(button).toHaveAttribute('aria-expanded', 'false');
  fireEvent.click(button);
  expect(button).toHaveAttribute('aria-expanded', 'true');
};

describe('Others', () => {
  beforeEach(() => vi.clearAllMocks());
  afterEach(() => vi.useRealTimers());

  it('shows nothing while only speakers play along', async () => {
    vi.mocked(multiroom.getMultiroom).mockResolvedValue([own, kitchen]);
    const view = renderWithI18n(<Others lead={lead} />);
    await waitFor(() => expect(multiroom.getMultiroom).toHaveBeenCalledWith('zolder'));
    expect(view.container.textContent).toBe('');
  });

  it('takes a speaker for a speaker on a leader that does not name kinds yet', async () => {
    vi.mocked(multiroom.getMultiroom).mockResolvedValue([own, olderSpeaker]);
    const view = renderWithI18n(<Others lead={lead} />);
    await waitFor(() => expect(multiroom.getMultiroom).toHaveBeenCalledWith('zolder'));
    expect(view.container.textContent).toBe('');
  });

  it('points the bar at its list only while the list is there', async () => {
    vi.mocked(multiroom.getMultiroom).mockResolvedValue([own, phone]);
    const view = renderWithI18n(<Others lead={lead} />);
    const button = await view.findByRole('button', { name: /Other devices/u });
    expect(button).not.toHaveAttribute('aria-controls');
    fireEvent.click(button);
    expect(document.getElementById(button.getAttribute('aria-controls') ?? '')).not.toBeNull();
  });

  it('is closed at first, and lists the other devices by name once opened', async () => {
    vi.mocked(multiroom.getMultiroom).mockResolvedValue([own, kitchen, phone, pc]);
    const view = renderWithI18n(<Others lead={lead} />);
    await view.findByRole('button', { name: /Other devices/u });
    expect(view.queryByRole('switch', { name: /Telefoon/u })).toBeNull();
    await open(view);
    expect(view.getByRole('switch', { name: /Telefoon/u })).toBeChecked();
    expect(view.getByRole('switch', { name: /werkkamer/u })).not.toBeChecked();
    expect(view.queryByRole('switch', { name: /keuken/u })).toBeNull();
  });

  it('adds a device to the group and takes it out on the leader', async () => {
    vi.mocked(multiroom.getMultiroom).mockResolvedValue([own, phone, pc]);
    const view = renderWithI18n(<Others lead={lead} />);
    await open(view);
    fireEvent.click(view.getByRole('switch', { name: /werkkamer/u }));
    fireEvent.click(view.getByRole('switch', { name: /Telefoon/u }));
    await waitFor(() => expect(multiroom.setClientMember).toHaveBeenCalledTimes(2));
    expect(multiroom.setClientMember).toHaveBeenCalledWith('pc', true, 'zolder');
    expect(multiroom.setClientMember).toHaveBeenCalledWith('phone', false, 'zolder');
  });

  it('mutes a device in the group', async () => {
    vi.mocked(multiroom.getMultiroom).mockResolvedValue([own, phone]);
    const view = renderWithI18n(<Others lead={lead} />);
    await open(view);
    fireEvent.click(view.getByRole('button', { name: 'Mute' }));
    await waitFor(() =>
      expect(multiroom.setClientVolume).toHaveBeenCalledWith(
        'phone',
        { percent: 40, muted: true },
        'zolder'
      )
    );
  });

  it('shows a device at volume 0 as not muted', async () => {
    vi.mocked(multiroom.getMultiroom).mockResolvedValue([own, { ...phone, percent: 0 }]);
    const view = renderWithI18n(<Others lead={lead} />);
    await open(view);
    expect(view.getByRole('button', { name: 'Mute' })).toHaveAttribute('aria-pressed', 'false');
  });

  it('says a device is not connected, and forgets only such a one', async () => {
    vi.mocked(multiroom.getMultiroom).mockResolvedValue([own, phone, pc]);
    const view = renderWithI18n(<Others lead={lead} />);
    await open(view);
    expect(view.getAllByText('Not connected')).toHaveLength(1);
    expect(view.queryByRole('button', { name: 'Forget Telefoon' })).toBeNull();
    fireEvent.click(view.getByRole('button', { name: 'Forget werkkamer' }));
    await waitFor(() => expect(multiroom.forgetClient).toHaveBeenCalledWith('pc', 'zolder'));
    await waitFor(() => expect(view.queryByRole('switch', { name: /werkkamer/u })).toBeNull());
  });

  // A read that left before the forget reached the leader still has the device in it.
  it('does not bring a forgotten device back with a read from before the forget', async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    vi.mocked(multiroom.getMultiroom).mockResolvedValue([own, phone, pc]);
    const view = renderWithI18n(<Others lead={lead} />);
    await open(view);
    let answer: (list: MultiroomClient[]) => void = () => undefined;
    vi.mocked(multiroom.getMultiroom).mockImplementationOnce(
      async () =>
        new Promise((resolve) => {
          answer = resolve;
        })
    );
    await act(async () => {
      await vi.advanceTimersByTimeAsync(5000);
    });
    expect(multiroom.getMultiroom).toHaveBeenCalledTimes(2);
    fireEvent.click(view.getByRole('button', { name: 'Forget werkkamer' }));
    await waitFor(() => expect(multiroom.forgetClient).toHaveBeenCalledWith('pc', 'zolder'));
    await act(async () => {
      answer([own, phone, pc]);
      await Promise.resolve();
    });
    expect(view.queryByRole('switch', { name: /werkkamer/u })).toBeNull();
    // A read asked after the forget is the leader's word again: the device came back.
    await act(async () => {
      await vi.advanceTimersByTimeAsync(5000);
    });
    expect(view.getByRole('switch', { name: /werkkamer/u })).toBeInTheDocument();
    expect(view.getByRole('switch', { name: /Telefoon/u })).toBeChecked();
  });

  // A slow read from before the forget can answer after a newer one that no longer has it.
  it('does not bring a forgotten device back with a read that answers late', async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    vi.mocked(multiroom.getMultiroom).mockResolvedValue([own, phone, pc]);
    const view = renderWithI18n(<Others lead={lead} />);
    await open(view);
    let answer: (list: MultiroomClient[]) => void = () => undefined;
    vi.mocked(multiroom.getMultiroom).mockImplementationOnce(
      async () =>
        new Promise((resolve) => {
          answer = resolve;
        })
    );
    await act(async () => {
      await vi.advanceTimersByTimeAsync(5000);
    });
    fireEvent.click(view.getByRole('button', { name: 'Forget werkkamer' }));
    await waitFor(() => expect(multiroom.forgetClient).toHaveBeenCalledWith('pc', 'zolder'));
    vi.mocked(multiroom.getMultiroom).mockResolvedValue([own, phone]);
    await act(async () => {
      await vi.advanceTimersByTimeAsync(5000);
    });
    expect(multiroom.getMultiroom).toHaveBeenCalledTimes(3);
    await act(async () => {
      answer([own, phone, pc]);
      await Promise.resolve();
    });
    expect(view.queryByRole('switch', { name: /werkkamer/u })).toBeNull();
    expect(view.getByRole('switch', { name: /Telefoon/u })).toBeChecked();
  });

  it('says why a fifth output does not switch on', async () => {
    const free = { ...airplay, id: 'airplay-0011223344bb', name: 'Hal', member: false };
    vi.mocked(multiroom.getMultiroom).mockResolvedValue([own, free]);
    vi.mocked(multiroom.setClientMember).mockRejectedValueOnce(
      Object.assign(new Error('no more outputs can play along'), { status: 409, code: 'conflict' })
    );
    const view = renderWithI18n(<Others lead={lead} />);
    await open(view);
    fireEvent.click(view.getByRole('switch', { name: /Hal/u }));
    expect((await view.findByRole('alert')).textContent).toBe(
      'At most 4 AirPlay and Cast devices play along at once: switch one off first'
    );
    await waitFor(() => expect(view.getByRole('switch', { name: /Hal/u })).not.toBeChecked());
  });

  it('asks the leader to look for outputs, and says what one is doing', async () => {
    vi.mocked(multiroom.getMultiroom).mockResolvedValue([own, phone, airplay, cast, moved]);
    const view = renderWithI18n(<Others lead={lead} />);
    await open(view);
    expect(multiroom.findOutputs).toHaveBeenCalledWith('zolder');
    // One found at another address than it was switched on at is off, and says so.
    expect(view.getByText('At a new address: switch on to play there')).toBeInTheDocument();
    expect(view.getByText('In use by another device')).toBeInTheDocument();
    // A Cast device that keeps more than the group's delay says so, and has its delay too.
    expect(view.getByText('Plays later than the speakers')).toBeInTheDocument();
    expect(view.getByRole('slider', { name: 'Delay of Badkamer' })).toBeInTheDocument();
  });

  it('sets the delay of an output, and offers none for a Snapcast device', async () => {
    vi.mocked(multiroom.getMultiroom).mockResolvedValue([own, phone, airplay]);
    const view = renderWithI18n(<Others lead={lead} />);
    await open(view);
    expect(view.queryByRole('slider', { name: 'Delay of Telefoon' })).toBeNull();
    const slider = view.getByRole('slider', { name: 'Delay of Keukenradio' });
    expect(slider).toHaveAttribute('aria-valuetext', '+40 ms');
    fireEvent.keyDown(slider, { key: 'ArrowLeft' });
    await waitFor(() =>
      expect(multiroom.setClientDelay).toHaveBeenCalledWith('airplay-0011223344aa', 30, 'zolder')
    );
  });
});
