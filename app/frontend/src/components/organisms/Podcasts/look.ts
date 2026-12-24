// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { StyleSheet } from 'react-native';
import {
  asDiv,
  asTextBlock,
  bleed,
  color,
  css,
  ellipsis,
  fadeColours,
  gutter,
  inheritFont,
  leading,
  noWrap,
  weight,
} from '../../../ui/tokens';

const line = { ...inheritFont, ...noWrap, ...ellipsis, overflow: 'hidden' } as const;

export const pc = StyleSheet.create({
  // An episode: a tap on the row, and a button of its own that plays it.
  row: {
    ...asDiv,
    flexDirection: 'row',
    alignItems: 'center',
    width: css('calc(100% + 2 * var(--page-gutter, 0px))'),
    marginHorizontal: bleed,
    paddingRight: 6,
    backgroundColor: color.surface,
  },
  after: { borderTopWidth: 1, borderStyle: 'solid', borderTopColor: color.border },
  active: { boxShadow: `inset 3px 0 0 ${color.ink}` },
  open: {
    ...asDiv,
    flexGrow: 1,
    flexShrink: 1,
    flexBasis: '0%',
    minWidth: 0,
    flexDirection: 'row',
    alignItems: 'center',
    gap: 14,
    minHeight: 70,
    paddingVertical: 9,
    paddingLeft: gutter,
    paddingRight: 8,
    ...fadeColours,
  },
  hovered: { backgroundColor: color.surface2 },
  pressed: { opacity: 0.6 },
  text: { ...asDiv, flexGrow: 1, flexShrink: 1, flexBasis: '0%', minWidth: 0 },
  title: { ...line, ...weight(600), fontSize: 15, color: color.ink },
  // An episode's own title is all a show's page has to tell them apart: two lines of it.
  two: {
    ...inheritFont,
    ...weight(600),
    fontSize: 15,
    lineHeight: leading(15, 1.3),
    color: color.ink,
  },
  heard: { color: color.ink3 },
  sub: { ...line, ...weight(400), marginTop: 2, fontSize: 12, color: color.ink3 },
  // How far it is.
  track: {
    ...asDiv,
    height: 3,
    marginTop: 8,
    borderRadius: 2,
    overflow: 'hidden',
    backgroundColor: color.surface3,
  },
  part: { height: 3, borderRadius: 2, backgroundColor: color.ink },
  play: {
    ...asDiv,
    width: 44,
    height: 44,
    flexShrink: 0,
    alignItems: 'center',
    justifyContent: 'center',
  },
  white: { ...asDiv, marginHorizontal: bleed, backgroundColor: color.surface },
  // A show's page: its cover beside its name, with the buttons under them.
  head: { ...asDiv, flexDirection: 'row', alignItems: 'center', gap: 16, paddingVertical: 20 },
  inset: { paddingHorizontal: gutter },
  headText: { ...asDiv, flexGrow: 1, flexShrink: 1, flexBasis: '0%', minWidth: 0 },
  name: {
    ...asTextBlock,
    ...inheritFont,
    ...weight(600),
    fontSize: 20,
    lineHeight: leading(20, 1.25),
    color: color.ink,
  },
  about: { ...asTextBlock, ...inheritFont, marginTop: 6, fontSize: 12, color: color.ink3 },
  buttons: { ...asDiv, flexDirection: 'row', gap: 10, paddingBottom: 20 },
  // What a preset starts: three choices with what each comes down to now.
  choice: {
    ...asDiv,
    minHeight: 64,
    flexDirection: 'row',
    alignItems: 'center',
    gap: 14,
    paddingVertical: 12,
    paddingHorizontal: gutter,
    ...fadeColours,
  },
  choiceName: { ...inheritFont, ...weight(600), fontSize: 15, color: color.ink },
  choiceSub: { ...inheritFont, marginTop: 2, fontSize: 12, color: color.ink3 },
  dot: {
    ...asDiv,
    width: 24,
    height: 24,
    flexShrink: 0,
    borderRadius: 999,
    borderWidth: 2,
    borderStyle: 'solid',
    borderColor: color.ink3,
  },
  dotOn: { borderWidth: 7, borderColor: color.accentFill },
  // What is on the preset now, under the choices.
  onPreset: {
    ...asTextBlock,
    ...inheritFont,
    paddingTop: 14,
    paddingBottom: 18,
    fontSize: 14,
    lineHeight: leading(14, 1.5),
    color: color.ink3,
  },
  // A list that could not be read, under its own title.
  missed: { ...asDiv, gap: 12, paddingTop: 14, paddingBottom: 18 },
  missedText: { ...asTextBlock, ...inheritFont, fontSize: 14, color: color.ink3 },
});
