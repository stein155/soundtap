// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { useState, type ReactElement } from 'react';
import { Text, View } from 'react-native';
import { Button } from '../../../atoms/Button';
import { Hint } from '../../../atoms/Hint';
import { Icon } from '../../../atoms/Icon';
import { TextField } from '../../../atoms/TextField';
import { LabeledField } from '../../../molecules/LabeledField';
import { Frame } from '../../../molecules/SaveBar';
import { SetSwitch } from '../../../molecules/SetItem';
import { row } from '../../../molecules/SetItem/styles';
import { SetMenu } from '../../../molecules/SetMenu';
import { TimeWheel } from '../../../molecules/TimeWheel';
import { VolumeSlider } from '../../../molecules/VolumeSlider';
import { dayNames, SOFT_MINUTES } from '../../../../lib/alarms';
import { useI18n } from '../../../../lib/i18n';
import type { WakeAlarm } from '../../../../lib/types';
import { Tap } from '../../../../ui/Tap';
import { color } from '../../../../ui/tokens';
import { StepPanel } from '../Mqtt/parts';
import { a } from './look';
import type { Place } from './place';

export const STEPS = 3;
// The speaker keeps no more of a name.
const NAME_LENGTH = 64;

export interface StepProps extends Place {
  readonly alarm: WakeAlarm;
  readonly onChange: (alarm: WakeAlarm) => void;
  // Which step of a new alarm it is; left out where one there is changes.
  readonly step?: number;
  // The button under it, and why the speaker refused the last time it was pressed.
  readonly done: string;
  readonly onDone: () => void;
  readonly busy: boolean;
  readonly error: string;
}

export const useEyebrow = (step: number | undefined): string | undefined => {
  const { t } = useI18n();
  return step === undefined ? undefined : t('setupStep', { n: step, total: STEPS });
};

// What ends every step: the last refusal and the button.
export function StepEnd({
  done,
  onDone,
  busy,
  error,
  disabled = false,
}: Pick<StepProps, 'done' | 'onDone' | 'busy' | 'error'> & {
  readonly disabled?: boolean;
}): ReactElement {
  return (
    <>
      {error !== '' && (
        <Hint error role="alert">
          {error}
        </Hint>
      )}
      <Frame>
        <Button wide variant="stockholm" disabled={disabled || busy} busy={busy} onPress={onDone}>
          {done}
        </Button>
      </Frame>
    </>
  );
}

function Days({
  days,
  onChange,
}: {
  readonly days: readonly number[];
  readonly onChange: (days: number[]) => void;
}): ReactElement {
  const { t, lang } = useI18n();
  const whole = dayNames(lang, 'long');
  return (
    <View role="group" aria-label={t('alarmWhen')} style={a.days}>
      {dayNames(lang, 'short').map((name, i) => {
        const day = i + 1;
        const on = days.includes(day);
        const next = on ? days.filter((d) => d !== day) : [...days, day].sort((x, y) => x - y);
        return (
          <Tap
            key={day}
            role="checkbox"
            label={whole[i]}
            checked={on}
            onPress={() => onChange(next)}
            style={[a.day, on && a.dayOn]}
          >
            <Text numberOfLines={1} style={[a.dayText, on && a.dayTextOn]}>
              {name}
            </Text>
          </Tap>
        );
      })}
    </View>
  );
}

// When: the time, and the days it comes back on.
export function WhenStep({ alarm, onChange, step, ...end }: StepProps): ReactElement {
  const { t } = useI18n();
  return (
    <>
      <StepPanel eyebrow={useEyebrow(step)} title={t('alarmWhenTitle')} lead={t('alarmWhenLead')}>
        <TimeWheel value={alarm.time} onChange={(time) => onChange({ ...alarm, time })} />
        <Days days={alarm.days} onChange={(days) => onChange({ ...alarm, days })} />
      </StepPanel>
      <StepEnd {...end} />
    </>
  );
}

// What few alarms need, folded away: a soft start, and a name.
function Advanced({ alarm, onChange }: Pick<StepProps, 'alarm' | 'onChange'>): ReactElement {
  const { t } = useI18n();
  const [open, setOpen] = useState(false);
  const minutes = alarm.fadeMinutes ?? 0;
  const Chevron = open ? Icon.chevronUp : Icon.chevronDown;
  return (
    <SetMenu>
      <Tap
        expanded={open}
        onPress={() => setOpen(!open)}
        style={row.row}
        hoveredStyle={row.hovered}
      >
        <View style={row.text}>
          <Text style={[row.label, row.alone]}>{t('mqttAdvanced')}</Text>
        </View>
        <View aria-hidden style={row.chevron}>
          <Chevron width={18} height={18} style={{ display: 'block', color: color.ink3 }} />
        </View>
      </Tap>
      {open && (
        <SetSwitch
          label={t('alarmSoft')}
          desc={t('alarmSoftDesc', {
            minutes: minutes > 0 ? minutes : SOFT_MINUTES,
            n: alarm.volume ?? 0,
          })}
          on={minutes > 0}
          onToggle={() => onChange({ ...alarm, fadeMinutes: minutes > 0 ? 0 : SOFT_MINUTES })}
        />
      )}
      {open && (
        <View style={a.field}>
          <LabeledField id="alarm-name" label={t('name')}>
            <TextField
              id="alarm-name"
              value={alarm.name ?? ''}
              maxLength={NAME_LENGTH}
              placeholder={t('alarmNamePlaceholder')}
              onChangeText={(name) => onChange({ ...alarm, name })}
            />
          </LabeledField>
        </View>
      )}
    </SetMenu>
  );
}

// How loud, and what is folded away under it.
export function LoudStep({ alarm, onChange, step, name, ...end }: StepProps): ReactElement {
  const { t } = useI18n();
  return (
    <>
      <StepPanel
        eyebrow={useEyebrow(step)}
        title={t('alarmLoudTitle')}
        lead={t('alarmLoudLead', { name })}
      >
        <VolumeSlider
          showValue
          look="all"
          label={t('volume')}
          value={alarm.volume ?? 0}
          // At 0 the speaker would take its own volume: an alarm wakes with at least 1.
          onChange={(volume) => onChange({ ...alarm, volume: Math.max(1, volume) })}
        />
      </StepPanel>
      <Advanced alarm={alarm} onChange={onChange} />
      <StepEnd {...end} />
    </>
  );
}
