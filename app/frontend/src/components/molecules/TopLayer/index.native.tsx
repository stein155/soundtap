// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import type { ReactElement, ReactNode } from 'react';
import { StyleSheet, View } from 'react-native';

// The notices above everything (index.tsx), in the app: drawn last at the app's root, over
// the pages, with touches passing through where there is no notice.
const s = StyleSheet.create({ layer: { ...StyleSheet.absoluteFill, zIndex: 1000 } });

export function TopLayer({ children }: { readonly children: ReactNode }): ReactElement {
  return (
    <View pointerEvents="box-none" style={s.layer}>
      {children}
    </View>
  );
}
