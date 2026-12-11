// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import type { ReactElement } from 'react';
import { StyleSheet, Text, View } from 'react-native';
import { Spinner } from '../../../atoms/Spinner';
import { asDiv, color, inheritFont } from '../../../../ui/tokens';

const s = StyleSheet.create({
  row: {
    ...asDiv,
    flexDirection: 'row',
    alignItems: 'center',
    gap: 10,
    paddingVertical: 15,
    paddingHorizontal: 16,
  },
  text: { ...inheritFont, color: color.ink2 },
});

// "Looking for networks…" with its spinner, while the speaker scans.
export function Searching({ children }: { readonly children: string }): ReactElement {
  return (
    <View role="status" style={s.row}>
      <Spinner />
      <Text style={s.text}>{children}</Text>
    </View>
  );
}
