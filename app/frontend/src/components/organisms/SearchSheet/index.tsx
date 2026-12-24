// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { useEffect, useRef, useState, type ReactElement, type RefObject } from 'react';
import type { IconName } from '../../atoms/Icon';
import { EntryRow, SearchEntry } from '../../molecules/SearchEntry';
import { Sheet } from '../../molecules/Sheet';
import { SheetModal } from '../../molecules/SheetModal';
import { CustomStation } from '../settings/CustomStation';
import { TopBar } from '../TopBar';
import { TuneInResults } from '../TuneInResults';
import { SpotifyLibrary } from '../SpotifyLibrary';
import { sync } from '../../../ui/sync';
import { useEscape } from '../../../hooks/useEscape';
import { useTuneInBrowser } from '../../../hooks/useTuneInBrowser';
import { useSpotifyLibrary, type PlaySpotify } from '../../../hooks/useSpotifyLibrary';
import { useI18n } from '../../../lib/i18n';
import type { Player, Station } from '../../../lib/types';
import { LinkRow, SearchBox, type Focusable } from './parts';

export type Service = 'tunein' | 'spotify';
// Which service the page opens on. `search` opens straight on the search field instead of the
// service's page.
export interface SearchMode {
  service?: Service;
  search?: boolean;
}

interface Props {
  readonly mode: SearchMode;
  readonly speaker: string;
  // The app's menu and presets, in the bar of a main page; left out while picking.
  readonly onMenu?: (() => void) | undefined;
  readonly onPresets?: (() => void) | undefined;
  // A page to choose from (what an alarm plays) instead of one to play from: back leaves it.
  readonly picking?: boolean;
  readonly onClose: () => void;
  readonly onPick: (station: Station) => void;
  readonly onHoldStation?: ((station: Station) => void) | undefined;
  readonly onHoldSpotify?:
    ((item: { uri: string; name: string; artwork?: string | undefined }) => void) | undefined;
  readonly onPlaySpotify: PlaySpotify;
  // What the speaker plays, marked in the lists.
  readonly player: Player;
}

const serviceOf = (mode: SearchMode): Service => mode.service ?? 'tunein';

const BRANDS: Record<Service, { label: string; icon: IconName }> = {
  tunein: { label: 'TuneIn', icon: 'tuneinMark' },
  spotify: { label: 'Spotify', icon: 'spotifyMark' },
};

// Where the page keeps its scroll position: one per level of whichever tree is open.
function scrollKeyOf(
  service: Service,
  inSearch: boolean,
  tunein: ReturnType<typeof useTuneInBrowser>,
  spotify: ReturnType<typeof useSpotifyLibrary>
): string {
  if (service === 'spotify') {
    const at = spotify.trail.map((p) => (p.kind === 'liked' ? 'liked' : p.uri)).join('>');
    return `spotify|${inSearch ? 'search' : at}`;
  }
  return `tunein|${inSearch ? 'search' : tunein.trail.map((c) => c.path).join('>')}`;
}

// The search field under the top bar. Enter ("Search" on a phone keyboard) puts the keyboard
// away so the results show.
function SearchField({
  input,
  query,
  setQuery,
  placeholder,
}: {
  readonly input: RefObject<Focusable | null>;
  readonly query: string;
  readonly setQuery: (query: string) => void;
  readonly placeholder: string;
}) {
  const { t } = useI18n();
  return (
    <SearchBox
      inputRef={input}
      value={query}
      onChangeText={setQuery}
      onClear={() => setQuery('')}
      placeholder={placeholder}
      clearLabel={t('clear')}
    />
  );
}

// The page's own state: which service shows and whether the search field is open. Every
// opening starts on the service it was opened for.
function useOpening(mode: SearchMode) {
  const [service, setService] = useState<Service>(serviceOf(mode));
  const [searching, setSearching] = useState(mode.search === true);
  const input = useRef<Focusable | null>(null);
  // The field goes away while it holds focus: the bar it opened from takes focus.
  const [leftSearch, setLeftSearch] = useState(false);
  const [openedFor, setOpenedFor] = useState(mode);
  if (mode !== openedFor) {
    setOpenedFor(mode);
    setService(serviceOf(mode));
    setSearching(mode.search === true);
  }
  // Once the field is drawn: opened on it, and in the app after a tap on the search row too.
  useEffect(() => {
    if (searching) input.current?.focus();
  }, [searching]);
  // Focused inside the tap: a phone's browser only brings up the keyboard for one.
  const openSearch = () => {
    sync(() => setSearching(true));
    input.current?.focus();
  };
  const leaveSearch = () => {
    setLeftSearch(true);
    setSearching(false);
  };
  return { service, searching, input, leftSearch, openSearch, leaveSearch };
}

// Play from a link: a stream TuneIn does not list, by its URL, on a page of its own over the
// search. Back returns to the search; the X leaves both.
function CustomStationPage({
  open,
  onBack,
  onLeave,
  onPick,
}: {
  readonly open: boolean;
  readonly onBack: () => void;
  readonly onLeave: () => void;
  readonly onPick: (station: Station) => void;
}) {
  const { t } = useI18n();
  return (
    <SheetModal open={open} onClose={onBack} label={t('playFromLink')} variant="page">
      {(close) => (
        <Sheet
          onBack={close}
          onExit={() => {
            close();
            onLeave();
          }}
          headline={t('playFromLink')}
          label={t('playFromLink')}
        >
          <CustomStation
            onStream={(station) => {
              onPick(station);
              close();
            }}
          />
        </Sheet>
      )}
    </SheetModal>
  );
}

