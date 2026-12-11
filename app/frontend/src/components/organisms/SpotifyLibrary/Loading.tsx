// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import type { ReactElement } from 'react';
import { Animated, StyleSheet, Text, View } from 'react-native';
import { ListLoading } from '../../molecules/SheetLoading';
import { useI18n } from '../../../lib/i18n';
import { useBreathe, useEnter } from '../../../ui/motion';
import { asDiv, bleed, color, gutter, radius, readerOnly } from '../../../ui/tokens';

const s = StyleSheet.create({
  hidden: { ...readerOnly },
  // As the page's Hero: the cover, its name and sub, and the play button under them.
  hero: { ...asDiv, flexDirection: 'row', alignItems: 'center', gap: 16, paddingVertical: 20 },
  cover: { width: 124, height: 124, flexShrink: 0, borderRadius: radius },
  text: { ...asDiv, flexGrow: 1, gap: 8, alignItems: 'flex-start' },
  title: { width: '70%', height: 16, borderRadius: 4 },
  sub: { width: '40%', height: 11, borderRadius: 4 },
  play: { width: 112, height: 44, marginTop: 8, borderRadius: radius },
  grey: { backgroundColor: color.surface3 },
  // As SheetGroup's grey bar, without its title.
  bar: { ...asDiv, height: 51, marginHorizontal: bleed, backgroundColor: color.sectionBar },
  // The rows edge to edge, as the tracks' rows.
  rows: { ...asDiv, marginHorizontal: bleed },
  barTitle: { width: 72, height: 11, marginTop: 20, marginLeft: gutter, borderRadius: 4 },
});

// A playlist, album or artist while it loads: grey in the shape of the page to come (its
// header, the tracks' bar and their rows), as the lists' own skeleton (ListLoading). A fast
// answer never shows it.
export function PageLoading(): ReactElement {
  const { t } = useI18n();
  const late = useEnter({ opacity: 0 }, 'base', 'ease', 250);
  const breathe = useBreathe(1800);
  return (
    <View role="status">
      <Text style={s.hidden}>{t('loading')}</Text>
      <Animated.View aria-hidden style={late}>
        <Animated.View style={breathe}>
          <View style={s.hero}>
            <View style={[s.cover, s.grey]} />
            <View style={s.text}>
              <View style={[s.title, s.grey]} />
              <View style={[s.sub, s.grey]} />
              <View style={[s.play, s.grey]} />
            </View>
          </View>
          <View style={s.bar}>
            <View style={[s.barTitle, s.grey]} />
          </View>
        </Animated.View>
      </Animated.View>
      <View aria-hidden style={s.rows}>
        <ListLoading rows={6} />
      </View>
    </View>
  );
}
