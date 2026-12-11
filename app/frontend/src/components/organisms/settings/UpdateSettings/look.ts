// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { StyleSheet } from 'react-native';
import {
  asDiv,
  color,
  inheritFont,
  insetTop,
  leading,
  noWrap,
  radius,
  safeBottom,
  shadowLg,
  weight,
  widthLess,
} from '../../../../ui/tokens';

// The update screen and its notice on the dock.
export const look = StyleSheet.create({
  head: { ...asDiv, paddingTop: insetTop, backgroundColor: color.surface },
  // The title centred in the bar, Close at its end as on the other full pages.
  topLine: {
    ...asDiv,
    position: 'relative',
    height: 56,
    paddingHorizontal: 50,
    alignItems: 'center',
    justifyContent: 'center',
  },
  heading: {
    ...inheritFont,
    ...weight(700),
    fontSize: 15,
    color: color.ink,
    textAlign: 'center',
  },
  close: {
    ...asDiv,
    position: 'absolute',
    top: 6,
    right: 6,
    width: 44,
    height: 44,
    alignItems: 'center',
    justifyContent: 'center',
    cursor: 'pointer',
  },
  // The ring and its lines, in the middle of what the bar leaves.
  hero: {
    ...asDiv,
    flexGrow: 1,
    alignItems: 'center',
    justifyContent: 'center',
    paddingVertical: 24,
    paddingHorizontal: 32,
    backgroundColor: color.surface,
  },
  bold: weight(700),
  // One plain line under the note, where a model's update is known to linger.
  stepNote: {
    ...inheritFont,
    maxWidth: 228,
    marginTop: 10,
    color: color.ink3,
    fontSize: 13,
    lineHeight: leading(13, 1.45),
    textAlign: 'center',
  },
  // Reload, once the new version answers, and the way on to another speaker under it.
  actions: {
    ...asDiv,
    gap: 8,
    paddingTop: 12,
    paddingHorizontal: 16,
    paddingBottom: safeBottom(28),
    backgroundColor: color.surface,
  },
  other: { width: '100%' },
  // The way back to a closed update screen, small over the dock: the speaker and how far
  // it is.
  pill: {
    ...asDiv,
    ...shadowLg,
    position: 'absolute',
    bottom: '100%',
    marginBottom: 10,
    left: '50%',
    maxWidth: widthLess(32),
    transform: [{ translateX: '-50%' }],
    flexDirection: 'row',
    alignItems: 'center',
    gap: 8,
    paddingVertical: 8,
    paddingHorizontal: 14,
    borderRadius: radius,
    backgroundColor: color.ink,
    cursor: 'pointer',
  },
  pillText: {
    ...inheritFont,
    flexShrink: 1,
    overflow: 'hidden',
    textOverflow: 'ellipsis',
    ...noWrap,
    fontSize: 13,
    ...weight(600),
    color: color.onInk,
  },
});
