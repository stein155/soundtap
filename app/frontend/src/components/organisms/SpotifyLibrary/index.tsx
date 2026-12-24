// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import type { ReactElement } from 'react';
import { Icon } from '../../atoms/Icon';
import { FloatingHint } from '../../molecules/FloatingHint';
import { Hero, playStyle } from '../../molecules/Hero';
import { Button } from '../../atoms/Button';
import { Spinner } from '../../atoms/Spinner';
import { StationLogo } from '../../atoms/StationLogo';
import { ListRow } from '../../molecules/ListRow';
import { SheetGroup } from '../../molecules/SheetGroup';
import { ListLoading } from '../../molecules/SheetLoading';
import { PageLoading } from './Loading';
import { useI18n, type I18nKey } from '../../../lib/i18n';
import { initials } from '../../../lib/artwork';
import {
  artistNames,
  artistsOf,
  artworkURL,
  playingTrack,
  type SpotifyAlbum,
  type SpotifyView,
} from '../../../lib/spotify';
import { rowState } from '../../../lib/station';
import type { Player } from '../../../lib/types';
import type { LoadedPage, SpotifyLibrary as Library } from '../../../hooks/useSpotifyLibrary';
import { Episodes } from './Episodes';
import { Home, Ribbon, type OpenSearch } from './Home';
import { Results } from './Results';
import { Invitation, LinkButton, Sentence } from './parts';
import { color } from '../../../ui/tokens';

interface Props {
  readonly library: Library;
  // What the speaker plays: its track's row says so.
  readonly player: Player;
  // The search field is open in the top bar: its results show instead of the home.
  readonly searching: boolean;
  readonly search: OpenSearch;
  // What is tapped is chosen (for an alarm), not played.
  readonly picking?: boolean;
}

const NOT_READY: Record<Exclude<SpotifyView, 'ready'>, I18nKey> = {
  pair: 'spotifyPair',
  reauth: 'spotifyReauth',
  connecting: 'spotifyConnecting',
  unavailable: 'spotifyUnavailable',
};

// How many artists a page offers under its tracks.
const MAX_ARTISTS = 10;

const art = (name: string, path?: string) => (
  <StationLogo src={artworkURL(path) ?? null} initials={initials(name)} />
);

// A long press on a row saves that item, if the page offers saving.
const holdable = (
  library: Library,
  item: { uri: string; name: string; artwork?: string | undefined }
) =>
  library.hold && (() => library.hold?.({ uri: item.uri, name: item.name, artwork: item.artwork }));

// Why the library is not available yet, and what to do about it.
function NotReady({ view }: { readonly view: Exclude<SpotifyView, 'ready'> }) {
  const { t } = useI18n();
  return (
    // "Connect your account" over "Spotify isn't running" contradicted itself.
    <Invitation
      icon={<Icon.spotify width={56} height={56} style={{ display: 'block', color: color.ink }} />}
      title={t(view === 'unavailable' ? 'spUnavailableTitle' : 'spConnectTitle')}
    >
      <Sentence>{t(NOT_READY[view])}</Sentence>
      {view === 'connecting' && <Spinner />}
    </Invitation>
  );
}

// The artists on a page: the way from a song to more of its artist. An artist's own page
// lists them no further.
function PageArtists({ library, page }: { readonly library: Library; readonly page: LoadedPage }) {
  const { t } = useI18n();
  const artists = artistsOf(page.tracks).slice(0, MAX_ARTISTS);
  if (page.context.startsWith('spotify:artist:') || artists.length === 0) return null;
  return (
    <SheetGroup title={t('spotifyArtists')}>
      {artists.map((artist) => (
        <ListRow
          key={artist.uri}
          art={art(artist.name)}
          title={artist.name}
          onPress={() => library.open({ kind: 'artist', uri: artist.uri, title: artist.name })}
        />
      ))}
    </SheetGroup>
  );
}

// An artist's releases, one sideways row per kind, as Stockholm.
function Releases({
  library,
  albums,
}: {
  readonly library: Library;
  readonly albums: SpotifyAlbum[];
}) {
  const { t } = useI18n();
  const groups = [
    ['album', t('spotifyAlbums')],
    ['single', t('spotifySingles')],
    ['compilation', t('spotifyCompilations')],
    ['appears_on', t('spotifyAppearsOn')],
  ] as const;
  return (
    <>
      {groups.map(([group, title]) => (
        <Ribbon
          key={group}
          title={title}
          items={albums.filter((album) => (album.group ?? 'album') === group)}
          sub={(album) => album.releaseDate?.slice(0, 4)}
          onOpen={(album) => library.open({ kind: 'album', uri: album.uri, title: album.name })}
          onHold={library.hold && ((album) => holdable(library, album)?.())}
        />
      ))}
    </>
  );
}

