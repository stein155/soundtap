// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { useEffect, useState, type ReactElement } from 'react';
import { useAlarms } from '../../../../hooks/useAlarms';
import type { Preset } from '../../../../lib/types';
import { noTime, type AlarmHolder } from '../../../../lib/alarms';
import { refreshResource } from '../../../../hooks/speaker/store';
import { AddAlarm } from './AddAlarm';
import { EditAlarm } from './EditAlarm';
import { AlarmList } from './List';

export interface AlarmsProps {
  readonly speaker: string;
  // The speaker's name, over its alarms and in what a step says.
  readonly name: string;
  readonly settings: AlarmHolder;
  readonly presets: readonly (Preset | null)[];
  readonly onBack: () => void;
}

const LIST = { page: 'list' } as const;

// How often a speaker without the time is asked whether it has it by now.
const CLOCK_ASK_MS = 30_000;

// A speaker's alarms: the list, a new one in three steps, and one of them to change. They run
// on the speaker, so they go off with every phone asleep (ADR 0147). Each is saved on its own.
export function Alarms({ speaker, name, settings, presets, onBack }: AlarmsProps): ReactElement {
  const alarms = useAlarms(speaker, settings);
  // The list, a new alarm, or the one with this id.
  const [at, setAt] = useState<{ page: 'list' | 'add' } | { page: 'alarm'; id: string }>(LIST);
  const toList = () => setAt(LIST);
  // The speaker gets the time a while after it starts: asked again so the warning goes.
  const waits = noTime(settings);
  useEffect(() => {
    if (!waits) return undefined;
    const again = setInterval(() => {
      void refreshResource('settings', speaker);
    }, CLOCK_ASK_MS);
    return () => clearInterval(again);
  }, [waits, speaker]);
  const place = { speaker, name, presets };
  if (at.page === 'add') return <AddAlarm {...place} onAdd={alarms.add} onBack={toList} />;
  // One deleted from another phone meanwhile is gone here too: the list again.
  const alarm = at.page === 'alarm' ? alarms.list.find(({ id }) => id === at.id) : undefined;
  if (alarm)
    return (
      <EditAlarm
        {...place}
        alarm={alarm}
        noTime={waits}
        onChange={alarms.change}
        onDelete={async () => alarms.remove(alarm)}
        // A delete that ends after Back, with another page open by then, leaves that page be.
        onBack={() => setAt((was) => (was.page === 'alarm' && was.id === alarm.id ? LIST : was))}
      />
    );
  return (
    <AlarmList
      name={name}
      presets={presets}
      alarms={alarms}
      noTime={waits}
      onAdd={() => setAt({ page: 'add' })}
      onOpen={({ id }) => setAt({ page: 'alarm', id })}
      onBack={onBack}
    />
  );
}
