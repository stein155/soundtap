// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import type { ReactElement, ReactNode } from 'react';
import { Animated, StyleSheet } from 'react-native';
import { useEnter } from '../../../ui/motion';
import { useDesktop } from '../../../ui/useDesktop';
import { asDiv, color, dimmed, fixed, radius, safeBottom } from '../../../ui/tokens';

// Floats above the dock, and above every sheet and the now-playing screen (z 40-60): an
// error from an action taken there has to be seen there. It lives in the TopLayer, which
// is as wide as the app frame. The design dims the page a little behind the message; a
// spread shadow does that without a layer that would catch taps.
const s = StyleSheet.create({
  bubble: {
    ...asDiv,
    position: 'absolute',
    left: 16,
    right: 16,
    bottom: safeBottom(136),
    zIndex: 80,
    flexDirection: 'row',
    alignItems: 'center',
    gap: 10,
    paddingVertical: 12,
    paddingRight: 12,
    paddingLeft: 16,
    borderRadius: radius,
    backgroundColor: color.ink,
    ...dimmed,
    pointerEvents: 'auto',
  },
  desktop: { bottom: 168 },
  // Pinned to the window rather than the TopLayer: the press prompt shows on the setup
  // page too.
  pinned: { ...fixed, zIndex: 90 },
});

// The toast's dark bubble, rising out of the dock.
export function Bubble({
  role,
  pinned = false,
  children,
}: {
  readonly role: 'alert' | 'status';
  readonly pinned?: boolean;
  readonly children: ReactNode;
}): ReactElement {
  const rise = useEnter({ opacity: 0, translateY: 8 }, 'fast');
  return (
    <Animated.View
      role={role}
      style={[s.bubble, useDesktop() && s.desktop, pinned && s.pinned, rise]}
    >
      {children}
    </Animated.View>
  );
}
