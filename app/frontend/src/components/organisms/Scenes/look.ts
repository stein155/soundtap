// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { StyleSheet } from 'react-native';
import { asDiv, color, easeTransform, inheritFont, leading, weight } from '../../../ui/tokens';

// The cards' colours: dark enough for white text in both themes.
const CARD_COLOURS = [
  '#a35a12',
  '#227a5d',
  '#c43a75',
  '#3b3f8f',
  '#1f6f8b',
  '#8a2f2f',
  '#6b3fa0',
  '#5c6b1e',
] as const;

// A scene's colour, from its id: it keeps it whatever comes or goes around it.
export function colourOf(id: string): string {
  let sum = 0;
  for (const letter of id) sum = (sum * 31 + (letter.codePointAt(0) ?? 0)) % 1_000_003;
  return CARD_COLOURS[sum % CARD_COLOURS.length] ?? CARD_COLOURS[0];
}

const INK = '#fff';
export const glyph = {
  width: 28,
  height: 28,
  strokeWidth: 1.8,
  style: { display: 'block', color: INK },
} as const;

// The scenes on Home.
export const h = StyleSheet.create({
  // As high as the highest in its row, and higher for large letters.
  card: {
    ...asDiv,
    ...easeTransform,
    flexDirection: 'column',
    flexGrow: 1,
    minHeight: 148,
    padding: 14,
    gap: 14,
    justifyContent: 'space-between',
    borderRadius: 10,
    cursor: 'pointer',
  },
  pressed: { transform: [{ scale: 0.97 }] },
  sign: { ...asDiv, height: 28, justifyContent: 'center', alignItems: 'flex-start' },
  text: { ...asDiv, gap: 5 },
  name: { ...inheritFont, ...weight(700), fontSize: 18, color: INK },
  line: { ...inheritFont, ...weight(500), fontSize: 12, lineHeight: leading(12, 1.4), color: INK },
  intro: {
    ...asDiv,
    paddingVertical: 16,
    paddingHorizontal: 16,
    backgroundColor: color.surface,
  },
  introText: {
    ...inheritFont,
    fontSize: 13,
    lineHeight: leading(13, 1.5),
    color: color.ink3,
  },
});
