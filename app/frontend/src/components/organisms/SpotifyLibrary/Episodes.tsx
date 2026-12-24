// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import type { ReactElement } from 'react';
import { StationLogo } from '../../atoms/StationLogo';
import { ListRow } from '../../molecules/ListRow';
import { SheetGroup } from '../../molecules/SheetGroup';
import type { SpotifyLibrary as Library } from '../../../hooks/useSpotifyLibrary';
import { initials } from '../../../lib/artwork';
import { useI18n } from '../../../lib/i18n';
import { dayText, lengthText, line } from '../../../lib/podcasts';
import { artworkURL, type SpotifyEpisode } from '../../../lib/spotify';
import { rowState } from '../../../lib/station';
import type { Player } from '../../../lib/types';

// Spotify gives a day as YYYY-MM-DD, or only the year or month for old episodes: those say
// no day.
const released = (date: string | undefined): number | undefined =>
  date?.length === 10 ? Date.parse(`${date}T00:00`) : undefined;

// Whether the speaker plays this episode. It has no URI there (no preset can hold it), so it
// goes by its name, and by its show's where both name one: two shows have episodes named alike.
const plays = (episode: SpotifyEpisode, station: Player['station']): boolean =>
  episode.name === station?.track &&
  (!episode.show?.name || !station.artist || episode.show.name === station.artist);

// A Spotify podcast's episodes, in the same lines as SoundTap's own podcasts. An episode
// plays on its own, as a song found does; Spotify plays no podcast on after it. withShow:
// the list mixes shows, so each row names its own.
export function Episodes({
  library,
  episodes,
  player,
  withShow = false,
}: {
  readonly library: Library;
  readonly episodes: SpotifyEpisode[];
  readonly player: Player;
  readonly withShow?: boolean;
}): ReactElement | null {
  const { t, lang } = useI18n();
  if (episodes.length === 0) return null;
  return (
    <SheetGroup title={t('podEpisodes')}>
      {episodes.map((episode) => (
        <ListRow
          key={episode.uri}
          art={
            <StationLogo
              src={artworkURL(episode.artwork) ?? null}
              initials={initials(episode.name)}
            />
          }
          small
          title={episode.name}
          subtitle={line(
            withShow ? (episode.show?.name ?? '') : '',
            dayText(released(episode.releaseDate), lang),
            lengthText(episode.durationMs, t)
          )}
          onPress={() => {
            void library.play(
              episode.uri,
              undefined,
              { uri: episode.uri, name: episode.name, artwork: episode.artwork },
              { name: episode.name, artist: episode.show?.name ?? '', artwork: episode.artwork }
            );
          }}
          state={plays(episode, player.station) ? rowState(player.status) : 'idle'}
        />
      ))}
    </SheetGroup>
  );
}
