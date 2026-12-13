// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import type { ReactElement } from 'react';
import { StyleSheet, Text, View } from 'react-native';
import { Tap } from '../../../ui/Tap';
import { asDiv, color, inheritFont, weight } from '../../../ui/tokens';

const MINUS = '−';
const PLUS = '+';

interface Props {
  readonly value: number;
  readonly onChange: (value: number) => void;
  readonly label: string;
  readonly min?: number;
  readonly max?: number;
  readonly step?: number;
}

const s = StyleSheet.create({
  box: { ...asDiv, flexDirection: 'row', alignItems: 'center', flexShrink: 0, gap: 4 },
  key: {
    ...asDiv,
    width: 44,
    height: 44,
    alignItems: 'center',
    justifyContent: 'center',
    borderRadius: 999,
  },
  pressed: { backgroundColor: color.press },
  glyph: { ...inheritFont, ...weight(600), fontSize: 22, lineHeight: 26, color: color.ink },
});

// A slider's keys for a remote: a D-pad cannot drag a knob, so − and + step the value, each
// press one focus stop. Only drawn on a TV (ui/tv.ts).
export function Stepper({
  value,
  onChange,
  label,
  min = 0,
  max = 100,
  step = 5,
}: Props): ReactElement {
  const to = (v: number) => () => {
    onChange(Math.max(min, Math.min(max, v)));
  };
  return (
    <View style={s.box}>
      <Tap label={`${label} −`} onPress={to(value - step)} style={s.key} pressedStyle={s.pressed}>
        <Text aria-hidden style={s.glyph}>
          {MINUS}
        </Text>
      </Tap>
      <Tap label={`${label} +`} onPress={to(value + step)} style={s.key} pressedStyle={s.pressed}>
        <Text aria-hidden style={s.glyph}>
          {PLUS}
        </Text>
      </Tap>
    </View>
  );
}
