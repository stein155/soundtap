// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { Children, type ReactElement, type ReactNode } from 'react';
import { Platform, StyleSheet, View } from 'react-native';
import { FullWindowOverlay } from 'react-native-screens';

const s = StyleSheet.create({ layer: { ...StyleSheet.absoluteFill, zIndex: 1000 } });

// Over the pages, with touches passing through where there is nothing. On iOS over the sheets
// too (ui/Window.native.tsx): its window comes with what it holds, so on top of those open.
export function Above({ children }: { readonly children: ReactNode }): ReactElement | null {
  if (Children.toArray(children).length === 0) return null;
  const layer = (
    <View pointerEvents="box-none" style={s.layer}>
      {children}
    </View>
  );
  if (Platform.OS !== 'ios') return layer;
  return (
    <FullWindowOverlay unstable_accessibilityContainerViewIsModal={false}>
      {layer}
    </FullWindowOverlay>
  );
}
