// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { Suspense, useRef, useState, type ReactElement } from 'react';
import { Text, View } from 'react-native';
import { Icon } from '../../atoms/Icon';
import { useMinutesLeft } from '../../../hooks/useMinutesLeft';
import { useI18n } from '../../../lib/i18n';
import { measure, type Box, type Measured } from '../../../ui/measure';
import { Tap } from '../../../ui/Tap';
import { color } from '../../../ui/tokens';
import { sl } from './look';
import { SleepChoices } from './loadMenu';

interface Props {
  // The running timer's length and end (ms since epoch), or null when none runs.
  readonly timer: { minutes: number; endsAt: number } | null;
  readonly onChange: (minutes: number) => void;
  // Drawn on a dark picture (now playing) instead of a card.
  readonly light?: boolean | undefined;
}

const glyph = (size: number, c: string) =>
  ({ width: size, height: size, style: { display: 'block', color: c, flexShrink: 0 } }) as const;

// What the button says: on now playing a chip, "Sleep timer off" or the time left with a
// chevron to the menu above it; on a card a row with its value on the right.
function TriggerText({
  light,
  left,
}: {
  readonly light: boolean;
  readonly left: number | null;
}): ReactElement {
  const { t } = useI18n();
  const text = light ? sl.chipText : sl.rowText;
  const ink = light ? '#fff' : color.ink3;
  if (light && left === null) return <Text style={text}>{t('sleepTimerOff')}</Text>;
  return (
    <>
      <Text style={[text, !light && sl.grow]}>{t('sleepTimer')}</Text>
      <Text style={[text, light && sl.soft]}>
        {left === null ? t('off') : t('sleepMinutes', { n: left })}
      </Text>
      {light ? <Icon.chevronUp {...glyph(14, ink)} /> : <Icon.chevron {...glyph(14, ink)} />}
    </>
  );
}

// The sleep timer as a button: its label, how long is left, and a menu of lengths, the
// chosen one ticked.
export function SleepMenu({ timer, onChange, light = false }: Props): ReactElement {
  const left = useMinutesLeft(timer?.endsAt ?? null);
  const trigger = useRef<Measured>(null);
  const [at, setAt] = useState<Box | null>(null);
  // The menu's code comes with its first opening, and stays mounted from then on.
  const [used, setUsed] = useState(false);
  const open = () => {
    setUsed(true);
    measure(trigger.current, setAt);
  };
  return (
    <View ref={trigger} style={light ? null : { width: '100%' }}>
      <Tap
        // No label: its name is what it shows, the time left too.
        popup="menu"
        expanded={at !== null}
        onPress={open}
        style={[light ? sl.chip : sl.row, light && at !== null && sl.chipOpen]}
      >
        {light && <View style={sl.reach} />}
        <Icon.moon {...glyph(light ? 16 : 18, light ? '#fff' : color.ink3)} />
        <TriggerText light={light} left={timer ? left : null} />
      </Tap>
      {used && (
        <Suspense fallback={null}>
          <SleepChoices
            at={at}
            start={light}
            selected={timer?.minutes ?? 0}
            trigger={trigger}
            onClose={() => setAt(null)}
            onChange={onChange}
          />
        </Suspense>
      )}
    </View>
  );
}
