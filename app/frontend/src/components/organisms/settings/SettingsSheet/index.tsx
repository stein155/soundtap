// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import {
  useCallback,
  useEffect,
  useEffectEvent,
  useMemo,
  useState,
  type ReactElement,
  type ReactNode,
} from 'react';
import { Sheet } from '../../../molecules/Sheet';
import { useDiscardConfirm } from '../../../molecules/ConfirmSheet';
import { Integration, Integrations, SettingsOverview, type Receiver } from '../SettingsOverview';
import { SpeakerSettings } from '../SpeakerSettings';
import type { Section } from '../SpeakerSettings/groups';
import { Mqtt } from '../Mqtt';
import { Spotify } from '../Spotify';
import { useI18n, type I18nKey, type TranslateFn } from '../../../../lib/i18n';
import type { Room } from '../../../../hooks/useRooms';
import { SubPageContext, type SubPage } from '../../../../hooks/useSubPage';
import { Hideable, PortalHost, type PortalLayer } from '../../../../ui/portal';

interface Props {
  readonly rooms: Room[];
  readonly onRenamed: () => void;
  readonly onExit: () => void;
  // Open at this speaker's page instead of the overview.
  readonly speakerId?: string | null;
  // And there at this page of the speaker's.
  readonly section?: Section | null;
  // Whether the page on screen holds unsaved edits, for whatever closes the sheet.
  readonly onDirty?: (dirty: boolean) => void;
  // The app's own top bar over the overview, when Settings is a main page: the menu and the
  // presets, as on every other page, instead of a Close.
  readonly bar?: ReactNode;
}

type Page = 'integrations' | 'mqtt' | Receiver;
const PAGE_TITLE: Record<Page, I18nKey | { brand: string }> = {
  integrations: 'integrations',
  mqtt: 'page_mqtt',
  spotify: { brand: 'Spotify' },
  airplay: { brand: 'AirPlay' },
  applehome: { brand: 'Apple Home' },
};
// The page the back button returns to; the rest go back to where they were opened.
const PARENT: Partial<Record<Page, Page>> = {
  mqtt: 'integrations',
  spotify: 'integrations',
  airplay: 'integrations',
  applehome: 'integrations',
};

// Where in settings the sheet is: the overview, a speaker, or a page below either.
interface Location {
  speakerId: string | null;
  page: Page | null;
  section?: Section | null;
}
const OVERVIEW: Location = { speakerId: null, page: null };

// How long the overview stays for a speaker just picked. Its page loads out of sight
// meanwhile, so a speaker that answers in time is there at once, not after an empty page; a
// slower one shows its page's grey shapes.
const NEXT_WAIT_MS = 250;

function useNextSpeaker(open: (id: string) => void) {
  const [next, setNext] = useState<string | null>(null);
  const arrive = useEffectEvent(() => {
    if (next === null) return;
    setNext(null);
    open(next);
  });
  useEffect(() => {
    if (next === null) return undefined;
    const timer = setTimeout(() => arrive(), NEXT_WAIT_MS);
    return () => clearTimeout(timer);
  }, [next]);
  return { next, setNext };
}

function headlineOf(t: TranslateFn, sub: SubPage | null, room: Room | null, page: Page | null) {
  if (sub) return sub.title;
  if (page !== null) {
    const title = PAGE_TITLE[page];
    return typeof title === 'string' ? t(title) : title.brand;
  }
  // A speaker's own page shows its name by its picture.
  return room ? t('speaker') : t('settings');
}

// The Integrations list and the pages below it; null for any other page.
function integrationPage(
  page: Page | null,
  rooms: Room[],
  open: (page: Page) => void,
  onDirty: (dirty: boolean) => void
) {
  if (page === 'integrations') return <Integrations rooms={rooms} onOpen={open} />;
  if (page === 'spotify') return <Spotify rooms={rooms} />;
  if (page === 'airplay' || page === 'applehome') return <Integration rooms={rooms} which={page} />;
  if (page === 'mqtt') return <Mqtt rooms={rooms} onDirty={onDirty} />;
  return null;
}

