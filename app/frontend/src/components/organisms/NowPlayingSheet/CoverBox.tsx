// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import type { ReactElement, ReactNode } from 'react';
import { StyleSheet, View } from 'react-native';
import { mark } from '../../../ui/mark';
import { asDiv, css } from '../../../ui/tokens';

// The row of times under the artwork.
export const TIMES_H = 22;

// The artwork large on top: square, as wide as the page allows (at most 310 px) and as tall
// as the controls under it leave room for, so the page does not scroll. A short screen (a
// small phone) shows it smaller; one too short for a picture worth seeing (a phone on its
// side) leaves it out (marks.ts). The row of times under it stays free for a stream too, so
// radio and a track stand alike. The browser sizes it by its box; CoverBox.native.tsx
// measures it.
const s = StyleSheet.create({
  box: {
    ...asDiv,
    containerType: 'size',
    flexGrow: 1,
    flexShrink: 1,
    flexBasis: 0,
    minHeight: 0,
    maxHeight: 310 + TIMES_H,
    marginBottom: 16,
  },
  inner: {
    ...asDiv,
    width: css(`min(100cqw, 100cqh - ${TIMES_H}px, 310px)`),
    marginHorizontal: 'auto',
  },
});

export function CoverBox({ children }: { readonly children: ReactNode }): ReactElement {
  return (
    <View style={s.box}>
      <View {...mark('np-cover')} style={s.inner}>
        {children}
      </View>
    </View>
  );
}
