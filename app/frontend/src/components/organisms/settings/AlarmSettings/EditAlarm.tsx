// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { useState, type ReactElement } from 'react';
import { Text, View } from 'react-native';
import { Hint } from '../../../atoms/Hint';
import { SubPage } from '../../../molecules/Accordion';
import { ConfirmAction } from '../../../molecules/ConfirmAction';
import { Frame } from '../../../molecules/SaveBar';
import { SetItem } from '../../../molecules/SetItem';
import { SetMenu } from '../../../molecules/SetMenu';
import { alarmPlays, clockOf, daysText, NEW_VOLUME } from '../../../../lib/alarms';
import { useI18n } from '../../../../lib/i18n';
import type { WakeAlarm } from '../../../../lib/types';
import { a } from './look';
import type { Place } from './place';
import { LoudStep, WhenStep } from './steps';
import { useRun } from '../../../../hooks/useRun';
import { WhatStep } from './WhatStep';

const PARTS = {
  when: { title: 'alarmWhen', Page: WhenStep },
  what: { title: 'alarmWhat', Page: WhatStep },
  loud: { title: 'alarmLoud', Page: LoudStep },
} as const;
type Part = keyof typeof PARTS;

// At 0, or with none, an alarm takes the volume the speaker is at.
const ownVolume = ({ volume = 0 }: WakeAlarm): boolean => volume === 0;

interface Props extends Place {
  readonly alarm: WakeAlarm;
  // The speaker has no time yet: the alarm will not ring until it has.
  readonly noTime: boolean;
  readonly onChange: (alarm: WakeAlarm) => Promise<void>;
  readonly onDelete: () => Promise<void>;
  readonly onBack: () => void;
}

// One of the three questions for an alarm there is, with its own Save. Back leaves the alarm
// as it was.
function ChangePart({
  part,
  alarm: stored,
  onChange,
  onBack,
  ...place
}: Omit<Props, 'onDelete' | 'noTime'> & { readonly part: Part }): ReactElement {
  const { t } = useI18n();
  const { busy, error, run } = useRun();
  // At the speaker's own volume the slider starts at a new alarm's, and Save sets what it shows.
  const [alarm, setAlarm] = useState<WakeAlarm>(() =>
    part === 'loud' && ownVolume(stored) ? { ...stored, volume: NEW_VOLUME } : stored
  );
  const { title, Page } = PARTS[part];
  return (
    <SubPage open onBack={onBack} title={t(title)}>
      <Page
        {...place}
        alarm={alarm}
        onChange={setAlarm}
        error={error}
        busy={busy}
        done={t('save')}
        onDone={() => run(async () => onChange(alarm), onBack)}
      />
    </SubPage>
  );
}

// One alarm: its time and name, the three things to change about it, and the way to delete it.
export function EditAlarm({ onDelete, onBack, noTime, ...props }: Props): ReactElement {
  const { t, lang } = useI18n();
  const { busy, error, run } = useRun();
  const [part, setPart] = useState<Part | null>(null);
  const { alarm, presets, name } = props;
  if (part) return <ChangePart {...props} part={part} onBack={() => setPart(null)} />;
  const time = clockOf(alarm.time);
  return (
    <SubPage open onBack={onBack} title={t('page_alarm')}>
      <SetMenu>
        <View style={a.head}>
          <Text style={[a.time, a.big]}>{time}</Text>
          {Boolean(alarm.name) && <Text style={a.sub}>{alarm.name}</Text>}
        </View>
      </SetMenu>
      <SetMenu title={t('alarmChange')}>
        <SetItem
          icon="alarm"
          label={t('alarmWhen')}
          desc={`${time} · ${daysText(alarm.days, lang, t)}`}
          onPress={() => setPart('when')}
        />
        <SetItem
          icon="radio"
          label={t('alarmWhat')}
          desc={alarmPlays(alarm, presets, t)}
          onPress={() => setPart('what')}
        />
        <SetItem
          icon="volume"
          label={t('alarmLoud')}
          desc={
            ownVolume(alarm) ? t('alarmOwnVolume') : t('volumeNumber', { n: alarm.volume ?? 0 })
          }
          onPress={() => setPart('loud')}
        />
      </SetMenu>
      {noTime && (
        <Hint error role="alert">
          {t('alarmNoTime')}
        </Hint>
      )}
      {error !== '' && (
        <Hint error role="alert">
          {error}
        </Hint>
      )}
      <Frame>
        <ConfirmAction
          destructive
          label={t('alarmDelete')}
          warning={t('alarmDeleteBody', { time, name })}
          confirmLabel={t('remove')}
          disabled={busy}
          onConfirm={() => run(onDelete, onBack)}
        />
      </Frame>
    </SubPage>
  );
}
