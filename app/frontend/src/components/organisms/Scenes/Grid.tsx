// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import type { ReactElement } from 'react';
import { StyleSheet, useWindowDimensions, View } from 'react-native';
import { asDiv, color } from '../../../ui/tokens';
import { NAV_WIDTH, useNav } from '../../../ui/useNav';

const s = StyleSheet.create({
  grid: { ...asDiv, gap: 10, padding: 16, backgroundColor: color.surface },
  row: { ...asDiv, flexDirection: 'row', gap: 10 },
  cell: {
    ...asDiv,
    position: 'relative',
    flexDirection: 'column',
    flexGrow: 1,
    flexShrink: 1,
    flexBasis: '0%',
    minWidth: 0,
  },
});

// How wide a card wants to be, and from which size of the phone's letters two abreast no
// longer hold a line.
const CARD_WIDTH = 220;
const LARGE = 1.6;

// Two cards abreast on a phone and more where the page has room, fewer for large letters.
function useColumns(): number {
  const { width, fontScale } = useWindowDimensions();
  const nav = useNav();
  const page = nav === 'drawer' ? width : width - NAV_WIDTH[nav];
  const letters = Math.max(1, fontScale);
  return Math.max(letters < LARGE ? 2 : 1, Math.floor(page / (CARD_WIDTH * letters)));
}

// The cards in rows, each row as high as its highest card.
export function Grid({
  labelledBy,
  cards,
}: {
  // The heading that names the list; left out while there are only grey shapes.
  readonly labelledBy?: string;
  readonly cards: readonly ReactElement[];
}): ReactElement {
  const columns = useColumns();
  const rows = Array.from({ length: Math.ceil(cards.length / columns) }, (_, i) =>
    cards.slice(i * columns, (i + 1) * columns)
  );
  return (
    <View
      role={labelledBy === undefined ? undefined : 'list'}
      aria-labelledby={labelledBy}
      style={s.grid}
    >
      {rows.map((row) => (
        <View key={row[0]?.key} style={s.row}>
          {Array.from({ length: columns }, (_, i) => {
            const card = row[i];
            // An empty place keeps the last cards as wide as the ones above them.
            return card ? (
              <View
                key={card.key}
                role={labelledBy === undefined ? undefined : 'listitem'}
                style={s.cell}
              >
                {card}
              </View>
            ) : (
              <View key={`empty-${i}`} aria-hidden style={s.cell} />
            );
          })}
        </View>
      ))}
    </View>
  );
}
