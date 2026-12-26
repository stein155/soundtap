// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { Suspense, type ComponentProps, type ReactElement } from 'react';
import { AppShell } from '../../components/templates/AppShell';
import { HomeContent } from '../../components/organisms/HomeContent';
import { Scenes } from '../../components/organisms/Scenes/loadScenes';
import { TopBar } from '../../components/organisms/TopBar';
import { useSelectedRoom, type SelectedRoom } from '../../hooks/useSelectedRoom';
import { useFailedPlay } from '../../hooks/useFailedPlay';
import { useSpeakerLanguage } from '../../hooks/useSpeakerLanguage';
import { usePlayback, type Playback } from '../../hooks/usePlayback';
import { useGrouping } from '../../hooks/useGrouping';
import { useRoomVolume, type RoomVolume } from '../../hooks/useRoomVolume';
import { useMute } from '../../hooks/useMute';
import { useSleepTimer } from '../../hooks/useSleepTimer';
import { useFavorites } from '../../hooks/useFavorites';
import { useRecent } from '../../hooks/useRecent';
import type { RecentItem } from '../../lib/recent';
import type { Player } from '../../lib/types';
import { useSpeakerInfo } from '../../hooks/useSpeakerInfo';
import { useDocumentTitle } from '../../hooks/useDocumentTitle';
import { useErrorReporter, type ReportFailure } from '../../hooks/useErrorReporter';
import { useI18n } from '../../lib/i18n';
import { describePlayback } from '../../lib/playback';
import { speakerArg, type Room } from '../../hooks/useRooms';
import { HomeOverlays } from './HomeOverlays';
import { PageLoading } from './PageLoading';
import { SourcePage } from './loadSourcePage';
import { PlayerDock } from './PlayerDock';
import { PlayerLayers } from './loadPlayerLayers';
import { holdRecent } from './holdRecent';
import { useSideNav } from './sideNav';
import { useLayers, type Layers } from './useLayers';
import { NotifyContext } from '../../hooks/useNotify';
import { useVolumeFailures } from './useVolumeFailures';

// The home page: the start page under a top bar, with the selected room's player
// and speaker docked at the bottom; the presets, the menu, the
// speaker's card and now playing are layers on top. The behaviour lives in the hooks;
// this page only wires them together.
// A source page is open in place of the start page: recently played, a search or browse, or
// the media servers.
const mainPage = (layers: Layers): boolean =>
  layers.allRecent ||
  layers.search !== null ||
  layers.mediaServers ||
  layers.podcasts ||
  layers.addSpeaker ||
  layers.scene !== null ||
  layers.open.settings;

// The source page in place of the start page, loaded when first opened. A rename in
// Settings reads the speakers and this page's own name again.
function MainPage({
  reloadInfo,
  ...props
}: Omit<ComponentProps<typeof SourcePage>, 'onRenamed'> & {
  readonly reloadInfo: () => void;
}): ReactElement {
  return (
    <Suspense fallback={<PageLoading layers={props.layers} />}>
      <SourcePage
        {...props}
        onRenamed={() => {
          void props.selected.roomsState.refresh();
          reloadInfo();
        }}
      />
    </Suspense>
  );
}

// The room volumes, and the mute buttons' toggle, which reports its own failures.
function useVolumeAndMute(
  selected: SelectedRoom,
  syncVolume: boolean,
  failed: ReportFailure
): { volume: RoomVolume; onMute: (room: Room) => void } {
  const volume = useRoomVolume(selected, syncVolume, failed);
  const toggleMute = useMute(volume, failed);
  return {
    volume,
    onMute: (room) => {
      void toggleMute(room);
    },
  };
}

// Whether what plays is on its way. An episode that goes on from another place is not.
const connecting = ({ status }: Player, { skipping }: Playback): boolean =>
  !skipping && (status === 'starting' || status === 'buffering');

export function HomePage(): ReactElement {
  const { t } = useI18n();
  const selected = useSelectedRoom();
  const { lead, speaker, live } = selected;
  useSpeakerLanguage(selected.rooms);
  const errors = useErrorReporter();
  useFailedPlay(speaker, lead?.now, errors.notify, errors.withdraw);
  const info = useSpeakerInfo(speaker);
  const playback = usePlayback(selected, errors.failed, errors.notify, errors.block);
  const grouping = useGrouping(selected, errors.failed);
  const { volume, onMute } = useVolumeAndMute(
    selected,
    info.settings?.multiroom.syncVolume === true,
    errors.failed
  );
  const layers = useLayers();
  const { open, show } = layers;
  const leadName = lead?.name || '';
  const sleep = useSleepTimer(speaker, open.nowPlaying || open.speakers, () =>
    errors.failed(leadName)()
  );
  useVolumeFailures(live.volumeFailures, errors.failed, leadName);
  const history = useRecent(speaker, live.player.station?.name || '', errors.failed(leadName));
  const favorites = useFavorites(speaker, errors.failed(leadName));
  useDocumentTitle(leadName);

  const starting = connecting(live.player, playback);
  const view = lead ? describePlayback(lead.now, t, speakerArg(lead)) : null;
  const ctx = { layers, selected, playback };
  const ready = !!view;
  const onRemoveRecent = (item: RecentItem) => {
    void history.remove(item);
  };
  const main = { recent: history.items, onRemoveRecent, canHold: ready, reloadInfo: info.reload };

  return (
    <AppShell
      page={
        mainPage(layers) ? (
          <NotifyContext.Provider value={errors.notify}>
            <MainPage {...ctx} {...main} />
          </NotifyContext.Provider>
        ) : null
      }
      nav={useSideNav(layers)}
      menu={{ open: open.drawer, show: () => show('drawer') }}
      header={<TopBar onMenu={() => show('drawer')} onPresets={() => show('presets')} />}
      footer={lead && <PlayerDock {...ctx} starting={starting} volume={volume} onMute={onMute} />}
      overlays={
        <HomeOverlays {...ctx} errors={errors}>
          {ready && (
            <PlayerLayers
              {...ctx}
              grouping={grouping}
              volume={volume}
              sleep={sleep}
              favorites={favorites}
              starting={starting}
              onMute={onMute}
            />
          )}
        </HomeOverlays>
      }
    >
      <HomeContent
        scenes={<Scenes {...ctx} notify={errors.notify} onOpen={layers.setScene} />}
        recent={history.items}
        recentLoading={!history.loaded}
        speaker={speaker}
        speakerName={leadName}
        onPlayRecent={(item) => {
          void playback.playRecent(item);
        }}
        onRemoveRecent={onRemoveRecent}
        onHoldRecent={ready ? (item) => holdRecent(layers, playback, item) : undefined}
        spotifyReady={info.spotifyReady}
        onAllRecent={() => layers.setAllRecent(true)}
        onSearch={layers.openSearch}
      />
    </AppShell>
  );
}
