// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import type { ReactNode, ReactElement } from 'react';
import { StyleSheet, Text, View } from 'react-native';
import { EqualizerBars } from '../../atoms/EqualizerBars';
import { HoldKey } from '../../atoms/HoldKey';
import { Icon } from '../../atoms/Icon';
import { Spinner } from '../../atoms/Spinner';
import { useI18n } from '../../../lib/i18n';
import type { RowState } from '../../../lib/station';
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
  wrapAnywhere,
  wrapNormal,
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
  // It plays or is about to: marked as a preset that does.
  readonly state?: RowState | undefined;
  // A row without a picture that is no folder: an episode that has no cover of its own.
  readonly bare?: boolean;
  // The title may take a second line before it is cut off: an episode's, which says in
  // its last words what it is about.
  readonly twoLines?: boolean;
  // Done with (an episode heard to its end): its title steps back.
  readonly faded?: boolean | undefined;
  // How far it is, from 0 to 1, as a line under its text.
  readonly progress?: number | null | undefined;
  // What a screen reader says in place of the row's words: that it plays, where only a
  // picture shows it.
  readonly label?: string | undefined;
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
  active: { boxShadow: `inset 3px 0 0 ${color.ink}` },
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
  // Over the one line the title starts from; a word longer than the row breaks.
  wrap: { ...wrapNormal, ...wrapAnywhere },
  faded: { color: color.ink3 },
  track: {
    ...asDiv,
    height: 3,
    marginTop: 8,
    borderRadius: 2,
    overflow: 'hidden',
    backgroundColor: color.surface3,
  },
  part: { height: 3, borderRadius: 2, backgroundColor: color.ink },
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

// The end of a row: what a folder opens, or that this one plays or is about to.
function Tail({ folder, state }: { readonly folder: boolean; readonly state: RowState }) {
  if (state === 'playing') return <EqualizerBars />;
  if (state === 'starting') return <Spinner small />;
  if (!folder) return null;
  return (
    <View style={s.chevron}>
      <Icon.chevron width={18} height={18} style={{ display: 'block', color: color.ink3 }} />
    </View>
  );
}

// A row's words: its name, a line about it, and how far it is.
function Words({
  title,
  subtitle,
  plain,
  twoLines,
  faded,
  progress,
}: Pick<Props, 'title' | 'faded' | 'progress'> & {
  readonly subtitle: string | undefined;
  readonly plain: boolean;
  readonly twoLines: boolean;
}) {
  return (
    <View style={s.text}>
      <Text
        numberOfLines={twoLines ? 2 : 1}
        style={[s.title, plain && s.plain, twoLines && s.wrap, faded === true && s.faded]}
      >
        {title}
      </Text>
      {subtitle !== undefined && subtitle !== '' && (
        <Text numberOfLines={1} style={s.subtitle}>
          {subtitle}
        </Text>
      )}
      {typeof progress === 'number' && (
        <View aria-hidden style={s.track}>
          <View style={[s.part, { width: `${Math.round(progress * 100)}%` }]} />
        </View>
      )}
    </View>
  );
}

// A row in a browse list: a station, a category, a playlist, a track. A row without a
// picture is a folder: plain, with a chevron to what it opens, unless it is bare.
export function ListRow({
  art,
  title,
  subtitle,
  onPress,
  onHold,
  small = false,
  state = 'idle',
  bare = false,
  twoLines = false,
  faded,
  progress,
  label,
}: Props): ReactElement {
  const { t } = useI18n();
  const after = useAfterRow();
  const hasArt = Boolean(art);
  const folder = !hasArt && !bare;
  // A remote cannot hold a row: on a TV the hold's action is a button beside it.
  const more = isTV() && onHold !== undefined;
  const row = (
    <Tap
      label={label}
      busy={state === 'starting'}
      onPress={onPress}
      onLongPress={onHold}
      delayLongPress={HOLD_MS}
      style={[
        s.row,
        small && s.small,
        folder && s.folder,
        after && s.after,
        more && s.grow,
        state !== 'idle' && s.active,
      ]}
      hoveredStyle={s.hovered}
    >
      {hasArt && <View style={[s.art, small && s.smallArt]}>{art}</View>}
      <Words {...{ title, subtitle, twoLines, faded, progress }} plain={folder} />
      <Tail folder={folder} state={state} />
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
