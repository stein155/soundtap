// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import type { ReactElement } from 'react';
import { StyleSheet, Text } from 'react-native';
import { HitArea } from '../../../ui/HitArea';
import { Tap } from '../../../ui/Tap';
import {
  asDiv,
  color,
  inheritFont,
  noWrap,
  radius,
  shadowLg,
  weight,
  widthLess,
} from '../../../ui/tokens';
import { Icon } from '../../atoms/Icon';
import { Spinner } from '../../atoms/Spinner';

const s = StyleSheet.create({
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
  // As now playing's pill.
  pressed: { opacity: 0.6 },
  text: {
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

// What it takes past its edges in the app for a touch target of 44 (HitArea on the web).
const SLOP = 6;

// A small notice over the dock, on every page: which speaker, and what about it. A tap goes
// there.
export function DockNotice({
  icon,
  onPress,
  children,
}: {
  readonly icon: 'info' | 'check' | 'spinner';
  readonly onPress: () => void;
  readonly children: string;
}): ReactElement {
  const Glyph = icon === 'spinner' ? null : Icon[icon];
  return (
    <Tap onPress={onPress} hitSlop={SLOP} style={s.pill} pressedStyle={s.pressed}>
      <HitArea />
      {Glyph ? (
        <Glyph
          width={14}
          height={14}
          aria-hidden="true"
          style={{ display: 'block', flexShrink: 0, color: color.onInk }}
        />
      ) : (
        <Spinner small />
      )}
      <Text style={s.text}>{children}</Text>
    </Tap>
  );
}
