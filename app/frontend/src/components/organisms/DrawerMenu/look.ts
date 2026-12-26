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
  // Positioned, for its edge in high contrast (ui/ChosenEdge).
  active: { position: 'relative' },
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
  grey: { opacity: 0.75 },
  rule: { height: 1, marginHorizontal: 25, backgroundColor: color.surface3 },
  // The rail (ui/useNav.ts): the icons alone, the name beside them as a tooltip.
  railRow: { position: 'relative', justifyContent: 'center', height: 52, paddingHorizontal: 0 },
  railRule: { marginVertical: 8, marginHorizontal: 16 },
  // The sidebar (design: UiWide*): rows as a desktop list, tighter than the drawer's.
  sideRow: { gap: 18, height: 48, paddingHorizontal: 24 },
  sideRule: { marginVertical: 8, marginHorizontal: 20 },
  // A fixed menu marks its page's row, and a row under the pointer.
  fixedOn: { backgroundColor: color.press },
  hovered: { backgroundColor: color.press },
  // As tall as its row, so the name sits level with the icon.
  tip: {
    position: 'absolute',
    left: 64,
    top: 0,
    bottom: 0,
    zIndex: 2,
    flexDirection: 'row',
    alignItems: 'center',
    pointerEvents: 'none',
  },
  tipArrow: {
    width: 0,
    height: 0,
    borderTopWidth: 6,
    borderBottomWidth: 6,
    borderRightWidth: 6,
    borderTopColor: 'transparent',
    borderBottomColor: 'transparent',
    borderRightColor: color.ink,
  },
  tipBox: {
    paddingVertical: 7,
    paddingHorizontal: 12,
    borderRadius: 6,
    backgroundColor: color.ink,
    boxShadow: '0 4px 14px rgba(0, 0, 0, 0.18)',
  },
  tipText: {
    ...inheritFont,
    ...weight(700),
    fontSize: 12.8,
    letterSpacing: 0.5,
    color: color.surface,
  },
});
