// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { StyleSheet } from 'react-native';
import {
  asDiv,
  bleed,
  color,
  ellipsis,
  fade,
  gutter,
  inheritFont,
  noWrap,
  weight,
} from '../../../ui/tokens';

// A glyph at a size, in a colour.
export const glyph = (size: number, c: string) =>
  ({
    width: size,
    height: size,
    style: { display: 'block', color: c, flexShrink: 0 },
  }) as const;

const inside = { outlineOffset: -2 };

// Recently played, as a list, and the sheet of what can be done with one entry.
export const rl = StyleSheet.create({
  list: {
    ...asDiv,
    marginHorizontal: bleed,
    backgroundColor: color.surface,
    boxShadow: `0 1px 0 ${color.border}`,
  },
  row: { ...asDiv, position: 'relative', flexDirection: 'row', alignItems: 'center' },
  between: { borderTopWidth: 1, borderStyle: 'solid', borderColor: color.border },
  play: {
    ...asDiv,
    flexGrow: 1,
    flexShrink: 1,
    flexBasis: '0%',
    minWidth: 0,
    flexDirection: 'row',
    alignItems: 'center',
    gap: 16,
    paddingTop: 8,
    paddingBottom: 8,
    paddingLeft: gutter,
    cursor: 'pointer',
  },
  pressed: { backgroundColor: color.press },
  inside,
  text: { ...asDiv, minWidth: 0, gap: 3 },
  name: {
    ...inheritFont,
    ...noWrap,
    ...ellipsis,
    ...weight(600),
    fontSize: 15,
    color: color.ink,
  },
  line: {
    ...inheritFont,
    ...noWrap,
    ...ellipsis,
    ...weight(400),
    fontSize: 12,
    color: color.ink3,
  },
  more: {
    ...asDiv,
    flexShrink: 0,
    width: 44,
    height: 44,
    marginRight: 6,
    alignItems: 'center',
    justifyContent: 'center',
    borderRadius: 999,
    cursor: 'pointer',
  },
  head: {
    ...asDiv,
    flexDirection: 'row',
    alignItems: 'center',
    gap: 14,
    paddingTop: 10,
    paddingHorizontal: 16,
    paddingBottom: 16,
  },
  headText: { ...asDiv, flexGrow: 1, flexShrink: 1, flexBasis: '0%', minWidth: 0 },
  title: {
    ...inheritFont,
    ...noWrap,
    ...ellipsis,
    ...weight(700),
    fontSize: 16,
    color: color.ink,
  },
  sub: { ...inheritFont, marginTop: 2, fontSize: 12, color: color.ink3 },
  close: {
    ...asDiv,
    ...fade,
    flexShrink: 0,
    width: 44,
    height: 44,
    alignItems: 'center',
    justifyContent: 'center',
    borderRadius: 999,
    cursor: 'pointer',
  },
  dim: { opacity: 0.6 },
  actions: {
    ...asDiv,
    backgroundColor: color.surface,
    borderTopWidth: 1,
    borderBottomWidth: 1,
    borderStyle: 'solid',
    borderColor: color.borderStrong,
  },
  action: {
    ...asDiv,
    flexDirection: 'row',
    alignItems: 'center',
    gap: 14,
    minHeight: 52,
    paddingHorizontal: 16,
    cursor: 'pointer',
  },
  actionText: {
    ...inheritFont,
    flexGrow: 1,
    flexShrink: 1,
    flexBasis: '0%',
    fontSize: 15,
    color: color.ink,
  },
  danger: { color: color.danger },
});
