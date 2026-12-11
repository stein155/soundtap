// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import type { ReactElement } from 'react';
import { StyleSheet, View } from 'react-native';
import { css } from './tokens';

const s = StyleSheet.create({
  area: {
    position: 'absolute',
    left: '50%',
    top: '50%',
    width: css('max(100%, 44px)'),
    height: css('max(100%, 44px)'),
    transform: [{ translateX: '-50%' }, { translateY: '-50%' }],
  },
});

// A touch target of at least 44×44 (Apple HIG, WCAG 2.5.5) around a control drawn
// smaller: an invisible box centred on it takes the taps, the look stays. The control
// must be positioned. In the app Tap's hitSlop does this (HitArea.native.tsx).
export function HitArea(): ReactElement {
  return <View style={s.area} />;
}
