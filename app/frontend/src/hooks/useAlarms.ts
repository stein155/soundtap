// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { useRef, useState } from 'react';
import { addAlarm, deleteAlarm, putAlarm, saveSettings } from '../lib/api';
import { alarmsOf, type AlarmHolder } from '../lib/alarms';
import type { WakeAlarm } from '../lib/types';
import { browserZone } from '../lib/zone';
import { refreshResource } from './speaker/store';

export interface Alarms {
  list: readonly WakeAlarm[];
  // Whether the speaker holds more than one; an older SoundTap does not.
  many: boolean;
  // Each rejects with the speaker's reason when it refuses.
  add: (alarm: WakeAlarm) => Promise<void>;
  change: (alarm: WakeAlarm) => Promise<void>;
  remove: (alarm: WakeAlarm) => Promise<void>;
}

const byTime = (a: WakeAlarm, b: WakeAlarm) => a.time.localeCompare(b.time);

// A speaker's alarms. A change shows at once and is the speaker's again when it answered: a
// refused one goes back to what the speaker has.
export function useAlarms(speaker: string, settings: AlarmHolder): Alarms {
  const { list, many } = alarmsOf(settings);
  const [shown, setShown] = useState<readonly WakeAlarm[] | null>(null);
  // Changes still on their way: the last one to end hands the list back to the speaker.
  const open = useRef(0);
  const current = shown ?? list;

  const write = async (next: readonly WakeAlarm[], request: () => Promise<unknown>) => {
    open.current += 1;
    setShown([...next].sort(byTime));
    try {
      await request();
    } finally {
      await refreshResource('settings', speaker);
      open.current -= 1;
      if (open.current === 0) setShown(null);
    }
  };
  // The time is read in the zone it was set in: a speaker's own clock is UTC.
  const zoned = <A extends object>(alarm: A) => {
    const timezone = browserZone();
    return timezone === undefined ? alarm : { ...alarm, timezone };
  };

  const add = async ({ id: _, ...alarm }: WakeAlarm) =>
    write(current, async () => addAlarm(zoned(alarm), speaker));
  const change = async (alarm: WakeAlarm) => {
    const next = current.map((old) => (old.id === alarm.id ? alarm : old));
    await write(next, async () => {
      if (many) return putAlarm(zoned(alarm), speaker);
      const { enabled, time, slot } = alarm;
      return saveSettings({ alarm: zoned({ enabled, time, slot }) }, speaker);
    });
  };
  // One being deleted stays until the speaker answers: its page goes with it, and a refusal
  // would have no page left to be said on.
  const remove = async ({ id }: WakeAlarm) =>
    write(current, async () => {
      await deleteAlarm(id, speaker);
      setShown((was) => was?.filter((alarm) => alarm.id !== id) ?? null);
    });
  return { list: current, many, add, change, remove };
}
