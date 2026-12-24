// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { StyleSheet } from 'react-native';
import {
  asDiv,
  bleed,
  color,
  fadeColours,
  gutter,
  inheritFont,
  leading,
  weight,
} from '../../../ui/tokens';

// The pages a scene is made, changed and put on a preset in.
export const e = StyleSheet.create({
  // White from edge to edge, over the sheet's gutter.
  field: {
    ...asDiv,
    marginHorizontal: bleed,
    paddingVertical: 16,
    paddingHorizontal: gutter,
    backgroundColor: color.surface,
  },
  // A row: what plays, or a speaker.
  row: {
    ...asDiv,
    minHeight: 64,
    flexDirection: 'row',
    alignItems: 'center',
    gap: 14,
    paddingVertical: 9,
    paddingHorizontal: gutter,
    ...fadeColours,
  },
  hovered: { backgroundColor: color.surface2 },
  pressed: { backgroundColor: color.press },
  text: { ...asDiv, flexGrow: 1, flexShrink: 1, flexBasis: '0%', minWidth: 0 },
  name: { ...inheritFont, ...weight(600), fontSize: 15, color: color.ink },
  sub: { ...inheritFont, marginTop: 2, fontSize: 12, color: color.ink3 },
  // A speaker: its box and name are the switch, its volume stands beside it.
  room: { ...asDiv, flexDirection: 'row', alignItems: 'center' },
  check: { flexGrow: 1, flexShrink: 1, flexBasis: '0%', minWidth: 0 },
  // Its slider is made to sit under a name, 12 px up.
  level: { ...asDiv, flexShrink: 0, width: 150, marginRight: gutter, paddingTop: 12 },
  // On a TV the slider has two buttons at its end.
  wideLevel: { width: 280 },
  out: { ...inheritFont, flexShrink: 0, fontSize: 13, color: color.ink3 },
  // Why the speaker refused: the bar it is in has the hint's own room above it already.
  refusal: { ...asDiv, marginTop: -12 },
  // The scene that was kept.
  kept: {
    ...asDiv,
    marginHorizontal: bleed,
    paddingTop: 22,
    paddingHorizontal: gutter,
    paddingBottom: 20,
    gap: 18,
    backgroundColor: color.surface,
  },
  head: { ...asDiv, flexDirection: 'row', alignItems: 'center', gap: 14 },
  title: { ...inheritFont, ...weight(600), fontSize: 20, color: color.ink },
  line: {
    ...inheritFont,
    marginTop: 5,
    fontSize: 12,
    lineHeight: leading(12, 1.4),
    color: color.ink3,
  },
  // The six presets, three abreast.
  grid: { ...asDiv, flexDirection: 'row', flexWrap: 'wrap' },
  slot: {
    ...asDiv,
    position: 'relative',
    width: '33.333%',
    minHeight: 113,
    alignItems: 'center',
    gap: 8,
    paddingTop: 23,
    paddingBottom: 12,
    paddingHorizontal: 6,
    ...fadeColours,
  },
  right: { borderRightWidth: 1, borderStyle: 'solid', borderColor: color.border },
  below: { borderTopWidth: 1, borderStyle: 'solid', borderColor: color.border },
  // The one the scene is to go on.
  on: { backgroundColor: color.accentFill },
  inkOn: { color: color.onAccentFill },
  dim: { opacity: 0.7 },
  num: {
    ...inheritFont,
    ...weight(700),
    position: 'absolute',
    left: 10,
    top: 8,
    fontSize: 12,
    color: color.ink,
  },
  empty: {
    ...asDiv,
    width: 44,
    height: 44,
    borderRadius: 7,
    backgroundColor: color.surface3,
  },
  slotName: {
    ...inheritFont,
    ...weight(600),
    maxWidth: '100%',
    textAlign: 'center',
    fontSize: 12,
    color: color.ink,
  },
  slotSub: { ...inheritFont, marginTop: -6, fontSize: 11, color: color.ink3 },
  open: { color: color.ink3 },
});
