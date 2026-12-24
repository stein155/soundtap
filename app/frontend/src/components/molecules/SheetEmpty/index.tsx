// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import type { ReactNode, ReactElement } from 'react';
import { StyleSheet, Text, View } from 'react-native';
import { Icon, type IconName } from '../../atoms/Icon';
import { ModelArt } from '../ModelArt';
import { paragraph } from '../../../ui/roles';
import { asDiv, asTextBlock, color, inheritFont, leading, weight } from '../../../ui/tokens';

const DISC = 88;
const PAGE_DISC = 120;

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
  // The whole page: larger, in its middle, above the bar with its button.
  page: { flexGrow: 1, justifyContent: 'center', paddingVertical: 24, paddingHorizontal: 16 },
  pageDisc: { width: PAGE_DISC, height: PAGE_DISC, borderRadius: PAGE_DISC / 2 },
  art: { width: '100%', height: '100%', padding: 18 },
  pageTitle: {
    marginTop: 20,
    fontSize: 22,
    letterSpacing: 22 * -0.018,
    lineHeight: leading(22, 1.2),
  },
  pageText: { maxWidth: 326, marginTop: 8 },
});

// The icon, or a speaker's drawing, on its grey disc.
function Disc({
  icon,
  model,
  page,
}: {
  readonly icon: IconName;
  readonly model: string | undefined;
  readonly page: boolean;
}): ReactElement {
  const Glyph = Icon[icon];
  const size = page ? 48 : 36;
  return (
    <View aria-hidden style={[s.disc, page && s.pageDisc]}>
      {model === undefined ? (
        <Glyph width={size} height={size} style={{ display: 'block', color: color.ink2 }} />
      ) : (
        <View style={s.art}>
          <ModelArt model={model} />
        </View>
      )}
    </View>
  );
}

// What a list says instead of rows, the same everywhere: a grey disc with an icon in the
// middle of the page, a heading (or the query that found nothing), one sentence, and what
// to do about it when there is something to do.
export function SheetEmpty({
  icon = 'info',
  title,
  query,
  action,
  page = false,
  model,
  children,
}: {
  readonly icon?: IconName;
  readonly title?: string | undefined;
  readonly query?: string | undefined;
  // A way on: a retry, or another place to look.
  readonly action?: ReactNode;
  // All there is on the page: larger and in its middle, its button in the page's own bar
  // (SaveBar's Frame) instead of `action`.
  readonly page?: boolean;
  // A speaker's drawing on the disc instead of an icon.
  readonly model?: string | undefined;
  // The sentence, left out when the heading says it all.
  readonly children?: ReactNode;
}): ReactElement {
  const heading = query ? `“${query}”` : title;
  return (
    <View style={[s.box, page && s.page]}>
      <Disc icon={icon} model={model} page={page} />
      {heading !== undefined && heading !== '' && (
        <Text role="heading" aria-level={2} style={[s.title, page && s.pageTitle]}>
          {heading}
        </Text>
      )}
      {Boolean(children) && (
        <Text {...paragraph} style={[s.text, page && s.pageText, !heading && s.first]}>
          {children}
        </Text>
      )}
      {Boolean(action) && <View style={s.action}>{action}</View>}
    </View>
  );
}
