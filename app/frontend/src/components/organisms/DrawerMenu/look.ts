// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { StyleSheet } from 'react-native';
import { asDiv, color, inheritFont, safeTop, weight } from '../../../ui/tokens';

export const m = StyleSheet.create({
  menu: { ...asDiv, paddingVertical: safeTop(14) },
  row: {
    ...asDiv,
    flexDirection: 'row',
    alignItems: 'center',
    gap: 22,
    width: '100%',
    height: 60,
    paddingHorizontal: 39,
    cursor: 'pointer',
  },
  pressed: { backgroundColor: color.press },
  inside: { outlineOffset: -2 },
  text: { ...inheritFont, ...weight(700), fontSize: 12.8, letterSpacing: 0.5, color: color.ink3 },
  on: { color: color.ink },
  // As wide as the TuneIn logo, the widest mark, so every label starts at the same place.
  icon: {
    flexShrink: 0,
    width: 36,
    height: 22,
    alignItems: 'center',
    justifyContent: 'center',
  },
  grey: { filter: 'grayscale(1)', opacity: 0.75 },
  rule: { height: 1, marginHorizontal: 25, backgroundColor: color.surface3 },
});
