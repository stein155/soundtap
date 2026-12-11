// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import type { ReactElement } from 'react';
import { Animated, StyleSheet, Text, View } from 'react-native';
import { useI18n } from '../../../lib/i18n';
import { useBreathe, useEnter } from '../../../ui/motion';
import { color, radius, readerOnly } from '../../../ui/tokens';
import { r } from './look';

const s = StyleSheet.create({
  art: { width: 140, height: 140, borderRadius: radius, backgroundColor: color.surface3 },
  bar: { height: 11, marginTop: 12, borderRadius: 4, backgroundColor: color.surface3 },
  sub: { height: 10, marginTop: 8 },
  hidden: { ...readerOnly },
});

const WIDTHS = [
  ['78%', '46%'],
  ['62%', '38%'],
  ['84%', '50%'],
] as const;

// A rail while it loads: grey cards in the shape of the cards to come (design: "Home
// laden"). As the lists' skeleton, a fast answer never shows it; it breathes while it waits.
export function RailLoading({ cards = 3 }: { readonly cards?: number }): ReactElement {
  const { t } = useI18n();
  const late = useEnter({ opacity: 0 }, 'base', 'ease', 250);
  const breathe = useBreathe(1800);
  return (
    <View role="status">
      <Text style={s.hidden}>{t('loading')}</Text>
      <Animated.View aria-hidden style={late}>
        <Animated.View style={[r.railIn, breathe]}>
          {Array.from({ length: cards }, (_, i) => {
            const [a, b] = WIDTHS[i % WIDTHS.length] ?? WIDTHS[0];
            return (
              <View key={i} style={r.card}>
                <View style={s.art} />
                <View style={[s.bar, { width: a }]} />
                <View style={[s.bar, s.sub, { width: b }]} />
              </View>
            );
          })}
        </Animated.View>
      </Animated.View>
    </View>
  );
}