// The next page of a page's tracks or episodes.
function More({ library }: { readonly library: Library }) {
  const { t } = useI18n();
  return (
    <Button
      variant="dashed"
      disabled={library.loadingMore}
      label={library.loadingMore ? t('loading') : undefined}
      onPress={() => {
        void library.loadMore();
      }}
    >
      {library.loadingMore ? <Spinner /> : t('spotifyMore')}
    </Button>
  );
}

// A playlist, album, artist or Liked Songs: play it all, or one track. A podcast lists its
// episodes, each to play on its own: Spotify plays no podcast through.
function PageView({
  library,
  page,
  player,
  picking,
}: {
  readonly library: Library;
  readonly page: LoadedPage;
  readonly player: Player;
  readonly picking: boolean;
}) {
  const { t } = useI18n();
  const playing = playingTrack(page, player.station);
  const cover = artworkURL(page.artwork);
  return (
    <>
      <Hero cover={cover} title={page.title} sub={page.sub}>
        {page.episodes === undefined && (
          <Button
            variant="primary"
            small
            style={playStyle}
            onPress={() => {
              void library.play(undefined, page.context, {
                uri: page.context,
                name: page.title,
                artwork: page.artwork,
              });
            }}
          >
            {!picking && <Icon.play width="12" height="12" aria-hidden="true" />}
            {t(picking ? 'alarmPick' : 'spotifyPlayAll')}
          </Button>
        )}
      </Hero>
      {page.episodes && <Episodes library={library} episodes={page.episodes} player={player} />}
      {page.episodes === undefined && (
        <SheetGroup title={t('spotifyTracks')}>
          {page.tracks.map((track, i) => (
            <ListRow
              key={track.uri}
              art={art(track.name, track.artwork)}
              small
              title={track.name}
              subtitle={artistNames(track.artists)}
              onPress={() =>
                // A track starts its list, which then plays on: the list is what is playing and
                // what a held preset key stores. Naming the track kept its title up after it
                // ended.
                {
                  void library.play(
                    track.uri,
                    page.context,
                    { uri: page.context, name: page.title, artwork: page.artwork },
                    {
                      name: track.name,
                      artist: artistNames(track.artists),
                      artwork: track.artwork,
                    }
                  );
                }
              }
              onHold={holdable(library, track)}
              state={i === playing ? rowState(player.status) : 'idle'}
            />
          ))}
        </SheetGroup>
      )}
      <Releases library={library} albums={page.albums ?? []} />
      <PageArtists library={library} page={page} />
      {(page.next ?? 0) === 0 ? null : <More library={library} />}
    </>
  );
}

// What the library shows: its home or what a search found, an opened page, a retry after a
// failed load, or the page's skeleton while it loads.
function LibraryBody({ library, player, searching, search, picking = false }: Props): ReactElement {
  const { t } = useI18n();
  if (library.trail.length === 0)
    return searching ? (
      <Results library={library} player={player} picking={picking} />
    ) : (
      <Home library={library} search={search} picking={picking} />
    );
  if (library.page)
    return <PageView library={library} page={library.page} player={player} picking={picking} />;
  // The load failed and is over: offer it again instead of a spinner.
  if (library.error) return <LinkButton onPress={library.retry}>{t('reconnect')}</LinkButton>;
  return <PageLoading />;
}

// The Spotify tab's body. One skeleton stands from the opening until the home list is
// there: the session's and the list's each had one of their own, and the second started
// over, blank for a moment, under the search row that came in above it.
export function SpotifyLibrary(props: Props): ReactElement {
  const { library, searching } = props;
  const homeWaits =
    library.view === 'ready' && library.trail.length === 0 && !searching && !library.homeLoaded;
  if (!library.statusLoaded || homeWaits) return <ListLoading />;
  if (library.view !== 'ready') return <NotReady view={library.view} />;
  return (
    <>
      <LibraryBody {...props} />
      {library.error !== '' && (
        <FloatingHint error role="alert">
          {library.error}
        </FloatingHint>
      )}
    </>
  );
}
