// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import type { ReactElement } from 'react';
import { Button } from '../../atoms/Button';
import { StationLogo } from '../../atoms/StationLogo';
import { ListRow } from '../../molecules/ListRow';
import { SheetEmpty } from '../../molecules/SheetEmpty';
import { SheetGroup } from '../../molecules/SheetGroup';
import { ListLoading } from '../../molecules/SheetLoading';
import { useI18n } from '../../../lib/i18n';
import { initials, logoURL } from '../../../lib/artwork';
import { rowState } from '../../../lib/station';
import type { Player, Station } from '../../../lib/types';
import type { TuneInBrowser } from '../../../hooks/useTuneInBrowser';

interface Props {
  readonly tunein: TuneInBrowser;
  readonly speaker: string;
  // What the speaker plays: its row says so.
  readonly player: Player;
  readonly onPick: (station: Station) => void;
  // Picking stores on a preset instead of playing.
  readonly onHold?: ((station: Station) => void) | undefined;
}

// The TuneIn tab's body: search results, or the current level of the directory.
export function TuneInResults({ tunein, speaker, player, onPick, onHold }: Props): ReactElement {
  const { t } = useI18n();
  const { query, results, searching, trail, level, browsing, failed } = tunein;
  const stationRows = (stations: Station[]) =>
    stations.map((station) => (
      <ListRow
        key={station.tuneInId}
        art={<StationLogo src={logoURL(station, speaker)} initials={initials(station.name)} />}
        title={station.name}
        subtitle={[station.genre, station.tagline || station.country].filter(Boolean).join(' · ')}
        onPress={() => onPick(station)}
        onHold={onHold && (() => onHold(station))}
        state={station.tuneInId === player.station?.tuneInId ? rowState(player.status) : 'idle'}
      />
    ));

  if (searching || (!query.trim() && browsing)) return <ListLoading />;
  if (failed)
    return (
      <SheetEmpty
        icon="wifiOff"
        title="TuneIn"
        action={
          <Button variant="stockholm" onPress={tunein.retry}>
            {t('reconnect')}
          </Button>
        }
      >
        {t('tuneinError')}
      </SheetEmpty>
    );
  if (query.trim()) {
    if (results.length === 0)
      return (
        <SheetEmpty icon="search" query={query}>
          {t('noStations')}
        </SheetEmpty>
      );
    return <SheetGroup>{stationRows(results)}</SheetGroup>;
  }
  if (level.categories.length === 0 && level.stations.length === 0)
    return <SheetEmpty icon="radio">{t('noStations')}</SheetEmpty>;
  // Stations first: a genre is opened to find something to play, and TuneIn lists its
  // sub-folders before the stations, which pushed them below the fold.
  return (
    <>
      {level.stations.length > 0 && (
        <SheetGroup title={t('stations')}>
          {stationRows(level.stations)}
          {level.more && (
            <ListRow
              title={level.more.title}
              onPress={() => level.more && tunein.open(level.more)}
            />
          )}
        </SheetGroup>
      )}
      {level.categories.length > 0 && (
        <SheetGroup title={trail[trail.length - 1]?.title || 'TuneIn'}>
          {level.categories.map((category) => (
            <ListRow
              key={category.path}
              title={category.title}
              onPress={() => tunein.open(category)}
            />
          ))}
        </SheetGroup>
      )}
    </>
  );
}
