// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { act, renderHook } from '@testing-library/react';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import type { AlarmHolder } from '../lib/alarms';
import * as api from '../lib/api';
import type { WakeAlarm } from '../lib/types';
import { settingsFixture } from '../test/settings';
import { useAlarms } from './useAlarms';

vi.mock('../lib/api');

const timezone = new Intl.DateTimeFormat().resolvedOptions().timeZone;
const work: WakeAlarm = { id: 'a', enabled: true, time: '07:00', days: [1], slot: 1 };
const late: WakeAlarm = { id: 'b', enabled: true, time: '09:00', days: [], slot: 2 };

beforeEach(() => {
  vi.resetAllMocks();
  vi.mocked(api.getSettings).mockResolvedValue(settingsFixture());
});

const show = (settings: AlarmHolder = settingsFixture({ alarms: [work, late] })) =>
  renderHook(() => useAlarms('kitchen', settings)).result;

describe('useAlarms', () => {
  // The speaker names a new alarm itself; its own clock is UTC, so the zone goes along.
  it('adds an alarm in the zone of the browser, without an id', async () => {
    const alarms = show();
    await act(async () => alarms.current.add({ ...late, id: '' }));
    const { id: _, ...sent } = late;
    expect(api.addAlarm).toHaveBeenCalledWith({ ...sent, timezone }, 'kitchen');
  });

  it('shows a change at once, in the order of the times', async () => {
    let answer: () => void = vi.fn();
    vi.mocked(api.putAlarm).mockReturnValue(
      new Promise<void>((resolve) => {
        answer = resolve;
      })
    );
    const alarms = show();
    const earlier = { ...late, time: '06:00' };
    let sent: Promise<void> | undefined;
    act(() => {
      sent = alarms.current.change(earlier);
    });
    expect(alarms.current.list).toEqual([earlier, work]);
    expect(api.putAlarm).toHaveBeenCalledWith({ ...earlier, timezone }, 'kitchen');
    await act(async () => {
      answer();
      await sent;
    });
  });

  it('goes back to what the speaker has when it refuses', async () => {
    vi.mocked(api.deleteAlarm).mockRejectedValue(new Error('no'));
    const alarms = show();
    await act(async () => {
      await expect(alarms.current.remove(work)).rejects.toThrow('no');
    });
    expect(alarms.current.list).toEqual([work, late]);
  });

  it('switches the one alarm of an older speaker through its settings', async () => {
    const { alarms: _, ...old } = settingsFixture({
      alarm: { enabled: false, time: '07:00', slot: 1 },
    });
    const alarms = show(old);
    expect(alarms.current.many).toBe(false);
    const [only] = alarms.current.list;
    if (!only) throw new Error('no alarm');
    await act(async () => alarms.current.change({ ...only, enabled: true }));
    expect(api.saveSettings).toHaveBeenCalledWith(
      { alarm: { enabled: true, time: '07:00', slot: 1, timezone } },
      'kitchen'
    );
  });
});
