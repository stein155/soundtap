// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import type { ReactElement } from 'react';
import { View } from 'react-native';
import { ListRow } from '../../molecules/ListRow';
import { Card, Rail, SectionRow } from '../../molecules/Rail';
import { EntryRow, SearchEntry } from '../../molecules/SearchEntry';
import { SheetEmpty } from '../../molecules/SheetEmpty';
import { SheetGroup } from '../../molecules/SheetGroup';
import { ListLoading } from '../../molecules/SheetLoading';
import { StationLogo } from '../../atoms/StationLogo';
import type { Household, PodcastSearch } from '../../../hooks/usePodcasts';
import { initials, logoURL } from '../../../lib/artwork';
import { useI18n } from '../../../lib/i18n';
import type { ShowRef } from '../../../lib/podcastRef';
import {
  dayText,
  isNew,
  leftText,
  lengthText,
  line,
  partOf,
  unfinished,
} from '../../../lib/podcasts';
import type { RowState } from '../../../lib/station';
import type { Podcasts, PodcastShow } from '../../../lib/types';
import { pc } from './look';
import { EpisodeRow, Missed, Unread } from './parts';

export interface Playing {
  // What the speaker makes of an episode: it plays, starts, or neither.
  stateOf: (feed: string, id: string) => RowState;
  // An episode, or without one the show as a preset with it would start.
  play: (show: ShowRef, episode?: { id: string; title: string }) => void;
  // Opens now playing.
  open: () => void;
}

// How many episodes there are to go on with on the page, and how many new ones.
const FEW = 5;
const MANY = 20;

const refOf = ({ feed, name, art = '' }: PodcastShow): ShowRef => ({ feed, name, art });

function Shows({
  shows,
  speaker,
  onOpen,
}: {
  readonly shows: readonly PodcastShow[];
  readonly speaker: string;
  readonly onOpen: (show: ShowRef) => void;
}): ReactElement {
  const { t } = useI18n();
  return (
    <View style={pc.white}>
      <SectionRow id="podcasts-yours" title={t('podYours')} ribbon />
      <Rail labelledBy="podcasts-yours" ribbon>
        {shows.map((show) => (
          <Card
            key={show.feed}
            size="cover"
            name={show.name}
            src={logoURL({ logo: show.art ?? '' }, speaker)}
            onPress={() => onOpen(refOf(show))}
          />
        ))}
      </Rail>
    </View>
  );
}

function Lists({
  podcasts: { shows, progress },
  fresh,
  speaker,
  playing,
  onOpen,
}: {
  readonly podcasts: Podcasts;
  readonly fresh: Household['fresh'];
  readonly speaker: string;
  readonly playing: Playing;
  readonly onOpen: (show: ShowRef) => void;
}): ReactElement {
  const { t, lang } = useI18n();
  const going = unfinished(progress).slice(0, FEW);
  const news = (fresh.value ?? [])
    .filter(({ feed, episode }) => isNew(progress, feed, episode.id))
    .slice(0, MANY);
  return (
    <>
      {going.length > 0 && (
        <SheetGroup title={t('podContinue')}>
          {going.map((p) => {
            const show = { feed: p.feed, name: p.show ?? '', art: p.art ?? '' };
            const title = p.title ?? '';
            return (
              <EpisodeRow
                key={`${p.feed} ${p.id}`}
                title={title}
                sub={line(show.name, leftText(p, p.durationMs, t))}
                cover={{ src: show.art, name: show.name }}
                part={partOf(p)}
                state={playing.stateOf(p.feed, p.id)}
                onOpen={() => onOpen(show)}
                onPlay={() => playing.play(show, { id: p.id, title })}
                onPlaying={playing.open}
              />
            );
          })}
        </SheetGroup>
      )}
      {shows.length > 0 && <Shows shows={shows} speaker={speaker} onOpen={onOpen} />}
      {news.length > 0 && (
        <SheetGroup title={t('updatesNewBadge')}>
          {news.map(({ feed, show: name, art, episode }) => {
            const show = { feed, name, art };
            return (
              <EpisodeRow
                key={`${feed} ${episode.id}`}
                title={episode.title}
                sub={line(
                  name,
                  dayText(episode.published, lang),
                  lengthText(episode.durationMs, t)
                )}
                cover={{ src: episode.art ?? art, name }}
                state={playing.stateOf(feed, episode.id)}
                onOpen={() => onOpen(show)}
                onPlay={() => playing.play(show, episode)}
                onPlaying={playing.open}
              />
            );
          })}
        </SheetGroup>
      )}
      {shows.length > 0 && fresh.state === 'loading' && <ListLoading rows={3} />}
      {shows.length > 0 && fresh.state === 'failed' && (
        <SheetGroup title={t('updatesNewBadge')}>
          <Missed onRetry={fresh.retry} />
        </SheetGroup>
      )}
    </>
  );
}

// The podcasts' first page: what you were listening to, the shows you follow and their new
// episodes. Choosing one (what an alarm plays) shows only the shows.
export function PodcastHome({
  household,
  search,
  picking,
  ...rest
}: {
  readonly household: Household;
  readonly search: { open: () => void; takeFocus: boolean };
  readonly picking: boolean;
  readonly speaker: string;
  readonly playing: Playing;
  readonly onOpen: (show: ShowRef) => void;
}): ReactElement {
  const { t } = useI18n();
  const { state, value, fresh, retry } = household;
  if (state === 'loading') return <ListLoading />;
  if (value === undefined) return <Unread state={state} onRetry={retry} />;
  const { shows } = value;
  return (
    <>
      <EntryRow>
        <SearchEntry label={t('podSearch')} onPress={search.open} takeFocus={search.takeFocus} />
      </EntryRow>
      {picking
        ? shows.length > 0 && <Shows shows={shows} speaker={rest.speaker} onOpen={rest.onOpen} />
        : (shows.length > 0 || unfinished(value.progress).length > 0) && (
            <Lists podcasts={value} fresh={fresh} {...rest} />
          )}
      {shows.length === 0 && (
        <SheetEmpty icon="podcast">{t(picking ? 'podEmptyPick' : 'podEmpty')}</SheetEmpty>
      )}
    </>
  );
}

// What the search found.
export function PodcastResults({
  search: { query, state, shows, retry },
  onOpen,
}: {
  readonly search: PodcastSearch;
  readonly onOpen: (show: ShowRef) => void;
}): ReactElement | null {
  const { t } = useI18n();
  if (query.trim() === '') return null;
  if (state === 'loading') return <ListLoading />;
  if (state !== 'ready') return <Unread state="failed" onRetry={retry} />;
  if (shows.length === 0)
    return (
      <SheetEmpty icon="search" query={query}>
        {t('podNone')}
      </SheetEmpty>
    );
  return (
    <SheetGroup>
      {shows.map((show) => (
        <ListRow
          key={show.feed}
          art={<StationLogo src={show.art} initials={initials(show.name)} />}
          title={show.name}
          subtitle={show.by}
          onPress={() => onOpen({ feed: show.feed, name: show.name, art: show.art })}
        />
      ))}
    </SheetGroup>
  );
}
