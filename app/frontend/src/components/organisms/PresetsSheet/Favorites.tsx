// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import type { ReactElement } from 'react';
import { Art, artLook } from '../../molecules/Art';
import { HoldKey } from '../../atoms/HoldKey';
import { Icon } from '../../atoms/Icon';
import { useI18n } from '../../../lib/i18n';
import { logoURL } from '../../../lib/artwork';
import type { RecentItem } from '../../../lib/recent';
import { Animated, Text, View } from 'react-native';
import { useBreathe } from '../../../ui/motion';
import { paragraph } from '../../../ui/roles';
import { Tap } from '../../../ui/Tap';
import { color } from '../../../ui/tokens';
import { SectionBar } from './parts';
import { p } from './look';

export interface FavoriteActions {
  // The speaker's list; the first is the favorite, anything after it is from before the list
  // offered one and stays out of sight.
  readonly items: RecentItem[];
  // The speaker has not said yet which favorite it has.
  readonly loading?: boolean;
  // Saves what is held, or else what plays, in place of the favorite.
  readonly onAdd: () => void;
  readonly onPlay: (item: RecentItem) => void;
  readonly onRemove: (item: RecentItem) => void;
  // Whether what plays can be the favorite; left out, whatever a preset can hold can.
  readonly canAdd?: boolean;
}

interface Props extends FavoriteActions {
  readonly speaker: string;
  readonly canAdd: boolean;
  readonly saving: boolean;
  readonly close: () => void;
}

// The one favorite beside the six presets. A tap plays it; a long press saves what plays in
// its place, as on a preset; while a browse list holds something, a tap saves that.
const GHOST_TILE = { width: 48, height: 48 };
const GHOST_NAME = { width: '48%' } as const;

// The favorite's place while the speaker has not answered, as the presets' own: grey in the
// shape of the row, where it said Empty for a moment after another speaker was picked.
function FavoriteLoading() {
  const breathe = useBreathe(1800);
  return (
    <Animated.View aria-hidden style={[p.main, p.favMain, breathe]}>
      <View style={[p.ghostTile, GHOST_TILE]} />
      <View style={p.ghostText}>
        <View style={[p.ghostBar, GHOST_NAME]} />
        <View style={[p.ghostBar, p.ghostSub]} />
      </View>
    </Animated.View>
  );
}

// The favorite's picture and name, or what an empty one says.
function FavoriteLabel({
  item,
  speaker,
}: {
  readonly item: RecentItem | undefined;
  readonly speaker: string;
}): ReactElement {
  const { t } = useI18n();
  return (
    <>
      {item ? (
        <Art
          src={logoURL({ logo: item.art, tuneInId: item.tuneInId }, speaker)}
          name={item.name}
          look={artLook.favourite}
        />
      ) : (
        <View aria-hidden style={[p.empty, { width: 48, height: 48 }]} />
      )}
      <View style={p.text}>
        <Text numberOfLines={1} style={[p.name, !item && p.open]}>
          {item ? item.name : t('presetOpen')}
        </Text>
        {item && <Text style={p.source}>{item.spotifyUri ? 'Spotify' : 'TuneIn'}</Text>}
      </View>
    </>
  );
}

export function Favorites({
  items,
  loading = false,
  speaker,
  canAdd,
  saving,
  close,
  onAdd,
  onPlay,
  onRemove,
}: Props): ReactElement {
  const { t } = useI18n();
  const item = items.at(0);
  const save = () => {
    onAdd();
    if (saving) close();
  };
  const hold = canAdd && !saving ? save : undefined;
  const tap = () => {
    if (saving) {
      save();
      return;
    }
    if (!item) return;
    onPlay(item);
    close();
  };
  return (
    <View role="region" aria-labelledby="pfav-title">
      <SectionBar id="pfav-title" title={t('favorite')} />
      <View
        role="list"
        aria-labelledby="pfav-title"
        aria-busy={loading || undefined}
        style={p.rows}
      >
        <View role="listitem" style={p.row}>
          {loading ? (
            <FavoriteLoading />
          ) : (
            <Tap
              onPress={tap}
              onLongPress={hold}
              style={[p.main, p.favMain]}
              pressedStyle={p.pressed}
            >
              <FavoriteLabel item={item} speaker={speaker} />
            </Tap>
          )}
          <HoldKey label={t('moreFor', { name: t('favorite') })} onPress={hold} style={p.remove} />
          {item && !saving && (
            <Tap
              label={t('removeWhat', { name: item.name })}
              onPress={() => onRemove(item)}
              style={p.remove}
            >
              <Icon.close width={18} height={18} style={{ display: 'block', color: color.ink3 }} />
            </Tap>
          )}
        </View>
      </View>
      <Text {...paragraph} style={p.note}>
        {t('favoriteNote')}
      </Text>
    </View>
  );
}
