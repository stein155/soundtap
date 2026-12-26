// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { Suspense, useState, type ReactNode, type ReactElement } from 'react';
import { ConnectionBanner } from '../../components/molecules/ConnectionBanner';
import { ErrorPage } from '../../components/molecules/ErrorPage/loadErrorPage';
import { OfflineCard } from '../../components/organisms/OfflinePage';
import { useLostSince } from './useLongLost';
import { PressHere } from '../../components/molecules/PressPrompt/here';
import { Toast } from '../../components/molecules/Toast';
import { TopLayer } from '../../components/molecules/TopLayer';
import { DrawerMenu } from '../../components/organisms/DrawerMenu/loadDrawerMenu';
import { UpdateScreen } from '../../components/organisms/settings/UpdateSettings/UpdateScreen';
import { useGoingBack, useShownTrial, useTrials, useTrialWatch } from '../../hooks/trials';
import type { useErrorReporter } from '../../hooks/useErrorReporter';
import { NotifyContext } from '../../hooks/useNotify';
import { useRoomUpdate } from '../../hooks/updates';
import type { SelectedRoom } from '../../hooks/useSelectedRoom';
import { useI18n } from '../../lib/i18n';
import { useNav } from '../../ui/useNav';
import { TrialSheet } from './loadTrialSheet';
import { navTargets } from './navTargets';
import type { Layers } from './useLayers';

interface HomeOverlaysProps {
  readonly layers: Layers;
  readonly selected: SelectedRoom;
  readonly errors: ReturnType<typeof useErrorReporter>;
  // The layers of the selected room's player, which load just after the first page.
  readonly children: ReactNode;
}

// The banner when the speaker is out of reach, the card over the faded page once it stays
// away, and the toast. The speakers sheet opened from that card covers it: the card waits
// behind. A speaker away while it updates is not lost: the update's notice on the dock says
// so. Nor is one that goes back to the software it had, while its sheet says so.
function Notices({
  lead,
  lost,
  layers,
  errors,
}: {
  readonly lead: SelectedRoom['lead'];
  readonly lost: boolean;
  readonly layers: Layers;
  readonly errors: ReturnType<typeof useErrorReporter>;
}) {
  const { t } = useI18n();
  const leaving = useGoingBack(lead);
  const away = useRoomUpdate(lead) !== null || leaving;
  const since = useLostSince(lost && !away);
  // Closed by hand: the banner stands in until the speaker answers, and the next loss shows
  // the card again.
  const [dismissed, setDismissed] = useState(false);
  if (!lost && dismissed) setDismissed(false);
  const card = since !== null && !dismissed;
  const name = lead?.name || 'SoundTap';
  return (
    <TopLayer>
      {card && !layers.open.speakers && (
        <OfflineCard
          name={name}
          since={since}
          onClose={() => setDismissed(true)}
          onOther={() => layers.show('speakers')}
        />
      )}
      {lost && !away && !card && <ConnectionBanner message={t('connectionLost', { name })} />}
      {errors.message !== '' && (
        <Toast
          message={errors.message}
          onDismiss={errors.dismiss}
          onUndo={errors.undo ?? undefined}
        />
      )}
    </TopLayer>
  );
}

// The question of an untested model (ADR 0146). Once there was one the sheet stays: an answer on
// its way outlives it.
function Trial({ selected, errors, layers }: Omit<HomeOverlaysProps, 'children'>) {
  useTrialWatch(selected.rooms);
  const waiting = useTrials().size > 0;
  const shown = useShownTrial();
  const [wanted, setWanted] = useState(false);
  if (!wanted && (waiting || shown)) setWanted(true);
  if (!wanted) return null;
  return (
    <Suspense fallback={null}>
      <TrialSheet
        rooms={selected.rooms}
        notify={errors.notify}
        press={shown && <PressHere speaker={shown.speaker} />}
        onOther={() => layers.show('speakers')}
      />
    </Suspense>
  );
}

// Everything above the page: the connection banner and toast, the menu and the player's
// layers. Settings and the sources are main pages (SourcePage).
export function HomeOverlays({
  layers,
  selected,
  errors,
  children,
}: HomeOverlaysProps): ReactElement {
  const { open, hide } = layers;
  const drawer = useNav() === 'drawer';
  const { lead, live } = selected;
  return (
    <>
      <Notices lead={lead} lost={live.unreachable} layers={layers} errors={errors} />
      <Suspense fallback={null}>
        <ErrorPage
          open={errors.blocked.open}
          message={errors.blocked.text}
          onClose={errors.dismissBlocked}
        />
      </Suspense>
      <Suspense fallback={null}>
        <DrawerMenu
          open={open.drawer && drawer}
          onClose={() => hide('drawer')}
          {...navTargets(layers)}
        />
      </Suspense>
      <NotifyContext.Provider value={errors.notify}>
        <Suspense fallback={null}>{children}</Suspense>
      </NotifyContext.Provider>
      <UpdateScreen rooms={selected.rooms} onOther={() => layers.show('speakers')} />
      <Trial selected={selected} errors={errors} layers={layers} />
    </>
  );
}
