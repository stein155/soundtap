// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { Suspense, useState, type ReactElement, type ReactNode } from 'react';
import { StyleSheet, Text, View } from 'react-native';
import { Icon } from '../../atoms/Icon';
import { Card, Rail, SectionRow } from '../../molecules/Rail';
import { RailLoading } from '../../molecules/Rail/RailLoading';
import { useI18n } from '../../../lib/i18n';
import { serviceName } from '../../../lib/playback';
import { logoURL } from '../../../lib/artwork';
import { recentSpotifyName } from '../../../lib/spotify';
import type { RecentItem } from '../../../lib/recent';
import type { SearchMode } from '../SearchSheet';
import { ScenesLoading } from '../Scenes/Loading';
import { RecentActions } from './loadRecentActions';
import { Tap } from '../../../ui/Tap';
import { asDiv, color, inheritFont, radius, weight } from '../../../ui/tokens';

const s = StyleSheet.create({
  list: { ...asDiv, backgroundColor: color.surface },
  row: {
    ...asDiv,
    flexDirection: 'row',
    alignItems: 'center',
    gap: 14,
    minHeight: 68,
    paddingVertical: 12,
    paddingHorizontal: 16,
    cursor: 'pointer',
  },
  between: { borderTopWidth: 1, borderStyle: 'solid', borderColor: color.border },
  pressed: { backgroundColor: color.press },
  tile: {
    width: 44,
    height: 44,
    flexShrink: 0,
    borderRadius: radius,
    alignItems: 'center',
    justifyContent: 'center',
  },
  tunein: { backgroundColor: '#1c203c' },
  text: { ...asDiv, flexGrow: 1, flexShrink: 1, flexBasis: '0%', minWidth: 0 },
  name: { ...inheritFont, ...weight(600), fontSize: 15, color: color.ink },
  sub: { ...inheritFont, ...weight(400), marginTop: 2, fontSize: 12, color: color.ink3 },
  home: { ...asDiv },
});

// TuneIn's mark in its teal on its dark blue tile, in both themes; only the search shows it
// plain.
const TUNEIN_MARK = { width: '72%', style: { display: 'block', color: '#63d3c6' } } as const;
const CHEVRON = { width: 18, height: 18, style: { display: 'block', color: color.ink3 } } as const;

// One service: its tile, its name and what it offers.
function Service({
  tile,
  name,
  sub,
  first,
  onPress,
}: {
  readonly tile: ReactElement;
  readonly name: string;
  readonly sub: string;
  readonly first: boolean;
  readonly onPress: () => void;
}) {
  return (
    <View role="listitem">
      <Tap onPress={onPress} style={[s.row, !first && s.between]} pressedStyle={s.pressed}>
        {tile}
        <View style={s.text}>
          <Text style={s.name}>{name}</Text>
          <Text style={s.sub}>{sub}</Text>
        </View>
        <Icon.chevron {...CHEVRON} />
      </Tap>
    </View>
  );
}

// The rail shows the newest few; the heading opens them all.
const RAIL_ITEMS = 10;

interface Props {
  // The scenes, first on the page.
  readonly scenes?: ReactNode;
  readonly recent: RecentItem[];
  // True while the speaker's history is still being read: the rail shows its skeleton.
  readonly recentLoading?: boolean;
  readonly speaker: string;
  readonly onPlayRecent: (item: RecentItem) => void;
  readonly onRemoveRecent: (item: RecentItem) => void;
  // Puts an entry on a preset; left out while there is no room to store it on.
  readonly onHoldRecent?: ((item: RecentItem) => void) | undefined;
  readonly onAllRecent: () => void;
  readonly onSearch: (mode: SearchMode) => void;
}

// The music services, each a way into its page.
function Services({ onSearch }: Pick<Props, 'onSearch'>) {
  const { t } = useI18n();
  return (
    <View role="region" aria-labelledby="home-services">
      <SectionRow id="home-services" title={t('services')} />
      <View role="list" aria-labelledby="home-services" style={s.list}>
        <Service
          first
          tile={
            <View aria-hidden style={[s.tile, s.tunein]}>
              <Icon.tuneinMark {...TUNEIN_MARK} />
            </View>
          }
          name={t('findNew')}
          sub={t('findNewSub')}
          onPress={() => onSearch({})}
        />
      </View>
    </View>
  );
}

// One tile of the rail: a tap plays it again, a long press (or the ⋯ the keyboard finds)
// opens what else can be done.
function RecentCard({
  item,
  speaker,
  onPlay,
  onMore,
}: {
  readonly item: RecentItem;
  readonly speaker: string;
  readonly onPlay: () => void;
  readonly onMore: () => void;
}) {
  const { t } = useI18n();
  const name = recentSpotifyName(item.spotifyUri, item.name, t);
  return (
    <Card
      name={name}
      sub={serviceName(item.source, t, '')}
      src={logoURL({ logo: item.art, tuneInId: item.tuneInId }, speaker)}
      onPress={onPlay}
      onLongPress={onMore}
      more={{ label: t('moreFor', { name }), onPress: onMore }}
    />
  );
}

// The start page, stock's Just for You: the scenes, what was played recently (tap to play it
// again; the heading opens the whole list) and the music services. The presets are behind
// the top bar's button.
export function HomeContent({
  scenes,
  recent,
  recentLoading = false,
  speaker,
  onPlayRecent,
  onRemoveRecent,
  onHoldRecent,
  onAllRecent,
  onSearch,
}: Props): ReactElement {
  const { t } = useI18n();
  const [actionsFor, setActionsFor] = useState<RecentItem | null>(null);
  // The sheet stays once it was asked for: it slides away after its entry is gone.
  const [asked, setAsked] = useState(false);
  if (actionsFor && !asked) setAsked(true);
  return (
    <View style={s.home}>
      {scenes !== undefined && <Suspense fallback={<ScenesLoading />}>{scenes}</Suspense>}
      {recent.length === 0 && recentLoading && (
        <View role="region" aria-labelledby="home-recent">
          <SectionRow id="home-recent" title={t('recentlyPlayed')} />
          <RailLoading />
        </View>
      )}
      {recent.length > 0 && (
        <View role="region" aria-labelledby="home-recent">
          <SectionRow id="home-recent" title={t('recentlyPlayed')} onPress={onAllRecent} />
          {/* A list of its own: each card holds two buttons, play and ⋯. */}
          <Rail labelledBy="home-recent">
            {recent.slice(0, RAIL_ITEMS).map((item) => (
              <RecentCard
                key={item.key}
                item={item}
                speaker={speaker}
                onPlay={() => onPlayRecent(item)}
                onMore={() => setActionsFor(item)}
              />
            ))}
          </Rail>
        </View>
      )}

      <Services onSearch={onSearch} />
      {asked && (
        <Suspense fallback={null}>
          <RecentActions
            item={actionsFor}
            speaker={speaker}
            onClose={() => setActionsFor(null)}
            onPlay={onPlayRecent}
            onHold={onHoldRecent}
            onRemove={onRemoveRecent}
          />
        </Suspense>
      )}
    </View>
  );
}
