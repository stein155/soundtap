// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import type { ReactElement } from 'react';
import { Animated, StyleSheet, Text, View } from 'react-native';
import { Spinner } from '../../atoms/Spinner';
import { useI18n } from '../../../lib/i18n';
import { useBreathe, useEnter } from '../../../ui/motion';
import { asDiv, asInlineBlock, color, radius, readerOnly } from '../../../ui/tokens';

const s = StyleSheet.create({
  centred: { ...asDiv, paddingVertical: 60, paddingHorizontal: 20, alignItems: 'center' },
  late: { ...asInlineBlock },
  hidden: { ...readerOnly },
  row: {
    ...asDiv,
    flexDirection: 'row',
    alignItems: 'center',
    gap: 14,
    minHeight: 64,
    paddingVertical: 10,
    paddingHorizontal: 16,
    backgroundColor: color.surface,
  },
  line: { borderTopWidth: 1, borderStyle: 'solid', borderColor: color.border },
  tile: { width: 44, height: 44, borderRadius: radius, backgroundColor: color.surface3 },
  text: { ...asDiv, flexGrow: 1, gap: 8 },
  bar: { height: 12, borderRadius: 4, backgroundColor: color.surface3 },
  sub: { height: 10 },
});

const BREATHE_MS = 1800;
// The widths of the rows' two lines, so the list does not look printed.
const WIDTHS: readonly (readonly [string, string])[] = [
  ['58%', '34%'],
  ['44%', '28%'],
  ['66%', '40%'],
  ['50%', '30%'],
];

// A list while it loads: grey rows in the shape of the rows to come, as on the design's
// "Lijst laden". As SheetLoading, a fast answer never shows them.
export function ListLoading({ rows = 7 }: { readonly rows?: number }): ReactElement {
  const { t } = useI18n();
  const late = useEnter({ opacity: 0 }, 'base', 'ease', 250);
  const breathe = useBreathe(BREATHE_MS);
  return (
    <View role="status">
      <Text style={s.hidden}>{t('loading')}</Text>
      <Animated.View aria-hidden style={late}>
        <Animated.View style={breathe}>
          {Array.from({ length: rows }, (_, i) => {
            const [a, b] = WIDTHS[i % WIDTHS.length] ?? ['50%', '30%'];
            return (
              <View key={i} style={[s.row, i > 0 && s.line]}>
                <View style={s.tile} />
                <View style={s.text}>
                  <View style={[s.bar, { width: a }]} />
                  <View style={[s.bar, s.sub, { width: b }]} />
                </View>
              </View>
            );
          })}
        </Animated.View>
      </Animated.View>
    </View>
  );
}

// A sheet's list while it loads. A fast answer never shows the ring: it waits 250 ms, then
// fades in as Stockholm's loader. Less motion asked for keeps the wait and drops the fade.
// The spinner is decoration; a screen reader hears "Loading…".
export function SheetLoading(): ReactElement {
  const { t } = useI18n();
  const late = useEnter({ opacity: 0 }, 'base', 'ease', 250);
  return (
    <View style={s.centred}>
      <View role="status">
        <Animated.View style={[s.late, late]}>
          <Spinner big />
        </Animated.View>
        <Text style={s.hidden}>{t('loading')}</Text>
      </View>
    </View>
  );
}
