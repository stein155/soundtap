// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import type { ReactElement, ReactNode } from 'react';
import { StyleSheet, Text, View } from 'react-native';
import { Picture } from '../../../ui/Picture';
import { paragraph } from '../../../ui/roles';
import { asDiv, color, inheritFont, leading, radius, weight } from '../../../ui/tokens';

const s = StyleSheet.create({
  // A page's header: its cover, name and "play all".
  hero: { ...asDiv, flexDirection: 'row', alignItems: 'center', gap: 16, paddingVertical: 20 },
  cover: {
    width: 124,
    height: 124,
    flexShrink: 0,
    borderRadius: radius,
    boxShadow: '0 12px 28px -14px rgba(0, 0, 0, 0.5)',
  },
  coverImage: { width: '100%', height: '100%', borderRadius: radius },
  // No picture yet: the name's letters hold its place, so the words beside it do not jump.
  empty: {
    ...asDiv,
    alignItems: 'center',
    justifyContent: 'center',
    backgroundColor: color.surface3,
  },
  letters: { ...inheritFont, ...weight(700), fontSize: 28, color: color.ink2 },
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
    flexShrink: 1,
    flexBasis: 'auto',
    maxWidth: '100%',
    marginTop: 12,
    minHeight: 44,
    paddingVertical: 0,
    paddingHorizontal: 20,
  },
  // More than one button: side by side, the next one under it where the page is narrow.
  actions: { ...asDiv, flexDirection: 'row', flexWrap: 'wrap', columnGap: 8 },
});

export const playStyle = s.play;

// The header of a page that plays as a whole: a playlist, an album, an artist, a podcast.
export function Hero({
  cover,
  title,
  sub,
  letters,
  children,
}: {
  readonly cover?: string | undefined;
  // What stands where the cover comes while there is none; without it that place is left out.
  readonly letters?: string | undefined;
  readonly title: string;
  readonly sub?: string | undefined;
  readonly children?: ReactNode;
}): ReactElement {
  return (
    <View style={s.hero}>
      {cover ? (
        <View style={s.cover}>
          <Picture uri={cover} fit="cover" style={s.coverImage} />
        </View>
      ) : null}
      {!cover && letters !== undefined && (
        <View aria-hidden style={[s.cover, s.empty]}>
          <Text style={s.letters}>{letters}</Text>
        </View>
      )}
      <View style={s.heroText}>
        <Text role="heading" aria-level={2} style={s.title}>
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

export function HeroActions({ children }: { readonly children: ReactNode }): ReactElement {
  return <View style={s.actions}>{children}</View>;
}
