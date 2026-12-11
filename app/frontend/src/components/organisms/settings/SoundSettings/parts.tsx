// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import type { ReactElement, ReactNode } from 'react';
import { StyleSheet, Text, View } from 'react-native';
import { asDiv, color, gutter, inheritFont, weight } from '../../../../ui/tokens';

const s = StyleSheet.create({
  card: { ...asDiv, paddingTop: 14, paddingHorizontal: gutter, paddingBottom: 16 },
  head: {
    ...asDiv,
    flexDirection: 'row',
    alignItems: 'baseline',
    justifyContent: 'space-between',
    marginBottom: 9,
  },
  name: { ...inheritFont, fontSize: 15, ...weight(600), color: color.ink },
  level: {
    ...inheritFont,
    fontSize: 15,
    ...weight(700),
    fontVariant: ['tabular-nums'],
    color: color.ink,
  },
  same: { color: color.ink3 },
  inset: { ...asDiv, flexDirection: 'row', marginHorizontal: 10 },
  scale: { ...asDiv, flexDirection: 'row', justifyContent: 'space-between', marginTop: 1 },
  end: { ...inheritFont, fontSize: 12, fontVariant: ['tabular-nums'], color: color.ink3 },
});

// One control of the Sound group, as a row of its group's card.
export function Card({ children }: { readonly children: ReactNode }): ReactElement {
  return <View style={s.card}>{children}</View>;
}

// Its name, and its level on the right.
export function Head({ children }: { readonly children: ReactNode }): ReactElement {
  return <View style={s.head}>{children}</View>;
}

export function Name({ children }: { readonly children: ReactNode }): ReactElement {
  return <Text style={s.name}>{children}</Text>;
}

// The current level; where `changed` is given, grey until it differs from the neutral
// value.
export function Level({
  changed,
  children,
}: {
  readonly changed?: boolean;
  readonly children: ReactNode;
}): ReactElement {
  return <Text style={[s.level, changed === false && s.same]}>{children}</Text>;
}

// The slider inset, so its knob stays inside the card at either end.
export function Inset({ children }: { readonly children: ReactNode }): ReactElement {
  return <View style={s.inset}>{children}</View>;
}

// The ends of a slider's range, under it.
export function Scale({
  low,
  high,
}: {
  readonly low: string;
  readonly high: string;
}): ReactElement {
  return (
    <View style={s.scale}>
      <Text style={s.end}>{low}</Text>
      <Text style={s.end}>{high}</Text>
    </View>
  );
}
