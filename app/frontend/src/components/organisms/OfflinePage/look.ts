// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { StyleSheet } from 'react-native';
import {
  asDiv,
  asTextBlock,
  color,
  css,
  gutterOf,
  inheritFont,
  insetTop,
  leading,
  radius,
  safeBottom,
  safeTop,
  weight,
} from '../../../ui/tokens';

// The look of the app's own full pages (the search, the first start, the install wizard)
// and of the crash page: a bar, a head with the speaker on its disc, the actions at the
// bottom.
export const o = StyleSheet.create({
  // The sheet clips: on a short phone, or with the home indicator's inset below the
  // buttons, the page scrolls instead of cutting them off.
  page: { flexGrow: 1, flexShrink: 1, flexBasis: 0, backgroundColor: color.bg },
  pageIn: { ...gutterOf(16), flexGrow: 1 },
  bar: {
    ...asDiv,
    flexDirection: 'row',
    justifyContent: 'flex-end',
    alignItems: 'center',
    height: safeTop(56),
    paddingTop: insetTop,
    paddingHorizontal: 6,
    backgroundColor: color.surface,
  },
  x: {
    width: 44,
    height: 44,
    alignItems: 'center',
    justifyContent: 'center',
    cursor: 'pointer',
  },
  head: {
    ...asDiv,
    alignItems: 'center',
    paddingTop: 8,
    paddingHorizontal: 24,
    paddingBottom: 28,
    backgroundColor: color.surface,
  },
  disc: {
    position: 'relative',
    width: 148,
    height: 148,
    padding: 22,
    borderRadius: 999,
    backgroundColor: color.surface2,
  },
  name: {
    ...asTextBlock,
    ...inheritFont,
    ...weight(600),
    marginTop: 14,
    textAlign: 'center',
    fontSize: 12,
    letterSpacing: 12 * 0.14,
    textTransform: 'uppercase',
    color: color.ink3,
  },
  title: {
    ...asTextBlock,
    ...inheritFont,
    ...weight(600),
    marginTop: 6,
    textAlign: 'center',
    fontSize: 24,
    letterSpacing: 24 * -0.018,
    color: color.ink,
  },
  text: {
    ...asTextBlock,
    ...inheritFont,
    maxWidth: css('30ch'),
    marginTop: 8,
    textAlign: 'center',
    fontSize: 14,
    lineHeight: leading(14, 1.5),
    color: color.ink3,
  },
  actions: {
    ...asDiv,
    gap: 6,
    marginTop: 'auto',
    paddingTop: 12,
    paddingHorizontal: 16,
    paddingBottom: safeBottom(28),
  },
  primary: {
    ...asDiv,
    flexDirection: 'row',
    alignItems: 'center',
    justifyContent: 'center',
    gap: 10,
    minHeight: 54,
    borderRadius: radius,
    backgroundColor: color.accent,
    cursor: 'pointer',
  },
  primaryText: {
    ...inheritFont,
    ...weight(700),
    fontSize: 11,
    letterSpacing: 0.2,
    textTransform: 'uppercase',
    color: color.onAccent,
  },
  // A real second choice under the primary action: outlined, as wide (ADR 0142, rule 2).
  other: { width: '100%', marginTop: 4 },
});
