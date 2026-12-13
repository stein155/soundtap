// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import type { ReactNode, ReactElement } from 'react';
import { StyleSheet, Text, View } from 'react-native';
import { HoldKey } from '../../atoms/HoldKey';
import { Icon } from '../../atoms/Icon';
import { useI18n } from '../../../lib/i18n';
import { Tap } from '../../../ui/Tap';
import { isTV } from '../../../ui/tv';
import {
  asDiv,
  bleed,
  color,
  ellipsis,
  gutter,
  inheritFont,
  noWrap,
  radius,
  radiusSm,
  weight,
  fadeColours,
  css,
} from '../../../ui/tokens';
import { useAfterRow } from '../SetMenu';

interface Props {
  // Left of the title: a logo or cover. Folders have none.
  readonly art?: ReactNode;
  readonly title: string;
  readonly subtitle?: string;
  readonly onPress: () => void;
  // What a long press does: save it on a preset, as a drag onto a preset in Stockholm.
  readonly onHold?: (() => void) | undefined;
  // A track: the smaller cover.
  readonly small?: boolean;
}

// The design's browse row: white across the page, a rounded square picture, the name in
// the weight of a title and a faint line between rows. The row is the button. A track's
// row is lower, as its cover is, and a folder's lower still: no picture, a chevron on the
// right.
const s = StyleSheet.create({
  row: {
    ...asDiv,
    flexDirection: 'row',
    alignItems: 'center',
    gap: 14,
    minHeight: 64,
    paddingVertical: 8,
    paddingHorizontal: gutter,
    marginHorizontal: bleed,
    width: css('calc(100% + 2 * var(--page-gutter, 0px))'),
    backgroundColor: color.surface,
    ...fadeColours,
  },
  small: { minHeight: 60 },
  folder: { minHeight: 52, paddingVertical: 0 },
  // The faint line from a row to the one above it, inside the row's height.
  after: { borderTopWidth: 1, borderStyle: 'solid', borderTopColor: color.border },
  hovered: { backgroundColor: color.surface2 },
  art: {
    ...asDiv,
    position: 'relative',
    width: 48,
    height: 48,
    flexShrink: 0,
    alignItems: 'center',
    justifyContent: 'center',
    overflow: 'hidden',
    borderRadius: radius,
    backgroundColor: color.surface,
  },
  smallArt: { width: 44, height: 44, borderRadius: radiusSm },
  text: {
    ...asDiv,
    flexGrow: 1,
    flexShrink: 1,
    flexBasis: '0%',
    minWidth: 0,
    flexDirection: 'column',
  },
  title: {
    ...inheritFont,
    ...noWrap,
    ...ellipsis,
    overflow: 'hidden',
    fontSize: 15,
    ...weight(600),
    color: color.ink,
  },
  plain: weight(400),
  subtitle: {
    ...inheritFont,
    ...noWrap,
    ...ellipsis,
    overflow: 'hidden',
    fontSize: 12,
    ...weight(400),
    color: color.ink3,
  },
  grow: { flexGrow: 1, flexShrink: 1, flexBasis: '0%', minWidth: 0 },
  withMore: {
    ...asDiv,
    flexDirection: 'row',
    alignItems: 'center',
    backgroundColor: color.surface,
  },
  more: {
    ...asDiv,
    flexShrink: 0,
    width: 52,
    height: 52,
    marginRight: 4,
    alignItems: 'center',
    justifyContent: 'center',
  },
  chevron: { ...asDiv, flexShrink: 0 },
});

// How long a press is held before it is a hold, as the presets.
const HOLD_MS = 550;

// A row in a browse list: a station, a category, a playlist, a track. A row without a
// picture is a folder: plain, with a chevron to what it opens.
export function ListRow({
  art,
  title,
  subtitle,
  onPress,
  onHold,
  small = false,
}: Props): ReactElement {
  const { t } = useI18n();
  const after = useAfterRow();
  const hasArt = Boolean(art);
  const folder = !hasArt;
  // A remote cannot hold a row: on a TV the hold's action is a button beside it.
  const more = isTV() && onHold !== undefined;
  const row = (
    <Tap
      onPress={onPress}
      onLongPress={onHold}
      delayLongPress={HOLD_MS}
      style={[s.row, small && s.small, folder && s.folder, after && s.after, more && s.grow]}
      hoveredStyle={s.hovered}
    >
      {hasArt && <View style={[s.art, small && s.smallArt]}>{art}</View>}
      <View style={s.text}>
        <Text numberOfLines={1} style={[s.title, folder && s.plain]}>
          {title}
        </Text>
        {subtitle !== undefined && subtitle !== '' && (
          <Text numberOfLines={1} style={s.subtitle}>
            {subtitle}
          </Text>
        )}
      </View>
      {folder && (
        <View style={s.chevron}>
          <Icon.chevron width={18} height={18} style={{ display: 'block', color: color.ink3 }} />
        </View>
      )}
    </Tap>
  );
  if (!more) return row;
  return (
    <View style={s.withMore}>
      {row}
      <HoldKey label={t('moreFor', { name: title })} onPress={onHold} style={s.more} />
    </View>
  );
}
