// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import type { ReactElement } from 'react';
import { StyleSheet, Text, View } from 'react-native';
import { Slider } from '../../atoms/Slider';
import { useI18n } from '../../../lib/i18n';
import { asDiv, color, inheritFont } from '../../../ui/tokens';
import { sp } from '../SpeakersSheet/look';

// The furthest an output's delay goes either way, the leader's own limit.
const MAX_DELAY_MS = 1000;
const signed = (ms: number) => `${ms > 0 ? '+' : ''}${ms} ms`;

const s = StyleSheet.create({
  delay: { paddingBottom: 12 },
  delayHead: { ...asDiv, flexDirection: 'row', justifyContent: 'space-between' },
  delayText: { ...inheritFont, fontSize: 12, color: color.ink3 },
});

// How much later than the leader an output plays, under its volume.
export function Delay({
  name,
  ms,
  onChange,
}: {
  readonly name: string;
  readonly ms: number;
  readonly onChange: (ms: number) => void;
}): ReactElement {
  const { t } = useI18n();
  return (
    <View style={[sp.vol, s.delay]}>
      <View style={s.delayHead}>
        <Text style={s.delayText}>{t('outputDelay')}</Text>
        <Text style={s.delayText}>{signed(ms)}</Text>
      </View>
      <Slider
        value={ms}
        onChange={onChange}
        label={t('outputDelayOf', { name })}
        min={-MAX_DELAY_MS}
        max={MAX_DELAY_MS}
        step={10}
        origin={0}
        valueText={signed(ms)}
      />
    </View>
  );
}