// The way out of a search that found nothing to play: the station's own stream.
function PlayFromLinkRow({ onPress }: { readonly onPress: () => void }) {
  const { t } = useI18n();
  return <LinkRow onPress={onPress} title={t('playFromLink')} sub={t('playFromLinkSub')} />;
}

// TuneIn's page: the search row over the categories, or the results of a search with the
// way to play a stream from its link under them.
function TuneInPage({
  tunein,
  inSearch,
  search,
  speaker,
  player,
  onPick,
  onHold,
  onLeave,
  picking,
}: {
  readonly tunein: ReturnType<typeof useTuneInBrowser>;
  readonly inSearch: boolean;
  // Opens the search field; takeFocus when the field just went away while focused.
  readonly search: { open: () => void; takeFocus: boolean };
  readonly speaker: string;
  readonly player: Player;
  readonly onPick: (station: Station) => void;
  readonly onHold?: ((station: Station) => void) | undefined;
  readonly onLeave: () => void;
  readonly picking: boolean;
}) {
  const { t } = useI18n();
  const atTop = !inSearch && !tunein.canGoUp;
  const [custom, setCustom] = useState(false);
  return (
    <>
      {atTop && (
        <EntryRow>
          <SearchEntry
            label={t('searchTuneIn')}
            onPress={search.open}
            takeFocus={search.takeFocus}
          />
        </EntryRow>
      )}
      {(!inSearch || tunein.query.trim() !== '') && (
        <TuneInResults
          tunein={tunein}
          speaker={speaker}
          player={player}
          onPick={onPick}
          onHold={onHold}
        />
      )}
      {inSearch && !picking && <PlayFromLinkRow onPress={() => setCustom(true)} />}
      <CustomStationPage
        open={custom}
        onBack={() => setCustom(false)}
        onLeave={onLeave}
        onPick={onPick}
      />
    </>
  );
}

// Where back goes: up the open tree, and at its top out of a page to choose from.
const wayUp = (
  { canGoUp, goUp }: { readonly canGoUp: boolean; readonly goUp: () => void },
  leave: (() => void) | undefined
): (() => void) | undefined => (canGoUp ? goUp : leave);

// The bar over a service's page, or over the search in it: the logo before the word, TuneIn's
// as a small badge.
function ServiceBar({
  service,
  field,
  ...bar
}: {
  readonly service: Service;
  readonly field: ReactElement | undefined;
  readonly onMenu: () => void;
  readonly onPresets: (() => void) | undefined;
  readonly onBack: (() => void) | undefined;
  readonly onCloseField: () => void;
}): ReactElement {
  const { t } = useI18n();
  const { icon, label } = BRANDS[service];
  return (
    <TopBar
      {...bar}
      icon={icon}
      badge={field !== undefined && service === 'tunein'}
      title={field === undefined ? label : t('searchTitle')}
      field={field}
    />
  );
}

// Pick something to play, or to store on a preset: TuneIn or the Spotify library. Only a
// preset can hold either, so only then the page offers the choice; otherwise it shows the
// service it was opened for. A main page as in Stockholm: the top bar stays and names the
// source, and the bars at the bottom stay under it. Playing something leaves the page where it
// is, to pick another; the bars open the player. A tap on the search row brings the field
// into the top bar with the keyboard. The back chevron walks back up whichever tree is open;
// the menu and the phone's back leave the page.
export function SearchSheet({
  mode,
  speaker,
  onMenu,
  onPresets,
  onClose,
  onPick,
  onHoldStation,
  onHoldSpotify,
  onPlaySpotify,
  player,
  picking = false,
}: Props): ReactElement {
  const { t, lang } = useI18n();
  const { service, searching, input, leftSearch, openSearch, leaveSearch } = useOpening(mode);
  const tunein = useTuneInBrowser(service === 'tunein', lang, true);
  const spotify = useSpotifyLibrary(service === 'spotify', onHoldSpotify, onPlaySpotify, true);
  // The page stays: the keyboard makes way for the bars, which say what starts.
  const pick = (station: Station) => {
    input.current?.blur();
    onPick(station);
  };

  const browser = service === 'tunein' ? tunein : spotify;
  const find = service === 'tunein' ? tunein : spotify.search;
  // A Spotify page opened from the results covers the search; back returns to it.
  const inSearch = searching && (service === 'tunein' || !spotify.canGoUp);
  const closeSearch = () => {
    find.setQuery('');
    leaveSearch();
  };
  const up = inSearch ? closeSearch : wayUp(browser, picking ? onClose : undefined);
  useEscape(true, up ?? onClose);
  return (
    <Sheet
      scrollKey={scrollKeyOf(service, inSearch, tunein, spotify)}
      label={BRANDS[service].label}
      bar={
        <ServiceBar
          service={service}
          onMenu={onMenu ?? onClose}
          onPresets={onPresets}
          // Back and Escape leave the search, and what was typed, before the page.
          onBack={up}
          onCloseField={closeSearch}
          field={
            inSearch ? (
              <SearchField
                input={input}
                query={find.query}
                setQuery={find.setQuery}
                placeholder={t(
                  service === 'tunein' ? 'searchPlaceholder' : 'spotifySearchPlaceholder'
                )}
              />
            ) : undefined
          }
        />
      }
    >
      {service === 'tunein' ? (
        <TuneInPage
          tunein={tunein}
          inSearch={inSearch}
          search={{ open: openSearch, takeFocus: leftSearch }}
          speaker={speaker}
          player={player}
          onPick={pick}
          onHold={onHoldStation}
          onLeave={onClose}
          picking={picking}
        />
      ) : (
        <SpotifyLibrary
          library={spotify}
          player={player}
          searching={inSearch}
          picking={picking}
          search={{ open: openSearch, takeFocus: leftSearch }}
        />
      )}
    </Sheet>
  );
}
