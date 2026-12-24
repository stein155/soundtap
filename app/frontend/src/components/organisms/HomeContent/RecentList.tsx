// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { useState, type ReactElement } from 'react';
import { Text, View } from 'react-native';
import { SheetEmpty } from '../../molecules/SheetEmpty';
import { Icon } from '../../atoms/Icon';
import { Art, artLook } from '../../molecules/Art';
import { HOLD_MS } from '../../../hooks/useLongPress';
import { useI18n } from '../../../lib/i18n';
import { logoURL } from '../../../lib/artwork';
import { recentSpotifyName } from '../../../lib/spotify';
import type { RecentItem } from '../../../lib/recent';
import { Tap } from '../../../ui/Tap';
import { color } from '../../../ui/tokens';
import { RecentActions } from './RecentActions';
import { glyph, rl } from './look';
import { recentLine } from './recentLine';

interface Props {
  readonly recent: RecentItem[];
  readonly speaker: string;
  readonly onPlayRecent: (item: RecentItem) => void;
  readonly onRemoveRecent: (item: RecentItem) => void;
  // Puts an entry on a preset; left out while there is no room to store it on.
  readonly onHoldRecent?: ((item: RecentItem) => void) | undefined;
}

interface RowProps {
  readonly item: RecentItem;
  readonly first: boolean;
  readonly speaker: string;
  readonly onPlay: () => void;
  readonly onMore: () => void;
}

// One entry: a tap plays it again, a long press or the ⋯ opens what else can be done.
function RecentRow({ item, first, speaker, onPlay, onMore }: RowProps): ReactElement {
  const { t, lang } = useI18n();
  const name = recentSpotifyName(item.spotifyUri, item.name, t);
  return (
    <View role="listitem" style={[rl.row, !first && rl.between]}>
      <Tap
        onPress={onPlay}
        onLongPress={onMore}
        delayLongPress={HOLD_MS}
        style={rl.play}
        pressedStyle={rl.pressed}
        focusStyle={rl.inside}
      >
        <Art
          src={logoURL({ logo: item.art, tuneInId: item.tuneInId }, speaker)}
          name={name}
          look={artLook.row}
        />
        <View style={rl.text}>
          <Text numberOfLines={1} style={rl.name}>
            {name}
          </Text>
          <Text numberOfLines={1} style={rl.line}>
            {recentLine(item, lang, t)}
          </Text>
        </View>
      </Tap>
      <Tap
        label={t('moreFor', { name })}
        popup="dialog"
        onPress={onMore}
        style={rl.more}
        pressedStyle={rl.pressed}
        focusStyle={rl.inside}
      >
        <Icon.more {...glyph(18, color.ink3)} />
      </Tap>
    </View>
  );
}

// Everything played recently, newest first.
export function RecentList({
  recent,
  speaker,
  onPlayRecent,
  onRemoveRecent,
  onHoldRecent,
}: Props): ReactElement {
  const { t } = useI18n();
  const [actionsFor, setActionsFor] = useState<RecentItem | null>(null);
  // The section or page above already says what list this is: no heading of its own.
  if (recent.length === 0) return <SheetEmpty icon="clock">{t('recentlyPlayedEmpty')}</SheetEmpty>;
  return (
    <>
      <View role="list" aria-label={t('recentlyPlayed')} style={rl.list}>
        {recent.map((item, i) => (
          <RecentRow
            key={item.key}
            item={item}
            first={i === 0}
            speaker={speaker}
            onPlay={() => onPlayRecent(item)}
            onMore={() => setActionsFor(item)}
          />
        ))}
      </View>
      <RecentActions
        item={actionsFor}
        speaker={speaker}
        onClose={() => setActionsFor(null)}
        onPlay={onPlayRecent}
        onHold={onHoldRecent}
        onRemove={onRemoveRecent}
      />
    </>
  );
}