// The page itself, under a row's own page when one covers it: the overview, an integration or
// a speaker, and out of sight the page of the speaker just picked while it loads.
function Pages({
  rooms,
  room,
  page,
  section,
  covered,
  go,
  onRenamed,
  onDirty,
}: Pick<Props, 'rooms' | 'onRenamed'> & {
  readonly room: Room | null;
  readonly page: Page | null;
  readonly section: Section | null;
  readonly covered: boolean;
  readonly go: (to: Location) => void;
  readonly onDirty: (dirty: boolean) => void;
}): ReactElement {
  const openSpeaker = (id: string) => go({ speakerId: id, page: null });
  const { next, setNext } = useNextSpeaker(openSpeaker);
  const openPage = (to: Page) => {
    setNext(null);
    go({ speakerId: null, page: to });
  };
  const list = integrationPage(page, rooms, openPage, onDirty) ?? (
    <SettingsOverview
      rooms={rooms}
      onSpeaker={setNext}
      onIntegrations={() => openPage('integrations')}
    />
  );
  const speaker = room ?? rooms.find((r) => r.id === next) ?? null;
  return (
    <>
      {!room && <Hideable hidden={covered}>{list}</Hideable>}
      {speaker && (
        // Keyed by speaker: no section may carry one speaker's state onto another.
        <Hideable key={speaker.id} hidden={!room || covered}>
          <SpeakerSettings
            room={speaker}
            rooms={rooms}
            section={section}
            onRenamed={onRenamed}
            onDirty={onDirty}
            onReady={() => {
              if (room) return;
              setNext(null);
              openSpeaker(speaker.id);
            }}
          />
        </Hideable>
      )}
    </>
  );
}

// The Settings tab, in two levels: an overview and one page per speaker; the integrations
// and MQTT open as pages of their own. The back button goes up one level.
// Every visit starts afresh, at the overview or at the speaker it was opened for.
export function SettingsSheet({
  rooms,
  onRenamed,
  onExit,
  speakerId = null,
  section = null,
  onDirty: tellDirty,
  bar,
}: Props): ReactElement {
  const { t } = useI18n();
  const [at, setAt] = useState<Location>({ speakerId, page: null, section });
  // A row's own page (language, Wi-Fi, ...), drawn over the list it came from.
  const [sub, setSub] = useState<SubPage | null>(null);
  const [layer, setLayer] = useState<PortalLayer | null>(null);
  const host = useMemo(() => ({ layer, show: setSub }), [layer]);

  // Whether the page on screen holds unsaved edits: leaving it asks first.
  const [dirty, setDirty] = useState(false);
  const onDirty = useCallback((d: boolean) => setDirty(d), []);
  useEffect(() => tellDirty?.(dirty), [dirty, tellDirty]);
  const discard = useDiscardConfirm(dirty);
  const leave = (go: () => void) => () => {
    discard.ask(() => {
      setDirty(false);
      go();
    });
  };

  const room = rooms.find((r) => r.id === at.speakerId) ?? null;
  const nested = at.page !== null || room !== null;
  const up = leave(() =>
    at.page ? setAt({ ...at, page: PARENT[at.page] ?? null }) : setAt(OVERVIEW)
  );
  // A row's page goes back to its list without asking: its edits belong to that list.
  const back = sub ? sub.back : up;
  // Below the overview: a way back, and no bar of the app's own.
  const deep = nested || sub !== null;
  // How the overview is left: the app's own bar, or a Close of its own.
  const exit = deep || bar !== undefined ? undefined : onExit;

  return (
    <Sheet
      bar={deep ? undefined : bar}
      onExit={exit}
      scrollKey={`${String(at.speakerId)}|${String(at.page)}|${String(sub?.title)}`}
      onBack={deep ? back : undefined}
      backLabel={t('back')}
      headline={headlineOf(t, sub, room, at.page)}
      label={t('settings')}
      action={sub?.action}
    >
      <SubPageContext.Provider value={host}>
        <Pages
          rooms={rooms}
          room={room}
          page={at.page}
          section={at.section ?? null}
          covered={sub !== null}
          go={setAt}
          onRenamed={onRenamed}
          onDirty={onDirty}
        />
        <PortalHost onLayer={setLayer} hidden={!sub} />
      </SubPageContext.Provider>
      {discard.sheet}
    </Sheet>
  );
}
