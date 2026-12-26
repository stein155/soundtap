// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { useMemo, useState, type ReactElement, type ReactNode } from 'react';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import userEvent from '@testing-library/user-event';
import { screen, waitFor, within } from '@testing-library/react';
import { Alarms } from '.';
import { preset, spotifyStatus as status } from '../../../../hooks/testFixtures';
import { SubPageContext, type SubPage } from '../../../../hooks/useSubPage';
import type { AlarmHolder } from '../../../../lib/alarms';
import * as api from '../../../../lib/api';
import { getPodcasts } from '../../../../lib/api/podcasts';
import { spotifyStatus } from '../../../../lib/spotify';
import type { WakeAlarm } from '../../../../lib/types';
import { renderWithI18n } from '../../../../test/render';
import { must } from '../../../../test/must';
import { settingsFixture } from '../../../../test/settings';

vi.mock('../../../../lib/api');
vi.mock('../../../../lib/api/podcasts');
vi.mock('../../../../lib/spotify', async (orig) => ({
  ...(await orig<typeof import('../../../../lib/spotify')>()),
  spotifyStatus: vi.fn(),
}));

const timezone = new Intl.DateTimeFormat().resolvedOptions().timeZone;
const work: WakeAlarm = {
  id: 'a',
  name: 'Work',
  enabled: true,
  time: '07:00',
  days: [1, 2, 3, 4, 5],
  slot: 1,
  volume: 15,
};
const presets = [preset({ name: 'Jazz' }), null, preset({ name: 'News' })];

beforeEach(() => {
  vi.resetAllMocks();
  vi.mocked(api.getSettings).mockResolvedValue(settingsFixture());
  vi.mocked(spotifyStatus).mockResolvedValue(status({ available: true }));
  vi.mocked(getPodcasts).mockRejectedValue(new Error('older'));
});

// The header the settings draw over a page: its title and the way back.
function Bar({ children }: { readonly children: ReactNode }): ReactElement {
  const [page, setPage] = useState<SubPage | null>(null);
  const host = useMemo(() => ({ layer: null, show: setPage }), []);
  return (
    <>
      <h1>{page?.title}</h1>
      <button type="button" onClick={() => page?.back()}>
        Back
      </button>
      <SubPageContext.Provider value={host}>{children}</SubPageContext.Provider>
    </>
  );
}

const show = (settings: AlarmHolder = settingsFixture({ alarms: [work] })) =>
  renderWithI18n(
    <Bar>
      <Alarms
        speaker="kitchen"
        name="Kitchen"
        settings={settings}
        presets={presets}
        onBack={vi.fn()}
      />
    </Bar>
  );
const press = async (name: string | RegExp) =>
  userEvent.click(screen.getByRole('button', { name }));

