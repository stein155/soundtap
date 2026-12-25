// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import type { TranslateFn } from './i18n';
import type { AlarmConfig, Preset, WakeAlarm } from './types';

const DAYS = [1, 2, 3, 4, 5, 6, 7] as const;
const WORKDAYS = [1, 2, 3, 4, 5];
// The id the page gives the one alarm of a speaker from before it could hold more.
const ONLY = '1';
// How many times the settings row names before it stops.
const ROW_TIMES = 3;
// How many days in a row read as "Mon to Wed" rather than one by one.
const RUN = 3;

// How loud a new alarm is.
export const NEW_VOLUME = 20;

// A new alarm as the first step shows it.
export const NEW_ALARM: WakeAlarm = {
  id: '',
  enabled: true,
  time: '07:00',
  days: WORKDAYS,
  volume: NEW_VOLUME,
};

// How many minutes a soft start takes.
export const SOFT_MINUTES = 5;

// What a speaker's settings say about its alarms; one on an older SoundTap has no list.
export interface AlarmHolder {
  readonly alarm: AlarmConfig;
  readonly alarms?: readonly WakeAlarm[];
  // false until the speaker has the time from the internet; one from before it said so
  // leaves it out.
  readonly clockSet?: boolean | undefined;
}

// No alarm goes off yet: the speaker says that its clock has not been set.
export const noTime = ({ clockSet }: Pick<AlarmHolder, 'clockSet'>): boolean => clockSet === false;

// A speaker's alarms, earliest first. One on a SoundTap from before the list has a single
// alarm, for every day; `many` is false there, and the page only switches it on and off.
export function alarmsOf(settings: AlarmHolder): { list: readonly WakeAlarm[]; many: boolean } {
  if (settings.alarms) return { list: settings.alarms, many: true };
  return { list: [{ ...settings.alarm, id: ONLY, days: [...DAYS] }], many: false };
}

// "07:00" as a clock says it: "7:00".
export const clockOf = (time: string): string => time.replace(/^0/u, '');

// The days of the week from Monday, in the page's language: "ma", or "maandag".
export function dayNames(lang: string, weekday: 'short' | 'long'): string[] {
  const format = new Intl.DateTimeFormat(lang, { weekday, timeZone: 'UTC' });
  // 1 January 2024 was a Monday.
  return DAYS.map((day) => format.format(Date.UTC(2024, 0, day)).replace(/\.$/u, ''));
}

// Which days an alarm goes off: "ma t/m vr", "za, zo", "elke dag", or once.
export function daysText(days: readonly number[], lang: string, t: TranslateFn): string {
  if (days.length === 0) return t('alarmOnce');
  if (days.length === DAYS.length) return t('alarmEveryDay');
  const names = dayNames(lang, 'short');
  const name = (day: number) => names[day - 1] ?? '';
  const runs: number[][] = [];
  for (const day of days) {
    const run = runs.at(-1);
    if (run?.at(-1) === day - 1) run.push(day);
    else runs.push([day]);
  }
  return runs
    .flatMap((run) =>
      run.length >= RUN
        ? [t('alarmDayRange', { from: name(run[0] ?? 0), to: name(run.at(-1) ?? 0) })]
        : run.map(name)
    )
    .join(', ');
}

// The preset an alarm on a preset plays: its own, or the first there is when that one is empty.
export const alarmPreset = (
  alarm: Pick<WakeAlarm, 'slot'>,
  presets: readonly (Preset | null)[]
): Preset | null => presets[(alarm.slot ?? 0) - 1] ?? presets.find(Boolean) ?? null;

// What an alarm plays, by name; with no preset left the speaker beeps.
export const alarmPlays = (
  alarm: WakeAlarm,
  presets: readonly (Preset | null)[],
  t: TranslateFn
): string => alarm.item?.name ?? alarmPreset(alarm, presets)?.name ?? t('alarmTone');

// The settings row: the times of the alarms that are on, or "Off". On a speaker without
// the time (noTime) it says that they will not ring.
export function alarmsSummary(alarms: readonly WakeAlarm[], t: TranslateFn, waits = false): string {
  const on = alarms.filter((alarm) => alarm.enabled).map((alarm) => clockOf(alarm.time));
  if (on.length === 0) return t('off');
  if (waits) return t('alarmNoTimeShort');
  return on.slice(0, ROW_TIMES).join(', ') + (on.length > ROW_TIMES ? '…' : '');
}
