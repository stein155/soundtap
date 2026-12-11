// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import type { ReactNode, ReactElement } from 'react';
import { StyleSheet, Text, View } from 'react-native';
import { Icon, type IconName } from '../../atoms/Icon';
import { paragraph } from '../../../ui/roles';
import { asDiv, asTextBlock, color, inheritFont, leading, weight } from '../../../ui/tokens';

const DISC = 88;

const s = StyleSheet.create({
  box: {
    ...asDiv,
    alignItems: 'center',
    paddingTop: 48,
    paddingBottom: 32,
    paddingHorizontal: 24,
  },
  disc: {
    ...asDiv,
    width: DISC,
    height: DISC,
    alignItems: 'center',
    justifyContent: 'center',
    borderRadius: DISC / 2,
    backgroundColor: color.surface2,
  },
  title: {
    ...asTextBlock,
    ...inheritFont,
    marginTop: 18,
    textAlign: 'center',
    fontSize: 18,
    lineHeight: leading(18, 1.3),
    ...weight(600),
    color: color.ink,
  },
  text: {
    ...asTextBlock,
    ...inheritFont,
    maxWidth: 320,
    marginTop: 6,
    textAlign: 'center',
    fontSize: 14,
    lineHeight: leading(14, 1.5),
    ...weight(400),
    color: color.ink3,
  },
  // The first line under the disc stands off it as a heading would.
  first: { marginTop: 18 },
  action: { ...asDiv, alignSelf: 'stretch', marginTop: 20 },
});

// What a list says instead of rows, the same everywhere: a grey disc with an icon in the
// middle of the page, a heading (or the query that found nothing), one sentence, and what
// to do about it when there is something to do.
export function SheetEmpty({
  icon = 'info',
  title,
  query,
  action,
  children,
}: {
  readonly icon?: IconName;
  readonly title?: string | undefined;
  readonly query?: string | undefined;
  // A way on: a retry, or another place to look.
  readonly action?: ReactNode;
  // The sentence, left out when the heading says it all.
  readonly children?: ReactNode;
}): ReactElement {
  const Glyph = Icon[icon];
  const heading = query ? `“${query}”` : title;
  return (
    <View style={s.box}>
      <View aria-hidden style={s.disc}>
        <Glyph width={36} height={36} style={{ display: 'block', color: color.ink2 }} />
      </View>
      {heading !== undefined && heading !== '' && (
        <Text role="heading" aria-level={2} style={s.title}>
          {heading}
        </Text>
      )}
      {Boolean(children) && (
        <Text {...paragraph} style={[s.text, !heading && s.first]}>
          {children}
        </Text>
      )}
      {Boolean(action) && <View style={s.action}>{action}</View>}
    </View>
  );
}
