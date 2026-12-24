// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import type { ReactElement } from 'react';
import { Animated, StyleSheet, Text, View } from 'react-native';
import { SectionRow } from '../../molecules/Rail';
import { useI18n } from '../../../lib/i18n';
import { useBreathe, useEnter } from '../../../ui/motion';
import { color, readerOnly } from '../../../ui/tokens';
import { Grid } from './Grid';

const s = StyleSheet.create({
  card: { minHeight: 148, flexGrow: 1, borderRadius: 10, backgroundColor: color.surface3 },
  hidden: { ...readerOnly },
});

// The scenes on Home until the speaker has answered: their heading over grey cards, so what
// is below them stays where it is. As the other skeletons, a fast answer never shows them.
export function ScenesLoading({ cards = 2 }: { readonly cards?: number }): ReactElement {
  const { t } = useI18n();
  const late = useEnter({ opacity: 0 }, 'base', 'ease', 250);
  const breathe = useBreathe(1800);
  return (
    <View role="region" aria-labelledby="home-scenes">
      <SectionRow id="home-scenes" title={t('scenes')} />
      <View role="status">
        <Text style={s.hidden}>{t('loading')}</Text>
        <Animated.View aria-hidden style={late}>
          <Animated.View style={breathe}>
            <Grid
              cards={Array.from({ length: cards }, (_, i) => (
                <View key={i} style={s.card} />
              ))}
            />
          </Animated.View>
        </Animated.View>
      </View>
    </View>
  );
}
