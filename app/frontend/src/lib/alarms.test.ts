// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { beforeAll, describe, expect, it } from 'vitest';
import { alarmPlays, alarmsOf, alarmsSummary, dayNames, daysText } from './alarms';
import { loadLanguage, makeT, type TranslateFn } from './i18n';
import type { Preset, WakeAlarm } from './types';

let t: TranslateFn;
beforeAll(async () => {
  await loadLanguage('nl');
  t = makeT('nl');
});
const preset: Preset = { slot: 2, name: 'NPO Radio 2', tuneInId: 's9483', location: '', logo: '' };
const alarm: WakeAlarm = { id: 'a', enabled: true, time: '07:00', days: [1], slot: 2 };

describe('alarmsOf', () => {
  it('gives the speaker’s list', () => {
    expect(
      alarmsOf({ alarm: { enabled: false, time: '07:00', slot: 1 }, alarms: [alarm] })
    ).toEqual({ list: [alarm], many: true });
  });

  // A speaker on an older SoundTap sends its single alarm only.
  it('gives the one alarm of an older speaker, for every day', () => {
    const { list, many } = alarmsOf({ alarm: { enabled: true, time: '06:30', slot: 3 } });
    expect(many).toBe(false);
    expect(list).toEqual([
      { id: '1', enabled: true, time: '06:30', slot: 3, days: [1, 2, 3, 4, 5, 6, 7] },
    ]);
  });
});

describe('daysText', () => {
  it.each([
    [[], 'één keer'],
    [[1, 2, 3, 4, 5, 6, 7], 'elke dag'],
    [[1, 2, 3, 4, 5], 'ma t/m vr'],
    [[6, 7], 'za, zo'],
    [[1, 3, 4, 5, 7], 'ma, wo t/m vr, zo'],
  ])('says %j as %s', (days, text) => {
    expect(daysText(days, 'nl', t)).toBe(text);
  });

  it('names the days from Monday', () => {
    expect(dayNames('en', 'long')[0]).toBe('Monday');
    expect(dayNames('de', 'short')).toEqual(['Mo', 'Di', 'Mi', 'Do', 'Fr', 'Sa', 'So']);
  });
});

describe('alarmPlays', () => {
  it('names the preset, or the first there is when that one is empty', () => {
    expect(alarmPlays(alarm, [null, preset], t)).toBe('NPO Radio 2');
    expect(alarmPlays({ ...alarm, slot: 5 }, [null, preset], t)).toBe('NPO Radio 2');
  });

  // An alarm still rings with no preset left.
  it('says the tone wakes when no preset is left', () => {
    expect(alarmPlays(alarm, [null, null], t)).toBe('pieptoon');
  });

  it('names what an alarm plays on no preset', () => {
    const item = { source: 'TUNEIN', name: 'Jazz', location: 's5', art: '' };
    expect(alarmPlays({ ...alarm, item }, [null, preset], t)).toBe('Jazz');
  });
});

describe('alarmsSummary', () => {
  const at = (time: string, enabled = true): WakeAlarm => ({ ...alarm, time, enabled });

  it('names the alarms that are on', () => {
    expect(alarmsSummary([at('07:00'), at('08:00', false), at('10:15')], t)).toBe('7:00, 10:15');
    expect(alarmsSummary([at('07:00', false)], t)).toBe('Uit');
  });

  // Until the speaker has the time, no alarm goes off: the row says that, not the times.
  it('says that nothing rings on a speaker without the time', () => {
    expect(alarmsSummary([at('07:00'), at('08:00', false)], t, true)).toBe(
      'Nog geen tijd, gaat niet af'
    );
    expect(alarmsSummary([at('07:00', false)], t, true)).toBe('Uit');
  });

  it('stops after three', () => {
    expect(
      alarmsSummary(
        ['06:00', '07:00', '08:00', '09:00'].map((x) => at(x)),
        t
      )
    ).toBe('6:00, 7:00, 8:00…');
  });
});
