// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { useState, type ReactElement } from 'react';
import { usePodcastsHere } from '../../../hooks/usePodcastsHere';
import { useSpotifyReady } from '../../../hooks/useSpotifyReady';
import { useI18n, type TranslateFn } from '../../../lib/i18n';
import { podcastEntry } from '../../../lib/podcasts';
import type { AlarmItem, Player } from '../../../lib/types';
import { SetItem } from '../../molecules/SetItem';
import { SheetModal } from '../../molecules/SheetModal';
import { Podcasts } from '../Podcasts';
import { SearchPick, type Service } from './SearchPick';

// Brand names, not translated; a podcast is named in the page's language.
const SERVICE: Partial<Record<string, string>> = {
  SPOTIFY: 'Spotify',
  TUNEIN: 'TuneIn',
};
export const serviceName = ({ source }: AlarmItem, t: TranslateFn): string =>
  source === 'PODCAST' ? t('podSource') : (SERVICE[source] ?? source);

const NOTHING: Player = { status: 'idle', station: null };

// What an alarm or a scene plays that is on no preset: the rows that open TuneIn, Spotify and
// the podcasts, where the speaker has them, and the page they open. Of a podcast it is the
// newest episode not heard yet.
export function useFindItem(
  speaker: string,
  onPick: (item: AlarmItem) => void
): { rows: ReactElement; page: ReactElement } {
  const { t } = useI18n();
  // Whose page is open; it stays drawn while it closes.
  const [search, setSearch] = useState<Service | 'podcasts'>('tunein');
  const [open, setOpen] = useState(false);
  const spotify = useSpotifyReady(speaker);
  const podcasts = usePodcastsHere(speaker);
  const find = (service: Service | 'podcasts') => () => {
    setSearch(service);
    setOpen(true);
  };
  const rows = (
    <>
      <SetItem icon="search" label="TuneIn" onPress={find('tunein')} />
      {spotify && <SetItem icon="search" label="Spotify" onPress={find('spotify')} />}
      {podcasts && <SetItem icon="podcast" label={t('podTitle')} onPress={find('podcasts')} />}
    </>
  );
  const page = (
    <SheetModal open={open} onClose={() => setOpen(false)} label={t('alarmElse')} variant="page">
      {(close) => {
        const pick = (item: AlarmItem) => {
          onPick(item);
          close();
        };
        if (search === 'podcasts')
          return (
            <Podcasts
              speaker={speaker}
              player={NOTHING}
              onBack={close}
              onPick={(show) => pick(podcastEntry(show, 'new'))}
            />
          );
        return <SearchPick service={search} speaker={speaker} onClose={close} onPick={pick} />;
      }}
    </SheetModal>
  );
  return { rows, page };
}
