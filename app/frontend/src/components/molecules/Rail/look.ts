// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { StyleSheet } from 'react-native';
import {
  asDiv,
  bleed,
  color,
  easeTransform,
  ellipsis,
  gutter,
  inheritFont,
  noWrap,
  weight,
} from '../../../ui/tokens';

export const r = StyleSheet.create({
  // A section's bar, as Stockholm heads its lists; as a link it fills the row.
  row: {
    ...asDiv,
    flexDirection: 'row',
    alignItems: 'center',
    gap: 6,
    minHeight: 51,
    paddingVertical: 4,
    paddingHorizontal: 16,
    backgroundColor: color.sectionBar,
  },
  link: { justifyContent: 'space-between', width: '100%', cursor: 'pointer' },
  rowText: {
    ...inheritFont,
    ...weight(700),
    fontSize: 13,
    letterSpacing: 0.5,
    color: color.ink2,
  },
  spread: { justifyContent: 'space-between' },
  // As high as the bar, which it may not make higher.
  action: {
    ...asDiv,
    minHeight: 51,
    marginVertical: -4,
    marginRight: -10,
    paddingHorizontal: 10,
    justifyContent: 'center',
    cursor: 'pointer',
  },
  actionPressed: { backgroundColor: color.press },
  actionText: { ...inheritFont, ...weight(700), fontSize: 12, color: color.ink },
  // A ribbon runs to the screen's edges, past the page's gutter.
  ribbon: { ...asDiv, marginHorizontal: bleed },
  ribbonRow: { paddingHorizontal: gutter },
  // Holds the row and, under a mouse, its arrows.
  wrap: { ...asDiv, position: 'relative' },
  rail: { flexGrow: 0 },
  railIn: { flexDirection: 'row', gap: 10, paddingVertical: 14, paddingHorizontal: 16 },
  ribbonRail: { paddingHorizontal: gutter },
  card: { ...asDiv, position: 'relative', flexShrink: 0, width: 140 },
  small: { width: 92 },
  round: { width: 76 },
  cover: { width: 104 },
  play: { ...asDiv, ...easeTransform, width: '100%', cursor: 'pointer' },
  pressed: { transform: [{ scale: 0.97 }] },
  label: { ...asDiv, marginTop: 8 },
  smallLabel: { marginTop: 6 },
  name: {
    ...inheritFont,
    ...noWrap,
    ...ellipsis,
    ...weight(600),
    fontSize: 13,
    letterSpacing: 0,
    color: color.ink,
  },
  // The ribbon centred an artist's card, but its button set the text back to the start.
  roundName: { fontSize: 12 },
  sub: {
    ...inheritFont,
    ...noWrap,
    ...ellipsis,
    ...weight(400),
    fontSize: 12,
    color: color.ink3,
  },
  // The ⋯ the keyboard finds: hidden from the pointer and the finger, which hold the card.
  more: {
    ...asDiv,
    position: 'absolute',
    right: 4,
    top: 4,
    width: 36,
    height: 36,
    borderRadius: 999,
    alignItems: 'center',
    justifyContent: 'center',
    backgroundColor: color.surface,
    opacity: 0,
    pointerEvents: 'none',
    cursor: 'pointer',
  },
  shown: { opacity: 1, pointerEvents: 'auto' },
});
