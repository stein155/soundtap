// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import type { ReactElement, ReactNode } from 'react';
import { StyleSheet, Text, View } from 'react-native';
import { HitArea } from '../../../ui/HitArea';
import { paragraph } from '../../../ui/roles';
import { Tap } from '../../../ui/Tap';
import {
  asDiv,
  color,
  inheritFont,
  leading,
  pretty,
  underlineOffset,
  weight,
} from '../../../ui/tokens';

const s = StyleSheet.create({
  invitation: {
    ...asDiv,
    alignItems: 'center',
    gap: 10,
    paddingVertical: 40,
    paddingHorizontal: 16,
  },
  heading: {
    ...inheritFont,
    marginTop: 6,
    fontSize: 16,
    ...weight(700),
    letterSpacing: 16 * -0.018,
    color: color.ink,
    textAlign: 'center',
  },
  text: {
    ...inheritFont,
    ...pretty,
    maxWidth: 280,
    fontSize: 13.5,
    lineHeight: leading(13.5, 1.5),
    color: color.ink2,
    textAlign: 'center',
  },
  account: {
    ...asDiv,
    flexDirection: 'row',
    alignItems: 'center',
    justifyContent: 'space-between',
    gap: 12,
    minHeight: 48,
    paddingTop: 8,
    paddingBottom: 16,
  },
  accountName: { ...asDiv, flexDirection: 'row', alignItems: 'center', gap: 8 },
  accountText: { ...inheritFont, fontSize: 12.5, color: color.ink3 },
  // Drawn as underlined text, about 31px tall; its target is grown to 44.
  link: { ...asDiv, position: 'relative', paddingVertical: 8, cursor: 'pointer' },
  linkText: {
    ...inheritFont,
    fontSize: 12.5,
    ...weight(600),
    color: color.ink3,
    textDecorationLine: 'underline',
    ...underlineOffset(3),
  },
});

// Spotify not ready yet: its mark, what is the matter, and a spinner while it connects.
export function Invitation({
  icon,
  title,
  children,
}: {
  readonly icon: ReactNode;
  readonly title: string;
  readonly children: ReactNode;
}): ReactElement {
  return (
    <View style={s.invitation}>
      {icon}
      <Text role="heading" aria-level={3} style={s.heading}>
        {title}
      </Text>
      {children}
    </View>
  );
}

export function Sentence({ children }: { readonly children: ReactNode }): ReactElement {
  return (
    <Text {...paragraph} style={s.text}>
      {children}
    </Text>
  );
}

export function Account({
  icon,
  name,
  children,
}: {
  readonly icon: ReactNode;
  readonly name: string;
  readonly children: ReactNode;
}): ReactElement {
  return (
    <View style={s.account}>
      <View style={s.accountName}>
        {icon}
        <Text style={s.accountText}>{name}</Text>
      </View>
      {children}
    </View>
  );
}

export function LinkButton({
  onPress,
  children,
}: {
  readonly onPress: () => void;
  readonly children: string;
}): ReactElement {
  return (
    <Tap onPress={onPress} style={s.link}>
      <HitArea />
      <Text style={s.linkText}>{children}</Text>
    </Tap>
  );
}
