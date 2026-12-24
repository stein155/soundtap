// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import type { ReactNode, ReactElement } from 'react';
import { StyleSheet, Text, View } from 'react-native';
import { asDiv, bleed, color, gutter, inheritFont, weight } from '../../../ui/tokens';
import { RowList } from '../SetMenu';

const s = StyleSheet.create({
  // Groups stack as the design's sections do: the next bar right under the last row.
  group: { ...asDiv },
  // Stockholm's section bar: grey, edge to edge.
  head: {
    ...asDiv,
    flexDirection: 'row',
    alignItems: 'center',
    justifyContent: 'space-between',
    minHeight: 51,
    marginHorizontal: bleed,
    paddingVertical: 4,
    paddingHorizontal: gutter,
    backgroundColor: color.sectionBar,
  },
  title: {
    ...inheritFont,
    fontSize: 13,
    ...weight(700),
    letterSpacing: 0.5,
    color: color.ink2,
  },
  rows: { ...asDiv, flexDirection: 'column' },
});

// A group of rows in a sheet, with a title when it has one.
export function SheetGroup({
  title,
  children,
}: {
  readonly title?: string;
  readonly children: ReactNode;
}): ReactElement {
  return (
    <View style={s.group}>
      {title !== undefined && title !== '' && (
        <View style={s.head}>
          <Text role="heading" aria-level={2} style={s.title}>
            {title}
          </Text>
        </View>
      )}
      <View style={s.rows}>
        <RowList>{children}</RowList>
      </View>
    </View>
  );
}
