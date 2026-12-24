// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import type { ReactElement, ReactNode } from 'react';
import { StyleSheet, Text, View } from 'react-native';
import { Icon, type IconName } from '../../../atoms/Icon';
import { asDiv, color, gutter, inheritFont, wrapAnywhere } from '../../../../ui/tokens';

// What is connected now: the green of a lamp that is on, as the MQTT page's broker row.
export const LIVE = '#2f9e5b';

const s = StyleSheet.create({
  row: {
    ...asDiv,
    minHeight: 52,
    flexDirection: 'row',
    alignItems: 'center',
    gap: 14,
    paddingVertical: 4,
    paddingHorizontal: gutter,
  },
  name: {
    ...inheritFont,
    ...wrapAnywhere,
    flexGrow: 1,
    flexShrink: 1,
    flexBasis: '0%',
    minWidth: 0,
    fontSize: 15,
    color: color.ink,
  },
  forget: { ...asDiv, flexShrink: 0 },
  tile: {
    ...asDiv,
    flexShrink: 0,
    alignItems: 'center',
    justifyContent: 'center',
    borderRadius: 7,
    backgroundColor: color.surface2,
  },
  round: { borderRadius: 999 },
  dot: { width: 8, height: 8, flexShrink: 0, borderRadius: 999 },
});

// One line of a card: a name and what goes with it on the right, as the settings rows
// draw it. The paired apps' page draws its rows with these too.
export function Row({ children }: { readonly children: ReactNode }): ReactElement {
  return <View style={s.row}>{children}</View>;
}

export function Name({ children }: { readonly children: ReactNode }): ReactElement {
  return <Text style={s.name}>{children}</Text>;
}

export function Forget({ children }: { readonly children: ReactNode }): ReactElement {
  return <View style={s.forget}>{children}</View>;
}

// A glyph on the grey square the design gives a thing of its own (the speaker's radio, a
// paired phone): `size` is the square's side.
export function Tile({
  icon,
  size,
  round = false,
}: {
  readonly icon: IconName;
  readonly size: number;
  // On a disc instead: what a page is about, at its top.
  readonly round?: boolean;
}): ReactElement {
  const Glyph = Icon[icon];
  const glyph = Math.round(size / 2);
  return (
    <View aria-hidden style={[s.tile, round && s.round, { width: size, height: size }]}>
      <Glyph
        width={glyph}
        height={glyph}
        strokeWidth={1.8}
        style={{ display: 'block', color: color.ink }}
      />
    </View>
  );
}

// A plain round dot before a state ("Connected", "Findable").
export function Dot({ colour }: { readonly colour: string }): ReactElement {
  return <View aria-hidden style={[s.dot, { backgroundColor: colour }]} />;
}
