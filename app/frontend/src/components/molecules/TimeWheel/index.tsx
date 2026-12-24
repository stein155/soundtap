// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { useLayoutEffect, useRef, useState, type ReactElement } from 'react';
import { StyleSheet, View } from 'react-native';
import { useI18n } from '../../../lib/i18n';
import { asDiv, color, radius } from '../../../ui/tokens';
import { isTV } from '../../../ui/tv';
import { ITEM, Wheel } from './Wheel';

const HOURS = Array.from({ length: 24 }, (_, hour) => hour);
const MINUTE_STEP = 5;
const MINUTES = Array.from({ length: 60 / MINUTE_STEP }, (_, i) => i * MINUTE_STEP);

const s = StyleSheet.create({
  box: { ...asDiv, position: 'relative' },
  // The grey bar the chosen time stands on, halfway down the five numbers in view.
  bar: {
    position: 'absolute',
    left: 0,
    right: 0,
    top: 2 * ITEM,
    height: ITEM,
    borderRadius: radius,
    backgroundColor: color.surface2,
  },
  wheels: { ...asDiv, flexDirection: 'row', justifyContent: 'center', gap: 12 },
});

const two = (n: number): string => String(n).padStart(2, '0');

interface Props {
  // "HH:MM", 24-hour.
  readonly value: string;
  readonly onChange: (time: string) => void;
}

// A time of day on two wheels, the hours and the minutes in steps of five. A time set to the
// minute elsewhere keeps its own minute between them.
export function TimeWheel({ value, onChange }: Props): ReactElement {
  const { t } = useI18n();
  const [hour = 0, minute = 0] = value.split(':').map(Number);
  // The minutes it opened with: one that left the list would move the others under a finger.
  const [minutes] = useState(() =>
    MINUTES.includes(minute) ? MINUTES : [...MINUTES, minute].sort((a, b) => a - b)
  );
  // The time as last chosen: with both wheels spinning, one must not send the other's old number.
  const latest = useRef({ hour, minute });
  useLayoutEffect(() => {
    latest.current = { hour, minute };
  }, [hour, minute]);
  const choose = (part: Partial<{ hour: number; minute: number }>) => {
    latest.current = { ...latest.current, ...part };
    onChange(`${two(latest.current.hour)}:${two(latest.current.minute)}`);
  };
  return (
    <View style={s.box}>
      {!isTV() && <View aria-hidden style={s.bar} />}
      <View style={s.wheels}>
        <Wheel
          label={t('alarmHour')}
          values={HOURS}
          value={hour}
          format={String}
          onChange={(next) => choose({ hour: next })}
        />
        <Wheel
          label={t('alarmMinute')}
          values={minutes}
          value={minute}
          format={two}
          onChange={(next) => choose({ minute: next })}
        />
      </View>
    </View>
  );
}
