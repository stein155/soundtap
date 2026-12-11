// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import type { ReactElement } from 'react';
import { Animated, StyleSheet } from 'react-native';
import { useSpin } from '../../../ui/motion';
import { asInlineBlock, color } from '../../../ui/tokens';

const s = StyleSheet.create({
  ring: {
    ...asInlineBlock,
    width: 20,
    height: 20,
    flexShrink: 0,
    borderRadius: '50%',
    borderWidth: 2,
    borderStyle: 'solid',
    borderColor: color.surface3,
    borderTopColor: color.ink,
  },
  small: { width: 10, height: 10, borderTopColor: color.accentFill },
  big: { width: 40, height: 40, borderWidth: 3 },
  // On a picture: white on a faint white ring.
  light: { borderColor: 'rgba(255, 255, 255, 0.35)', borderTopColor: '#fff' },
});

// An indeterminate progress ring. `small` fits a preset tile's status line, `big` stands in
// for a whole list, as Stockholm's loader does.
export function Spinner({
  small,
  big,
  light,
}: {
  readonly small?: boolean;
  readonly big?: boolean;
  readonly light?: boolean;
}): ReactElement {
  const spin = useSpin(800);
  return (
    <Animated.View
      aria-hidden
      style={[
        s.ring,
        small === true && s.small,
        big === true && s.big,
        light === true && s.light,
        spin,
      ]}
    />
  );
}
