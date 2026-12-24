// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import type { ReactElement } from 'react';
import { Button } from '../../atoms/Button';
import { StationLogo } from '../../atoms/StationLogo';
import { ListRow } from '../../molecules/ListRow';
import { EntryRow, SearchEntry } from '../../molecules/SearchEntry';
import { SheetEmpty } from '../../molecules/SheetEmpty';
import { SheetGroup } from '../../molecules/SheetGroup';
import { ListLoading } from '../../molecules/SheetLoading';
import type { SpotifyLibrary as Library } from '../../../hooks/useSpotifyLibrary';
import { useI18n } from '../../../lib/i18n';
import { initials } from '../../../lib/artwork';
import {
  SPOTIFY_SEARCH_URL,
  artistNames,
  artworkURL,
  type SpotifyAlbum,
  type SpotifyFound,
  type SpotifyPlaylist,
  type SpotifyTrack,
} from '../../../lib/spotify';
import { rowState } from '../../../lib/station';
import type { Player } from '../../../lib/types';
import { Episodes } from './Episodes';
import { Ribbon } from './Home';

// The songs found. A song plays on its own: there is no list around it to play on in.
function Songs({
  library,
  tracks,
  player,
}: {
  readonly library: Library;
  readonly tracks: SpotifyTrack[];
  readonly player: Player;
}): ReactElement | null {
  const { t } = useI18n();
  if (tracks.length === 0) return null;
  return (
    <SheetGroup title={t('spotifyTracks')}>
      {tracks.map((track) => {
        const item = { uri: track.uri, name: track.name, artwork: track.artwork };
        const artist = artistNames(track.artists);
        return (
          <ListRow
            key={track.uri}
            art={
              <StationLogo
                src={artworkURL(track.artwork) ?? null}
                initials={initials(track.name)}
              />
            }
            small
            title={track.name}
            subtitle={artist}
            onPress={() => {
              void library.play(track.uri, undefined, item, {
                name: track.name,
                artist,
                artwork: track.artwork,
              });
            }}
            onHold={library.hold && (() => library.hold?.(item))}
            state={track.uri === player.station?.tuneInId ? rowState(player.status) : 'idle'}
          />
        );
      })}
    </SheetGroup>
  );
}

// What a search found. The artists stand first, as one low row: under ten songs nobody saw
// them. A pick for an alarm or a scene leaves the podcasts out: neither can start
// an episode.
function Found({
  library,
  found,
  player,
  picking,
}: {
  readonly library: Library;
  readonly found: SpotifyFound;
  readonly player: Player;
  readonly picking: boolean;
}): ReactElement {
  const { t } = useI18n();
  const hold = (item: SpotifyAlbum | SpotifyPlaylist) =>
    library.hold?.({ uri: item.uri, name: item.name, artwork: item.artwork });
  return (
    <>
      <Ribbon
        title={t('spotifyArtists')}
        items={found.artists}
        round
        onOpen={(item) => library.open({ kind: 'artist', uri: item.uri, title: item.name })}
      />
      <Songs library={library} tracks={found.tracks} player={player} />
      <Ribbon
        title={t('spotifyAlbums')}
        items={found.albums}
        sub={(album) => artistNames(album.artists)}
        onOpen={(item) => library.open({ kind: 'album', uri: item.uri, title: item.name })}
        onHold={library.hold && hold}
      />
      <Ribbon
        title={t('spotifyPlaylists')}
        items={found.playlists}
        sub={(playlist) => playlist.owner}
        onOpen={(item) => library.open({ kind: 'playlist', uri: item.uri, title: item.name })}
        onHold={library.hold && hold}
      />
      {!picking && (
        <>
          <Ribbon
            title={t('spotifyShows')}
            items={found.shows ?? []}
            sub={(show) => show.publisher}
            onOpen={(item) => library.open({ kind: 'show', uri: item.uri, title: item.name })}
          />
          <Episodes library={library} episodes={found.episodes ?? []} player={player} withShow />
        </>
      )}
    </>
  );
}

// The body under the search field: what was found, or why there is nothing and the way to
// the same search in Spotify's own app.
export function Results({
  library,
  player,
  picking = false,
}: {
  readonly library: Library;
  readonly player: Player;
  readonly picking?: boolean;
}): ReactElement | null {
  const { t } = useI18n();
  const { query, found, searching, failed, empty, retry } = library.search;
  if (searching) return <ListLoading />;
  if (!failed && !empty)
    return found && <Found library={library} found={found} player={player} picking={picking} />;
  return (
    <>
      {failed ? (
        <SheetEmpty
          icon="wifiOff"
          title="Spotify"
          action={
            <Button variant="stockholm" onPress={retry}>
              {t('reconnect')}
            </Button>
          }
        >
          {t('spotifySearchFailed')}
        </SheetEmpty>
      ) : (
        <SheetEmpty icon="search" query={query}>
          {t('spotifyNoResults')}
        </SheetEmpty>
      )}
      <EntryRow>
        <SearchEntry
          label={t('searchSpotifyApp')}
          href={`${SPOTIFY_SEARCH_URL}/${encodeURIComponent(query.trim())}`}
        />
      </EntryRow>
    </>
  );
}
