// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { act, fireEvent, render, waitFor } from '@testing-library/react';
import { renderWithI18n } from '../../../test/render';
import { multiroomClient, room } from '../../../hooks/testFixtures';
import * as multiroom from '../../../lib/api/multiroom';
import type { MultiroomClient } from '../../../lib/types';
import { Icon, type IconName } from '../../atoms/Icon';
import { Others } from './Others';

// These tests are of the outputs as they are shown again after 1.0: OthersHidden.test.tsx has
// the page as it is now.
vi.mock('./outputsShown', async (actual) => ({
  ...(await actual<typeof import('./outputsShown')>()),
  OUTPUTS_SHOWN: true,
}));

vi.mock('../../../lib/api/multiroom', () => ({
  getMultiroom: vi.fn(),
  setClientMember: vi.fn(async () => ({})),
  setClientVolume: vi.fn(async () => ({})),
  forgetClient: vi.fn(async () => undefined),
  setClientDelay: vi.fn(async () => ({})),
  findOutputs: vi.fn(async () => undefined),
  findBluetoothOutputs: vi.fn(async () => 'started' as const),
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
const headphones = multiroomClient({
  id: 'bluetooth-aabbccddee01',
  kind: 'bluetooth',
  name: 'Koptelefoon',
  connected: true,
  member: true,
  percent: 20,
  state: 'phone',
});
const btSpeaker = multiroomClient({
  id: 'bluetooth-aabbccddee02',
  kind: 'bluetooth',
  name: 'Tuinspeaker',
  connected: true,
  member: false,
  percent: 20,
});
// A leader whose speaker has Bluetooth, and so can send to a Bluetooth speaker.
const btLead = room({ id: 'zolder', name: 'Zolder', sources: ['BLUETOOTH'] });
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

  it('draws each kind of device with its own picture', async () => {
    vi.mocked(multiroom.getMultiroom).mockResolvedValue([own, phone, airplay, cast, headphones]);
    const view = renderWithI18n(<Others lead={btLead} />);
    await open(view);
    const drawing = (name: IconName) => {
      const Picture = Icon[name];
      return render(<Picture />).container.querySelector('svg')?.innerHTML;
    };
    // The first picture in the row of the device's switch.
    const pictureOf = (name: RegExp) => {
      let row: HTMLElement | null = view.getByRole('switch', { name });
      while (row?.querySelector('svg') === null) row = row.parentElement;
      return row?.querySelector('svg')?.innerHTML;
    };
    expect(pictureOf(/Telefoon/u)).toBe(drawing('speaker'));
    expect(pictureOf(/Keukenradio/u)).toBe(drawing('airplay'));
    expect(pictureOf(/Badkamer/u)).toBe(drawing('cast'));
    expect(pictureOf(/Koptelefoon/u)).toBe(drawing('bluetooth'));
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
      'At most 4 AirPlay, Cast and Bluetooth devices play along at once: switch one off first'
    );
    await waitFor(() => expect(view.getByRole('switch', { name: /Hal/u })).not.toBeChecked());
  });

  it('says why a Bluetooth device does not switch on as a fifth output', async () => {
    vi.mocked(multiroom.getMultiroom).mockResolvedValue([own, btSpeaker]);
    vi.mocked(multiroom.setClientMember).mockRejectedValueOnce(
      Object.assign(new Error('no more outputs can play along'), { status: 409, code: 'conflict' })
    );
    const view = renderWithI18n(<Others lead={lead} />);
    await open(view);
    fireEvent.click(view.getByRole('switch', { name: /Tuinspeaker/u }));
    expect((await view.findByRole('alert')).textContent).toBe(
      'At most 4 AirPlay, Cast and Bluetooth devices play along at once: switch one off first'
    );
  });

  it('does not count a second Bluetooth device as a fifth output', async () => {
    const playing = {
      ...btSpeaker,
      id: 'bluetooth-aabbccddee03',
      name: 'Koptelefoon',
      member: true,
    };
    vi.mocked(multiroom.getMultiroom).mockResolvedValue([own, playing, btSpeaker]);
    vi.mocked(multiroom.setClientMember).mockRejectedValueOnce(
      Object.assign(new Error('one Bluetooth device plays along at a time'), {
        status: 409,
        code: 'conflict',
      })
    );
    const view = renderWithI18n(<Others lead={lead} />);
    await open(view);
    fireEvent.click(view.getByRole('switch', { name: /Tuinspeaker/u }));
    await waitFor(() =>
      expect(view.getByRole('switch', { name: /Tuinspeaker/u })).not.toBeChecked()
    );
    expect(view.queryByRole('alert')).toBeNull();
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

  it('offers a Bluetooth search on a leader with Bluetooth, even with no other devices', async () => {
    vi.mocked(multiroom.getMultiroom).mockResolvedValue([own, kitchen]);
    const view = renderWithI18n(<Others lead={btLead} />);
    await open(view);
    const add = view.getByRole('button', { name: 'Add a Bluetooth speaker' });
    // Only the owner starts a search: reading the list does not.
    expect(multiroom.findBluetoothOutputs).not.toHaveBeenCalled();
    fireEvent.click(add);
    await waitFor(() => expect(multiroom.findBluetoothOutputs).toHaveBeenCalledWith('zolder'));
    expect(
      view.getByText('Put the speaker or headphones in pairing mode. Looking for 15 seconds…')
    ).toBeInTheDocument();
    expect(add).toHaveAttribute('aria-disabled', 'true');
  });

  it('drops the search when the leader cannot send to Bluetooth after all', async () => {
    vi.mocked(multiroom.getMultiroom).mockResolvedValue([own, phone]);
    vi.mocked(multiroom.findBluetoothOutputs).mockResolvedValueOnce('cannot');
    const view = renderWithI18n(<Others lead={btLead} />);
    await open(view);
    fireEvent.click(view.getByRole('button', { name: 'Add a Bluetooth speaker' }));
    await waitFor(() =>
      expect(view.queryByRole('button', { name: 'Add a Bluetooth speaker' })).toBeNull()
    );
  });

  it('keeps the search when the leader could not be asked', async () => {
    vi.mocked(multiroom.getMultiroom).mockResolvedValue([own, phone]);
    vi.mocked(multiroom.findBluetoothOutputs).mockResolvedValueOnce('failed');
    const view = renderWithI18n(<Others lead={btLead} />);
    await open(view);
    const add = view.getByRole('button', { name: 'Add a Bluetooth speaker' });
    fireEvent.click(add);
    await waitFor(() => expect(add).not.toHaveAttribute('aria-disabled', 'true'));
    expect(view.queryByText('No Bluetooth speaker found. Is it in pairing mode?')).toBeNull();
  });

  it('says after a search whether a Bluetooth device can be switched on, also one found again', async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    try {
      vi.mocked(multiroom.getMultiroom).mockResolvedValue([own, phone]);
      const view = renderWithI18n(<Others lead={btLead} />);
      await open(view);
      const add = view.getByRole('button', { name: 'Add a Bluetooth speaker' });
      fireEvent.click(add);
      await act(async () => vi.advanceTimersByTimeAsync(17000));
      await waitFor(() =>
        expect(
          view.getByText('No Bluetooth speaker found. Is it in pairing mode?')
        ).toBeInTheDocument()
      );
      // A device listed before the search counts too: it was found again.
      vi.mocked(multiroom.getMultiroom).mockResolvedValue([own, btSpeaker]);
      fireEvent.click(add);
      await act(async () => vi.advanceTimersByTimeAsync(17000));
      await waitFor(() => expect(view.getByText('Tuinspeaker')).toBeInTheDocument());
      expect(view.queryByText('No Bluetooth speaker found. Is it in pairing mode?')).toBeNull();
    } finally {
      vi.useRealTimers();
    }
  });

  it('offers no Bluetooth search on a leader without Bluetooth', async () => {
    vi.mocked(multiroom.getMultiroom).mockResolvedValue([own, phone]);
    const view = renderWithI18n(<Others lead={lead} />);
    await open(view);
    expect(view.queryByRole('button', { name: 'Add a Bluetooth speaker' })).toBeNull();
  });

  it('says a Bluetooth device rests for a phone, and forgets one that is off', async () => {
    vi.mocked(multiroom.getMultiroom).mockResolvedValue([own, headphones, btSpeaker]);
    const view = renderWithI18n(<Others lead={btLead} />);
    await open(view);
    expect(view.getByText('Paused while a phone plays over Bluetooth')).toBeInTheDocument();
    // The other one waits its turn: the leader plays to one Bluetooth device at a time.
    expect(
      view.getByText('One Bluetooth device plays at a time. Switch the other one off first.')
    ).toBeInTheDocument();
    expect(view.getByRole('slider', { name: 'Delay of Koptelefoon' })).toBeInTheDocument();
    // One that plays along is switched off first; one that is off goes without a press.
    expect(view.queryByRole('button', { name: 'Forget Koptelefoon' })).toBeNull();
    fireEvent.click(view.getByRole('button', { name: 'Forget Tuinspeaker' }));
    await waitFor(() =>
      expect(multiroom.forgetClient).toHaveBeenCalledWith('bluetooth-aabbccddee02', 'zolder')
    );
  });

  it('pairs a found Bluetooth device by switching it on', async () => {
    vi.mocked(multiroom.getMultiroom).mockResolvedValue([own, btSpeaker]);
    const view = renderWithI18n(<Others lead={btLead} />);
    await open(view);
    fireEvent.click(view.getByRole('switch', { name: /Tuinspeaker/u }));
    await waitFor(() =>
      expect(multiroom.setClientMember).toHaveBeenCalledWith(
        'bluetooth-aabbccddee02',
        true,
        'zolder'
      )
    );
  });
});
