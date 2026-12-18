// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import type { ReactElement } from 'react';
import { Animated, StyleSheet, Text, View } from 'react-native';
import { Spinner } from '../../atoms/Spinner';
import { useI18n } from '../../../lib/i18n';
import { useBreathe, useEnter } from '../../../ui/motion';
import { asDiv, asInlineBlock, bleed, color, gutter, radius, readerOnly } from '../../../ui/tokens';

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
  // Edge to edge through the page's gutter, as the rows to come (ListRow).
  edge: { marginHorizontal: bleed },
  line: { borderTopWidth: 1, borderStyle: 'solid', borderColor: color.border },
  tile: { width: 44, height: 44, borderRadius: radius, backgroundColor: color.surface3 },
  text: { ...asDiv, flexGrow: 1, gap: 8 },
  bar: { height: 12, borderRadius: 4, backgroundColor: color.surface3 },
  sub: { height: 10 },
  // A settings page's shapes (SettingsLoading): the speaker at the top on white, a group's
  // grey bar with its title, its rows on white with a hairline between them.
  hero: {
    ...asDiv,
    flexDirection: 'row',
    alignItems: 'center',
    gap: 14,
    marginHorizontal: bleed,
    paddingTop: 4,
    paddingHorizontal: gutter,
    paddingBottom: 20,
    backgroundColor: color.surface,
  },
  disc: { width: 72, height: 72, borderRadius: 999, backgroundColor: color.surface3 },
  name: { height: 18, width: '50%', borderRadius: 4, backgroundColor: color.surface3 },
  groupBar: {
    ...asDiv,
    justifyContent: 'center',
    height: 51,
    marginHorizontal: bleed,
    paddingHorizontal: gutter,
    backgroundColor: color.sectionBar,
  },
  barTitle: { width: 72, height: 11, borderRadius: 4, backgroundColor: color.surface3 },
  rows: { ...asDiv, marginHorizontal: bleed, backgroundColor: color.surface },
  setRow: {
    ...asDiv,
    flexDirection: 'row',
    alignItems: 'center',
    gap: 14,
    minHeight: 52,
    paddingVertical: 10,
    paddingHorizontal: gutter,
  },
  glyph: { width: 22, height: 22, borderRadius: 4, backgroundColor: color.surface3 },
  // A bar's shapes (BarLoading), on the grey of the bar that asks for something to play.
  barRow: {
    ...asDiv,
    flexDirection: 'row',
    alignItems: 'center',
    gap: 12,
    height: 64,
    width: '100%',
    paddingLeft: 16,
    paddingRight: 12,
    backgroundColor: color.surface2,
  },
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
// "Lijst laden". As SheetLoading, a fast answer never shows them. Edge to edge, unless what
// holds them is already (bleed false).
export function ListLoading({
  rows = 7,
  bleed: edge = true,
}: {
  readonly rows?: number;
  readonly bleed?: boolean;
}): ReactElement {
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
              <View key={i} style={[s.row, edge && s.edge, i > 0 && s.line]}>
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

// The widths of a settings row's label, so the rows do not look printed.
const LABELS = ['38%', '24%', '30%', '44%', '28%'];
const ONE_GROUP: readonly number[] = [4];

// A settings page while the speaker has not answered yet: grey in the shape of the page to
// come (the speaker at its top, its groups' bars and rows), as the lists' own skeleton. A
// fast answer never shows it. `groups` holds how many rows each group has; `titled` whether
// the groups have their grey bar.
export function SettingsLoading({
  hero = false,
  groups = ONE_GROUP,
  titled = true,
}: {
  readonly hero?: boolean;
  readonly groups?: readonly number[];
  readonly titled?: boolean;
}): ReactElement {
  const { t } = useI18n();
  const late = useEnter({ opacity: 0 }, 'base', 'ease', 250);
  const breathe = useBreathe(BREATHE_MS);
  return (
    <View role="status">
      <Text style={s.hidden}>{t('loading')}</Text>
      <Animated.View aria-hidden style={late}>
        <Animated.View style={breathe}>
          {hero && (
            <View style={s.hero}>
              <View style={s.disc} />
              <View style={s.text}>
                <View style={s.name} />
                <View style={[s.bar, s.sub, { width: '30%' }]} />
              </View>
            </View>
          )}
          {Array.from({ length: groups.length }, (_group, g) => (
            <View key={g}>
              {titled && (
                <View style={s.groupBar}>
                  <View style={s.barTitle} />
                </View>
              )}
              <View style={s.rows}>
                {Array.from({ length: groups[g] ?? 0 }, (_row, i) => (
                  <View key={i} style={[s.setRow, i > 0 && s.line]}>
                    <View style={s.glyph} />
                    <View style={[s.bar, { width: LABELS[(g * 2 + i) % LABELS.length] }]} />
                  </View>
                ))}
              </View>
            </View>
          ))}
        </Animated.View>
      </Animated.View>
    </View>
  );
}

// The docked player while the speaker's first answer is on its way (a room just picked):
// the bar's shapes in grey, breathing as the lists' skeletons, rather than what was seen of
// the speaker before, or an invitation to play something on a speaker that may be playing.
export function BarLoading(): ReactElement {
  const { t } = useI18n();
  const breathe = useBreathe(BREATHE_MS);
  return (
    <View role="status" style={s.barRow}>
      <Text style={s.hidden}>{t('loading')}</Text>
      <Animated.View aria-hidden style={[s.tile, breathe]} />
      <Animated.View aria-hidden style={[s.text, breathe]}>
        <View style={[s.bar, { width: '55%' }]} />
        <View style={[s.bar, s.sub, { width: '35%' }]} />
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