describe('Alarms', () => {
  it('lists each alarm with its days and what it plays, and switches it', async () => {
    show();
    expect(screen.getByText('Work')).toBeInTheDocument();
    expect(screen.getByText('Mon to Fri · Jazz')).toBeInTheDocument();
    await userEvent.click(screen.getByRole('switch', { name: 'Alarm 7:00' }));
    expect(api.putAlarm).toHaveBeenCalledWith({ ...work, enabled: false, timezone }, 'kitchen');
  });

  // An alarm waits for a clock set from the internet, and stayed silent without a word.
  it('says that no alarm rings while the speaker has no time yet', async () => {
    const off = { ...work, id: 'b', name: 'Late', time: '09:00', enabled: false };
    show(settingsFixture({ alarms: [work, off], clockSet: false }));
    const why = /^This speaker has no time from the internet yet\./u;
    expect(screen.getByRole('alert')).toHaveTextContent(why);
    // Under the alarm that is on, not under the one that is off.
    expect(screen.getAllByText('No time yet, will not ring')).toHaveLength(1);
    await press(/Work/u);
    expect(screen.getByRole('alert')).toHaveTextContent(why);
  });

  it.each([true, undefined])('says nothing about the time when the clock is %s', (clockSet) => {
    show(settingsFixture({ alarms: [work], ...(clockSet === undefined ? {} : { clockSet }) }));
    expect(screen.queryByRole('alert')).toBeNull();
    expect(screen.queryByText('No time yet, will not ring')).toBeNull();
  });

  it('adds an alarm in three steps', async () => {
    show(settingsFixture());
    await userEvent.click(
      must(screen.getAllByRole('button', { name: 'Add alarm' }).at(-1), 'Add alarm')
    );
    const hours = screen.getByRole('spinbutton', { name: 'Hours' });
    hours.focus();
    await userEvent.keyboard('{ArrowDown}');
    expect(hours).toHaveAttribute('aria-valuetext', '6');
    await userEvent.click(
      within(screen.getByRole('spinbutton', { name: 'Minutes' })).getByText('45')
    );
    await userEvent.click(screen.getByRole('checkbox', { name: 'Friday' }));
    await press('Next');
    expect(screen.getByRole('radio', { name: /Jazz/u })).toBeChecked();
    await userEvent.click(screen.getByRole('radio', { name: /News/u }));
    await press('Next');
    // The soft start and the name are folded away.
    expect(screen.queryByRole('switch', { name: /Start softly/u })).toBeNull();
    await press('Advanced');
    await userEvent.click(screen.getByRole('switch', { name: /Start softly/u }));
    await userEvent.type(screen.getByRole('textbox', { name: 'Name' }), 'Early');
    await press('Save');
    await waitFor(() =>
      expect(api.addAlarm).toHaveBeenCalledWith(
        {
          enabled: true,
          time: '06:45',
          days: [1, 2, 3, 4],
          slot: 3,
          volume: 20,
          fadeMinutes: 5,
          name: 'Early',
          timezone,
        },
        'kitchen'
      )
    );
    // Saved: the list again.
    expect(await screen.findByRole('heading', { name: 'Alarms' })).toBeInTheDocument();
  });

  it('goes back a step, and keeps what was chosen', async () => {
    show(settingsFixture());
    await userEvent.click(
      must(screen.getAllByRole('button', { name: 'Add alarm' }).at(-1), 'Add alarm')
    );
    await userEvent.click(screen.getByRole('checkbox', { name: 'Sunday' }));
    await press('Next');
    await press('Back');
    expect(screen.getByRole('checkbox', { name: 'Sunday' })).toBeChecked();
  });

  it('changes one thing about an alarm, and says why the speaker refused', async () => {
    vi.mocked(api.putAlarm).mockRejectedValueOnce(new Error('offline'));
    show();
    await press(/^7:00/u);
    await press(/^What/u);
    await userEvent.click(screen.getByRole('radio', { name: /News/u }));
    await press('Save');
    expect(await screen.findByRole('alert')).toBeInTheDocument();
    await press('Save');
    expect(api.putAlarm).toHaveBeenLastCalledWith({ ...work, slot: 3, timezone }, 'kitchen');
    expect(await screen.findByRole('button', { name: /^What/u })).toBeInTheDocument();
  });

  it('offers Spotify only where the speaker plays it', async () => {
    show();
    await press(/^7:00/u);
    await press(/^What/u);
    expect(screen.getByRole('button', { name: 'TuneIn' })).toBeInTheDocument();
    await waitFor(() => expect(spotifyStatus).toHaveBeenCalledWith('kitchen'));
    expect(screen.queryByRole('button', { name: 'Spotify' })).toBeNull();
  });

  it('wakes with the newest episode of a podcast, where the speaker has them', async () => {
    const feed = 'https://pod.example/feed';
    vi.mocked(getPodcasts).mockResolvedValue({
      shows: [{ feed, name: 'De Ochtend', updated: 1 }],
      progress: [],
    });
    show();
    await press(/^7:00/u);
    await press(/^What/u);
    await userEvent.click(await screen.findByRole('button', { name: 'Podcasts' }));
    await userEvent.click(await screen.findByRole('button', { name: /De Ochtend/u }));
    await press('Save');
    const { slot: _, ...rest } = work;
    const item = { source: 'PODCAST', name: 'De Ochtend', location: `new:${feed}`, art: '' };
    expect(api.putAlarm).toHaveBeenLastCalledWith({ ...rest, item, timezone }, 'kitchen');
  });

  it('deletes an alarm after asking', async () => {
    show();
    await press(/^7:00/u);
    await press('Delete alarm');
    expect(api.deleteAlarm).not.toHaveBeenCalled();
    await press('Remove');
    expect(api.deleteAlarm).toHaveBeenCalledWith('a', 'kitchen');
  });

  it('says why a delete was refused, on the alarm it left, and deletes once at a time', async () => {
    let refuse: (e: Error) => void = vi.fn();
    vi.mocked(api.deleteAlarm).mockReturnValueOnce(
      new Promise((_, reject) => {
        refuse = reject;
      })
    );
    show();
    await press(/^7:00/u);
    await press('Delete alarm');
    await press('Remove');
    expect(screen.getByRole('button', { name: 'Delete alarm' })).toBeDisabled();
    refuse(new Error('offline'));
    expect(await screen.findByRole('alert')).toHaveTextContent('Couldn’t save');
    expect(screen.getByRole('button', { name: 'Delete alarm' })).toBeInTheDocument();
  });

  it('only switches the one alarm of a speaker that holds no more', () => {
    const { alarms: _, ...old } = settingsFixture();
    show(old);
    expect(screen.queryByRole('button', { name: 'Add alarm' })).toBeNull();
    expect(screen.getByText('Update this speaker to add or change alarms.')).toBeInTheDocument();
    expect(screen.getByRole('switch', { name: 'Alarm 7:00' })).not.toBeChecked();
  });
});
