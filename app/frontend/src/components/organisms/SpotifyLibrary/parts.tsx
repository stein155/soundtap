// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import type { ReactElement, ReactNode } from 'react';
import { StyleSheet, Text, View } from 'react-native';
import { Picture } from '../../../ui/Picture';
import { HitArea } from '../../../ui/HitArea';
import { paragraph } from '../../../ui/roles';
import { Tap } from '../../../ui/Tap';
import {
  asDiv,
  color,
  inheritFont,
  leading,
  pretty,
  radius,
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
  // A playlist's or album's header: its cover, name and "play all".
  hero: { ...asDiv, flexDirection: 'row', alignItems: 'center', gap: 16, paddingVertical: 20 },
  cover: {
    width: 124,
    height: 124,
    flexShrink: 0,
    borderRadius: radius,
    boxShadow: '0 12px 28px -14px rgba(0, 0, 0, 0.5)',
  },
  coverImage: { width: '100%', height: '100%', borderRadius: radius },
  heroText: { ...asDiv, flexShrink: 1, minWidth: 0, gap: 4, alignItems: 'flex-start' },
  title: {
    ...inheritFont,
    fontSize: 18,
    ...weight(700),
    letterSpacing: -0.2,
    lineHeight: leading(18, 1.25),
    color: color.ink,
  },
  sub: {
    ...inheritFont,
    fontSize: 12,
    lineHeight: leading(12, 1.5),
    ...weight(400),
    color: color.ink3,
  },
  // Play: black with a white glyph, never black on Spotify's green.
  // Its own size in the column: a primary button grows to share a row, and in a column the
  // app would grow it downwards.
  play: {
    flexGrow: 0,
    flexBasis: 'auto',
    marginTop: 12,
    minHeight: 44,
    paddingVertical: 0,
    paddingHorizontal: 20,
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

export const playStyle = s.play;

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

export function Hero({
  cover,
  title,
  sub,
  children,
}: {
  readonly cover?: string | undefined;
  readonly title: string;
  readonly sub?: string | undefined;
  readonly children: ReactNode;
}): ReactElement {
  return (
    <View style={s.hero}>
      {cover ? (
        <View style={s.cover}>
          <Picture uri={cover} fit="cover" style={s.coverImage} />
        </View>
      ) : null}
      <View style={s.heroText}>
        <Text role="heading" aria-level={3} style={s.title}>
          {title}
        </Text>
        {Boolean(sub) && (
          <Text {...paragraph} style={s.sub}>
            {sub}
          </Text>
        )}
        {children}
      </View>
    </View>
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
