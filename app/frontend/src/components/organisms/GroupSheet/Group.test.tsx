// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { beforeEach, describe, expect, it, vi } from 'vitest';
import { fireEvent, waitFor } from '@testing-library/react';
import { renderWithI18n } from '../../../test/render';
import { room } from '../../../hooks/testFixtures';
import type { Channel } from '../../../lib/api/multiroom';
import * as multiroom from '../../../lib/api/multiroom';
import type { Room } from '../../../hooks/useRooms';
import { Group, type GroupProps } from './Group';

vi.mock('../../../lib/api/multiroom', () => ({
  getChannel: vi.fn(),
  getMultiroom: vi.fn(async () => []),
  findOutputs: vi.fn(async () => undefined),
}));

// Woonkamer (left) and Hal (right) are a stereo pair; Keuken plays along with the pair, and
// Zolder plays alone.
const woonkamer = room({ id: 'woonkamer', name: 'Woonkamer', ip: '192.0.2.1' });
const hal = room({ id: 'hal', name: 'Hal', ip: '192.0.2.2', linkedTo: 'woonkamer' });
const keuken = room({ id: 'keuken', name: 'Keuken', ip: '192.0.2.3', linkedTo: 'woonkamer' });
const zolder = room({ id: 'zolder', name: 'Zolder', ip: '192.0.2.4' });
const sides: Record<string, Channel> = { woonkamer: 'left', hal: 'right' };

function renderGroup(lead: Room, rooms: Room[]) {
  const grouping = {
    link: vi.fn(async () => undefined),
    unlink: vi.fn(async () => undefined),
    linkMany: vi.fn(async () => undefined),
    unlinkMany: vi.fn(async () => undefined),
  };
  const volume: GroupProps['volume'] = {
    setGroupVolume: vi.fn(),
    setRoomVolume: vi.fn(),
    showRoomVolume: vi.fn(),
    volumeStamp: () => 0,
  };
  const view = renderWithI18n(
    <Group rooms={rooms} lead={lead} grouping={grouping} volume={volume} />
  );
  return { view, grouping };
}

describe('Group with a stereo pair', () => {
  beforeEach(() => {
    vi.clearAllMocks();
    vi.mocked(multiroom.getChannel).mockImplementation(
      async (speaker?: string) => sides[speaker ?? ''] ?? 'stereo'
    );
  });

  it('shows the second speaker of the pair with its volume, not as one to switch off', async () => {
    const { view, grouping } = renderGroup(woonkamer, [woonkamer, hal, keuken, zolder]);
    await waitFor(() => expect(view.queryByRole('switch', { name: /Hal/u })).toBeNull());
    expect(view.getByRole('slider', { name: 'Volume Hal' })).toBeTruthy();
    fireEvent.click(view.getByRole('button', { name: 'Play everywhere' }));
    expect(grouping.linkMany).toHaveBeenCalledWith([zolder]);
  });

  // Ungrouping on the pair's page let the second speaker of the pair go too: it went to standby
  // on its one side, and the pair was broken.
  it('ungroups the others and keeps the pair', async () => {
    const { view, grouping } = renderGroup(woonkamer, [woonkamer, hal, keuken]);
    await waitFor(() => expect(view.queryByRole('switch', { name: /Hal/u })).toBeNull());
    fireEvent.click(view.getByRole('button', { name: 'Ungroup' }));
    expect(grouping.unlinkMany).toHaveBeenCalledWith([keuken]);
  });

  // Another speaker's page offered the pair's first speaker: joining let its partner go, and it
  // played only its own side of the other speaker's music.
  it('does not offer a pair to another speaker', async () => {
    const { view, grouping } = renderGroup(zolder, [woonkamer, hal, zolder]);
    await waitFor(() => expect(view.queryByRole('switch', { name: /Woonkamer/u })).toBeNull());
    expect(view.queryByRole('button', { name: 'Play everywhere' })).toBeNull();
    expect(grouping.linkMany).not.toHaveBeenCalled();
  });

  // Until the speakers have said which channel they play, nothing that could split a pair is
  // offered.
  it('offers nothing that could split a pair before the speakers answer', async () => {
    vi.mocked(multiroom.getChannel).mockReturnValue(
      new Promise<Channel>(() => {
        // never answers
      })
    );
    const { view } = renderGroup(woonkamer, [woonkamer, hal, keuken]);
    await waitFor(() => expect(multiroom.getChannel).toHaveBeenCalledTimes(3));
    await waitFor(() => expect(multiroom.getMultiroom).toHaveBeenCalled());
    expect(view.queryByRole('switch')).toBeNull();
    expect(view.queryByRole('button', { name: 'Ungroup' })).toBeNull();
  });
});
