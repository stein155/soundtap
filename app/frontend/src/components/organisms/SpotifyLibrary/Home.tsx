// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import type { ReactElement } from 'react';
import { Icon } from '../../atoms/Icon';
import { View } from 'react-native';
import { Card, Rail, SectionRow } from '../../molecules/Rail';
import { r as railLook } from '../../molecules/Rail/look';
import { ConfirmAction } from '../../molecules/ConfirmAction';
import { EntryRow, SearchEntry } from '../../molecules/SearchEntry';
import { SetItem } from '../../molecules/SetItem';
import { SetMenu } from '../../molecules/SetMenu';
import type { SpotifyLibrary as Library } from '../../../hooks/useSpotifyLibrary';
import { useI18n } from '../../../lib/i18n';
import { artworkURL, recentSpotifyName } from '../../../lib/spotify';
import { Account, LinkButton } from './parts';
import { color } from '../../../ui/tokens';

interface TileItem {
  uri: string;
  name: string;
  artwork?: string;
}

// A titled row of tiles that scrolls sideways, as Stockholm shows each part of Spotify.
export function Ribbon<T extends TileItem>({
  title,
  items,
  sub,
  round,
  onOpen,
  onHold,
}: {
  readonly title: string;
  readonly items: T[];
  readonly sub?: (item: T) => string | undefined;
  // Round tiles, as an artist's.
  readonly round?: boolean | undefined;
  readonly onOpen: (item: T) => void;
  readonly onHold?: ((item: T) => void) | undefined;
}): ReactElement | null {
  if (items.length === 0) return null;
  return (
    <View style={railLook.ribbon}>
      <SectionRow title={title} ribbon />
      <Rail label={title} ribbon>
        {items.map((item) => (
          <Card
            key={item.uri}
            name={item.name}
            sub={sub?.(item)}
            src={artworkURL(item.artwork)}
            size={round === true ? 'round' : 'ribbon'}
            onPress={() => onOpen(item)}
            onLongPress={onHold && (() => onHold(item))}
          />
        ))}
      </Rail>
    </View>
  );
}

// Opens the search field; takeFocus when the field just went away while focused.
export interface OpenSearch {
  open: () => void;
  takeFocus: boolean;
}

// The library's top level, laid out as Stockholm's: the search bar, a ribbon per part, the
// songs as a row under them. Stockholm's featured, genre and chart ribbons need Spotify's
// catalogue, which this session cannot read. A pick for an alarm or a scene leaves the podcasts
// out: neither can start an episode.
export function Home({
  library,
  search,
  picking = false,
}: {
  readonly library: Library;
  readonly search: OpenSearch;
  readonly picking?: boolean;
}): ReactElement {
  const { t } = useI18n();
  const hold = (item: TileItem) =>
    library.hold?.({ uri: item.uri, name: item.name, artwork: item.artwork });
  return (
    <>
      <EntryRow>
        <SearchEntry
          label={t('searchSpotify')}
          onPress={search.open}
          takeFocus={search.takeFocus}
        />
      </EntryRow>
      <Ribbon
        title={t('spotifyRecent')}
        items={library.recent.map((item) => ({
          ...item,
          name: recentSpotifyName(item.uri, item.name, t),
        }))}
        onOpen={(item) => library.open({ kind: item.kind, uri: item.uri, title: item.name })}
        onHold={library.hold && hold}
      />
      <Ribbon
        title={t('spPlaylists')}
        items={library.playlists}
        sub={(playlist) => playlist.owner}
        onOpen={(item) => library.open({ kind: 'playlist', uri: item.uri, title: item.name })}
        onHold={library.hold && hold}
      />
      <Ribbon
        title={t('spotifyFollowing')}
        items={library.following}
        round
        onOpen={(item) => library.open({ kind: 'artist', uri: item.uri, title: item.name })}
      />
      <Ribbon
        title={t('spotifyFollowedShows')}
        items={picking ? [] : library.shows}
        sub={(show) => show.publisher}
        onOpen={(item) => library.open({ kind: 'show', uri: item.uri, title: item.name })}
      />
      <SetMenu>
        <SetItem
          icon="heart"
          label={t('spotifyLiked')}
          onPress={() => library.open({ kind: 'liked', title: t('spotifyLiked') })}
        />
      </SetMenu>
      <ConfirmAction
        destructive
        label={t('spDisconnect')}
        warning={t('spotifyDisconnectConfirm')}
        confirmLabel={t('spDisconnect')}
        onConfirm={library.disconnect}
        trigger={(ask) => (
          <Account
            icon={
              <Icon.spotify
                width={16}
                height={16}
                style={{ display: 'block', color: color.ink3 }}
              />
            }
            name={t('spConnected')}
          >
            <LinkButton onPress={ask}>{t('spDisconnect')}</LinkButton>
          </Account>
        )}
      />
    </>
  );
}
