// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { useState, type ReactElement, type ReactNode } from 'react';
import { StyleSheet, View } from 'react-native';

export const TIMES_H = 22;
// Too short for a picture worth seeing (a phone on its side): left out.
const SMALLEST = 96;

const s = StyleSheet.create({
  box: {
    flexGrow: 1,
    flexShrink: 1,
    flexBasis: 0,
    minHeight: 0,
    maxHeight: 310 + TIMES_H,
    marginBottom: 16,
  },
  inner: { marginHorizontal: 'auto' },
});

// The app's CoverBox: the box is measured, and the artwork takes what it leaves.
export function CoverBox({ children }: { readonly children: ReactNode }): ReactElement {
  const [room, setRoom] = useState({ width: 0, height: 0 });
  const side = Math.min(room.width, room.height - TIMES_H, 310);
  return (
    <View
      style={s.box}
      onLayout={(e) => {
        const { width, height } = e.nativeEvent.layout;
        setRoom({ width, height });
      }}
    >
      {room.height > SMALLEST && side > 0 && (
        <View style={[s.inner, { width: side }]}>{children}</View>
      )}
    </View>
  );
}
