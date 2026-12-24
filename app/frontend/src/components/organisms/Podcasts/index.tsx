// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { useEffect, useRef, useState, type ReactElement, type RefObject } from 'react';
import { Sheet } from '../../molecules/Sheet';
import { useEscape } from '../../../hooks/useEscape';
import { usePodcasts, usePodcastSearch, type PodcastSearch } from '../../../hooks/usePodcasts';
import { useI18n } from '../../../lib/i18n';
import type { ShowRef } from '../../../lib/podcastRef';
import { searchCountry } from '../../../lib/podcasts';
import { rowState } from '../../../lib/station';
import type { Player } from '../../../lib/types';
import { sync } from '../../../ui/sync';
import { SearchBox, type Focusable } from '../SearchSheet/parts';
import { TopBar } from '../TopBar';
import { PodcastHome, PodcastResults, type Playing } from './Home';
import { PodcastShowPage } from './Show';

interface Props {
  readonly speaker: string;
  readonly player: Player;
  // The app's menu and presets, in the bar of a main page; left out while picking.
  readonly onMenu?: (() => void) | undefined;
  readonly onPresets?: (() => void) | undefined;
  readonly onBack: () => void;
  readonly onPlay?: Playing['play'] | undefined;
  // Opens now playing, from the episode that is on.
  readonly onPlaying?: (() => void) | undefined;
  // Puts a show on a preset; left out while there is no room to store it on.
  readonly onHold?: ((show: ShowRef) => void) | undefined;
  // Choosing a show (what an alarm plays) instead of playing one.
  readonly onPick?: ((show: ShowRef) => void) | undefined;
}

// Whether the search field is open, and the focus going with it (SearchSheet's useOpening).
function useField() {
  const [searching, setSearching] = useState(false);
  const [left, setLeft] = useState(false);
  const input = useRef<Focusable | null>(null);
  useEffect(() => {
    if (searching) input.current?.focus();
  }, [searching]);
  return {
    searching,
    left,
    input,
    open: () => {
      sync(() => setSearching(true));
      input.current?.focus();
    },
    leave: () => {
      setLeft(true);
      setSearching(false);
    },
  };
}

// Changes with what plays, which is when an episode's place does.
const beatOf = ({ status, station }: Player): string =>
  `${station?.podcast?.episode ?? ''}|${status}`;

const nothing = (): void => undefined;

const playingFrom = (
  { status, station }: Player,
  play: Playing['play'] = nothing,
  open: Playing['open'] = nothing
): Playing => ({
  stateOf: (feed, id) =>
    station?.podcast?.feed === feed && station.podcast.episode === id ? rowState(status) : 'idle',
  play,
  open,
});

// The page's bar, with the search field under it while that is open.
function Bar({
  search,
  input,
  onBack,
  ...bar
}: {
  readonly search: PodcastSearch | null;
  readonly input: RefObject<Focusable | null>;
  readonly onMenu: () => void;
  readonly onPresets: (() => void) | undefined;
  readonly onBack: () => void;
}): ReactElement {
  const { t } = useI18n();
  if (search === null)
    return <TopBar {...bar} onBack={onBack} icon="podcast" title={t('podTitle')} />;
  return (
    <TopBar
      {...bar}
      onCloseField={onBack}
      icon="podcast"
      title={t('searchTitle')}
      field={
        <SearchBox
          inputRef={input}
          value={search.query}
          onChangeText={search.setQuery}
          onClear={() => search.setQuery('')}
          placeholder={t('podSearch')}
          clearLabel={t('clear')}
        />
      }
    />
  );
}

// Podcasts as a main page: the shows followed and what is new of them, a search for more,
// and a show with its episodes. Back walks up: from a show, out of the search, off the page.
export function Podcasts({
  speaker,
  player,
  onMenu,
  onPresets,
  onBack,
  onPlay,
  onPlaying,
  onHold,
  onPick,
}: Props): ReactElement {
  const { t, lang } = useI18n();
  const household = usePodcasts(speaker, beatOf(player), onPick === undefined);
  const search = usePodcastSearch(searchCountry(lang));
  const field = useField();
  const [show, setShow] = useState<ShowRef | null>(null);
  const playing = playingFrom(player, onPlay, onPlaying);
  const inSearch = field.searching && show === null;
  const closeSearch = () => {
    search.setQuery('');
    field.leave();
  };
  const outOfShow = show === null ? onBack : () => setShow(null);
  const back = inSearch ? closeSearch : outOfShow;
  useEscape(true, back);
  const open = onPick ?? setShow;
  return (
    <Sheet
      label={t('podTitle')}
      scrollKey={`podcasts|${show?.feed ?? String(inSearch)}`}
      bar={
        <Bar
          onMenu={onMenu ?? onBack}
          onPresets={onPresets}
          onBack={back}
          search={inSearch ? search : null}
          input={field.input}
        />
      }
    >
      {show !== null && (
        <PodcastShowPage
          show={show}
          speaker={speaker}
          household={household}
          playing={playing}
          onHold={onHold && (() => onHold(show))}
        />
      )}
      {inSearch && <PodcastResults search={search} onOpen={open} />}
      {show === null && !inSearch && (
        <PodcastHome
          household={household}
          search={{ open: field.open, takeFocus: field.left }}
          picking={onPick !== undefined}
          speaker={speaker}
          playing={playing}
          onOpen={open}
        />
      )}
    </Sheet>
  );
}
