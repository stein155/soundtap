// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

// The parts of a settings row, shared by SetItem, SetSwitch and ChoiceList.
import { StyleSheet } from 'react-native';
import {
  asDiv,
  asTextBlock,
  color,
  contrastEdge,
  easeTransform,
  ellipsis,
  fadeColours,
  gutter,
  inheritFont,
  leading,
  noWrap,
  normalLeading,
  radiusSm,
  weight,
  wrapAnywhere,
  wrapNormal,
} from '../../../ui/tokens';

export const row = StyleSheet.create({
  // The hairline between rows (SetMenu's) comes on top of the row's height, as in the
  // design.
  row: {
    ...asDiv,
    width: '100%',
    minHeight: 52,
    flexDirection: 'row',
    alignItems: 'center',
    gap: 14,
    paddingVertical: 10,
    paddingHorizontal: gutter,
    cursor: 'pointer',
    ...fadeColours,
  },
  // A switch row with a line under its label has a little more room around its text.
  roomy: { paddingVertical: 12 },
  hovered: { backgroundColor: color.surface2 },
  disabled: { opacity: 0.45, cursor: 'default' },
  // The row's glyph, a plain ink line drawing; on a grey disc for a route to take.
  icon: {
    ...asDiv,
    width: 22,
    height: 22,
    flexShrink: 0,
    alignItems: 'center',
    justifyContent: 'center',
    borderRadius: '50%',
    color: color.ink,
  },
  disc: { width: 44, height: 44, backgroundColor: color.surface2 },
  // A thing found or paired (a media server, a phone): its glyph on a grey tile.
  tile: { width: 40, height: 40, borderRadius: 7, backgroundColor: color.surface2 },
  // A speaker's drawing, in the space a tile would take.
  art: {
    ...asDiv,
    width: 48,
    height: 48,
    padding: 6,
    borderRadius: '50%',
    backgroundColor: color.surface2,
    flexShrink: 0,
    alignItems: 'center',
    justifyContent: 'center',
  },
  drawing: { width: '100%', height: '100%' },
  // The label on the left, its current value on the right of the same line.
  text: {
    ...asDiv,
    flexGrow: 1,
    flexShrink: 1,
    flexBasis: '0%',
    minWidth: 0,
    flexDirection: 'row',
    flexWrap: 'wrap',
    alignItems: 'baseline',
    rowGap: 0,
    columnGap: 12,
  },
  // One line, for the choices of ChoiceList and Chooser (a network's name); a settings row
  // adds wraps.
  label: {
    ...asTextBlock,
    ...inheritFont,
    ...noWrap,
    flexShrink: 0,
    ...ellipsis,
    fontSize: 15,
    ...weight(400),
    color: color.ink,
  },
  strong: { ...weight(600) },
  // Alone on its row (ChoiceList's choices) it shrinks to the row.
  alone: { flexShrink: 1 },
  // A settings row's label wraps rather than being cut off: a long translation ("Maximale
  // Lautstärke", "Suurin äänenvoimakkuus") would lose its end on a phone. A value that no
  // longer fits beside it drops to a line of its own (meta).
  wraps: { maxWidth: '100%', ...wrapNormal, ...wrapAnywhere },
  // Too long for the label's line it drops to its own line, and wraps there: a value cut
  // off could not be read at all.
  meta: {
    ...asTextBlock,
    ...inheritFont,
    ...wrapAnywhere,
    flexGrow: 1,
    flexShrink: 1,
    flexBasis: 'auto',
    minWidth: 0,
    textAlign: 'right',
    fontSize: 13,
    color: color.ink3,
  },
  // A line under the label that says what the row does. Under a name (a speaker's model)
  // it sits close, as one block with the name.
  desc: {
    ...asTextBlock,
    ...inheritFont,
    ...wrapAnywhere,
    flexBasis: '100%',
    minWidth: 0,
    marginTop: 2,
    fontSize: 12,
    lineHeight: leading(12, 1.45),
    color: color.ink3,
  },
  close: { marginTop: 0, lineHeight: normalLeading },
  danger: { color: color.danger },
  // What waits on the row (an update), in the amber of a notice; in ink on the speaker's
  // own Updates row.
  badge: {
    ...asTextBlock,
    ...inheritFont,
    flexShrink: 0,
    paddingVertical: 3,
    paddingHorizontal: 7,
    borderRadius: radiusSm,
    backgroundColor: color.warnBg,
    boxShadow: `inset 0 0 0 1px ${color.warnLine}`,
    color: color.warnInk,
    fontSize: 10,
    ...weight(700),
    letterSpacing: 0.5,
    textTransform: 'uppercase',
  },
  inkBadge: { backgroundColor: color.accentFill, boxShadow: 'none', color: color.onAccentFill },
  // The row's "opens a page" sign.
  chevron: { ...asDiv, flexShrink: 0, alignItems: 'center', justifyContent: 'center' },
  // An iOS-style switch, its track and knob edged for high contrast.
  switch: {
    ...asDiv,
    position: 'relative',
    flexShrink: 0,
    width: 51,
    height: 31,
    borderRadius: 999,
    ...contrastEdge(1),
    backgroundColor: color.borderStrong,
    ...fadeColours,
  },
  switchOn: { backgroundColor: color.switchOn },
  knob: {
    position: 'absolute',
    top: 2,
    left: 2,
    width: 27,
    height: 27,
    borderRadius: '50%',
    ...contrastEdge(1),
    backgroundColor: '#ffffff',
    boxShadow: '0 2px 4px rgba(0, 0, 0, 0.2)',
    transform: [{ translateX: 0 }],
    ...easeTransform,
  },
  knobOn: { transform: [{ translateX: 20 }] },
});
