// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { StyleSheet } from 'react-native';
import { asDiv, color, inheritFont, noOutline, radius, radiusSm, weight } from '../../../ui/tokens';

export const sl = StyleSheet.create({
  // On a card: a row with its value on the right.
  row: {
    ...asDiv,
    flexDirection: 'row',
    alignItems: 'center',
    gap: 10,
    width: '100%',
    minHeight: 48,
    paddingHorizontal: 18,
    cursor: 'pointer',
  },
  rowText: { ...inheritFont, fontSize: 14, letterSpacing: 0, color: color.ink3 },
  grow: { flexGrow: 1, flexShrink: 1, flexBasis: '0%' },
  // On now playing: a chip, lighter while its menu is open.
  chip: {
    ...asDiv,
    position: 'relative',
    flexDirection: 'row',
    alignItems: 'center',
    gap: 8,
    minHeight: 40,
    paddingHorizontal: 14,
    borderRadius: radius,
    backgroundColor: 'rgba(255, 255, 255, 0.14)',
    cursor: 'pointer',
  },
  chipOpen: { backgroundColor: 'rgba(255, 255, 255, 0.28)' },
  // Its target reaches 44.
  reach: { position: 'absolute', top: -2, bottom: -2, left: 0, right: 0 },
  chipText: { ...inheritFont, ...weight(600), fontSize: 13, color: '#fff' },
  soft: { opacity: 0.8 },
  // The menu over it.
  dim: { position: 'absolute', top: 0, right: 0, bottom: 0, left: 0 },
  pop: {
    position: 'absolute',
    minWidth: 170,
    padding: 6,
    borderRadius: radius,
    backgroundColor: color.surface,
    boxShadow: '0 2px 8px rgba(0, 0, 0, 0.12), 0 12px 32px rgba(0, 0, 0, 0.28)',
  },
  item: {
    ...asDiv,
    flexDirection: 'row',
    alignItems: 'center',
    justifyContent: 'space-between',
    gap: 12,
    minHeight: 48,
    paddingHorizontal: 14,
    borderRadius: radiusSm,
    cursor: 'pointer',
    ...noOutline,
  },
  lit: { backgroundColor: color.surface2 },
  itemText: { ...inheritFont, fontSize: 14, letterSpacing: -0.25, color: color.ink },
  chosen: weight(700),
});
