// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { describe, expect, it, vi } from 'vitest';
import { act, fireEvent, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { renderWithI18n } from '../../../test/render';
import { must } from '../../../test/must';
import { nowPlaying, room, selectedRoom } from '../../../hooks/testFixtures';
import { setRun } from '../../../hooks/updates';
import type { Playback } from '../../../hooks/usePlayback';
import { SpeakersSheet } from '.';

const kitchen = room({ id: 'kitchen', name: 'Kitchen' });
const office = room({ id: 'office', name: 'Office' });

const sheet = async (lead = kitchen, rooms = [kitchen, office]) => {
  const selected = selectedRoom({ rooms, lead });
  const playback: Playback = {
    playSlot: vi.fn(),
    pick: vi.fn(),
    playRecent: vi.fn(),
    playShow: vi.fn(),
    playSpotify: vi.fn(),
    playScene: vi.fn(),
    startingScene: '',
    storeScene: vi.fn(),
    transport: vi.fn(),
    skip: vi.fn(),
    skipping: false,
    canStore: false,
    storeCurrent: vi.fn(),
    storePodcast: vi.fn(),
    storeSpotify: vi.fn(),
    setSource: vi.fn(),
    power: vi.fn(),
    roomTransport: vi.fn(),
    roomPower: vi.fn(),
  };
  const onSettings = vi.fn();
  const onGroup = vi.fn();
  const view = renderWithI18n(
    <SpeakersSheet
      open
      onClose={vi.fn()}
      selected={selected}
      playback={playback}
      onSettings={onSettings}
      onGroup={onGroup}
    />
  );
  // The rows come just after the sheet.
  await view.findByRole('radiogroup');
  return { ...view, selected, playback, onSettings, onGroup };
};

describe('SpeakersSheet', () => {
  // A speaker that updates says how far it is in its row; the others are as they were and
  // can be picked, to control one of them meanwhile.
  it('shows the update on the speaker that runs it, and lets another be picked', async () => {
    act(() => setRun('kitchen', { phase: 'busy', stage: 'download', progress: 42, text: '' }));
    const { getByRole, selected, unmount } = await sheet();
    const rows = getByRole('radiogroup');
    expect(within(rows).getByRole('radio', { name: /Kitchen/u })).toHaveTextContent(
      'Updating… 42% done'
    );
    expect(within(rows).getByRole('radio', { name: /Office/u })).not.toHaveTextContent('Updating');
    fireEvent.click(within(rows).getByRole('radio', { name: /Office/u }));
    expect(selected.select).toHaveBeenCalledWith('office');
    // Before the sheet's entrance starts, which on a busy machine came after the test.
    unmount();
  });

  it('holds the power of a speaker while it updates', async () => {
    act(() => setRun('kitchen', { phase: 'busy', stage: 'restart', progress: null, text: '' }));
    const { getByRole, unmount } = await sheet();
    await userEvent.click(getByRole('button', { name: 'More for Kitchen' }));
    expect(getByRole('button', { name: 'Turn on' })).toBeDisabled();
    unmount();
    const other = await sheet(office);
    await userEvent.click(other.getByRole('button', { name: 'More for Office' }));
    expect(other.getByRole('button', { name: 'Turn on' })).toBeEnabled();
  });

  // The speaker's settings and power sit behind the ··· on its own row, not under the list.
  it('opens a speaker’s settings from its ···', async () => {
    const { getByRole, queryByRole, onSettings } = await sheet();
    expect(queryByRole('button', { name: 'Settings' })).not.toBeInTheDocument();
    await userEvent.click(getByRole('button', { name: 'More for Office' }));
    expect(getByRole('dialog', { name: 'Office' })).toBeInTheDocument();
    await userEvent.click(getByRole('button', { name: 'Settings' }));
    expect(onSettings).toHaveBeenCalledWith(office);
  });

  it('turns another speaker off without selecting it', async () => {
    const playing = room({ id: 'office', name: 'Office', now: nowPlaying() });
    const { getByRole, selected, playback } = await sheet(kitchen, [kitchen, playing]);
    await userEvent.click(getByRole('button', { name: 'More for Office' }));
    const off = getByRole('button', { name: /^Turn off/u });
    expect(off).toHaveTextContent('Goes to standby; a preset turns it back on');
    await userEvent.click(off);
    expect(playback.roomPower).toHaveBeenCalledWith(playing, false);
    expect(selected.select).not.toHaveBeenCalled();
  });

  // The group sheet is the selected speaker's: grouping another makes it the selected one.
  it('groups from a speaker by selecting it first', async () => {
    const { getByRole, selected, onGroup } = await sheet();
    await userEvent.click(getByRole('button', { name: 'More for Office' }));
    await userEvent.click(getByRole('button', { name: 'Group' }));
    expect(selected.select).toHaveBeenCalledWith('office');
    expect(onGroup).toHaveBeenCalled();
  });

  it('marks the selected speaker without a tick, and has no ··· for one that is offline', async () => {
    const away = room({ id: 'office', name: 'Office', online: false });
    const { getByRole, queryByRole } = await sheet(kitchen, [kitchen, away]);
    expect(getByRole('radio', { name: /Kitchen/u })).toBeChecked();
    expect(queryByRole('button', { name: 'More for Office' })).not.toBeInTheDocument();
  });

  // The bar is a border, not a shadow: high contrast drops shadows and paints backgrounds over,
  // and the speaker this page controls then looked like the others.
  it('marks the selected speaker in high contrast too', async () => {
    const { getAllByTestId } = await sheet();
    const bars = getAllByTestId('chosen-speaker');
    expect(bars).toHaveLength(1);
    expect(getComputedStyle(must(bars[0], 'bar')).borderLeftWidth).toBe('3px');
  });
});
