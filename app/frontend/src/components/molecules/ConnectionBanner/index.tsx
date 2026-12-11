// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import type { ReactElement } from 'react';
import { Animated, StyleSheet, Text } from 'react-native';
import { Spinner } from '../../atoms/Spinner';
import { useEnter } from '../../../ui/motion';
import { useDesktop } from '../../../ui/useDesktop';
import { asDiv, color, inheritFont, radius, safeTop, shadowLg, weight } from '../../../ui/tokens';

const s = StyleSheet.create({
  bar: {
    ...asDiv,
    position: 'absolute',
    left: 12,
    right: 12,
    top: safeTop(8),
    zIndex: 85,
    flexDirection: 'row',
    alignItems: 'center',
    gap: 10,
    paddingVertical: 10,
    paddingHorizontal: 14,
    borderRadius: radius,
    backgroundColor: color.ink,
    ...shadowLg,
    pointerEvents: 'auto',
  },
  desktop: { top: 40 },
  text: { ...inheritFont, flexShrink: 1, fontSize: 13.5, ...weight(600), color: color.onInk },
});

// Pinned to the top while the speaker that serves this page does not answer: what is on
// screen is its last known state, not live. Goes away by itself once it answers.
export function ConnectionBanner({ message }: { readonly message: string }): ReactElement {
  const popIn = useEnter({ opacity: 0, translateY: -4, scale: 0.96 }, 'fast');
  return (
    <Animated.View role="status" style={[s.bar, useDesktop() && s.desktop, popIn]}>
      <Spinner small />
      <Text style={s.text}>{message}</Text>
    </Animated.View>
  );
}
