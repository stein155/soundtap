// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import type { ReactElement } from 'react';
import { StyleSheet, View } from 'react-native';
import { color } from '../ui/tokens';
import { dragRegion } from './chrome';
import { WindowControls } from './WindowControls';

const s = StyleSheet.create({
  // As tall as the top bar, so macOS's window buttons sit in it as they do over the menu.
  strip: {
    flexShrink: 0,
    height: 56,
    flexDirection: 'row',
    alignItems: 'center',
    justifyContent: 'flex-end',
    paddingHorizontal: 6,
    backgroundColor: color.surface,
  },
});

export function TitleStrip(): ReactElement {
  return (
    <View {...dragRegion} style={s.strip}>
      <WindowControls />
    </View>
  );
}
