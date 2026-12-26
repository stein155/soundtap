// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { Sheet } from '../../components/molecules/Sheet';
import { ListLoading } from '../../components/molecules/SheetLoading';
import { MediaServers } from '../../components/organisms/settings/MediaServers';
import { SettingsSheet } from '../../components/organisms/settings/SettingsSheet';
import { useDiscardConfirm } from '../../components/molecules/ConfirmSheet';
import { Suspense, useCallback, useState, type ReactElement } from 'react';
import { TopBar } from '../../components/organisms/TopBar';
import { useEscape } from '../../hooks/useEscape';
import { expectTrial } from '../../hooks/trials';
import { useI18n } from '../../lib/i18n';
import { RecentPage } from '../../components/organisms/HomeContent/RecentPage';
import { Podcasts } from '../../components/organisms/Podcasts/loadPodcasts';
import { ScenePages } from '../../components/organisms/Scenes/loadScenePages';
import type { ScenePlace } from '../../components/organisms/Scenes/place';
import { SearchSheet } from '../../components/organisms/SearchSheet';
import type { Playback } from '../../hooks/usePlayback';
import type { SelectedRoom } from '../../hooks/useSelectedRoom';
import { spotifyEntry, stationEntry } from '../../lib/favorites';
import type { RecentItem } from '../../lib/recent';
import type { Player } from '../../lib/types';
import { holdRecent } from './holdRecent';
import { AddSpeaker } from './loadAddSpeaker';
import { isRoom } from '../../components/organisms/AddSpeaker/isRoom';
import { PageLoading } from './PageLoading';
import type { Layers } from './useLayers';

interface SourcePageProps {
  readonly layers: Layers;
  readonly selected: SelectedRoom;
  readonly playback: Playback;
  readonly recent: RecentItem[];
  readonly onRemoveRecent: (item: RecentItem) => void;
  // Whether a long press can hold a result for a preset: there is a room to store it on.
  readonly canHold: boolean;
  // A speaker was renamed in Settings: the lists and the page's own name read again.
  readonly onRenamed: () => void;
}

// The media servers as a main page, as Spotify and TuneIn are: the bars stay below it.
function MediaServersPage({
  layers,
  speaker,
  speakerName,
}: {
  readonly layers: Layers;
  readonly speaker: string;
  readonly speakerName: string;
}): ReactElement {
  const { t } = useI18n();
  const back = () => layers.setMediaServers(false);
  // A layer, under the folder pages it holds (see the settings page below).
  useEscape(true, back, true);
  return (
    <Sheet
      label={t('page_mediaservers')}
      bar={
        <TopBar
          onMenu={() => layers.show('drawer')}
          onBack={back}
          onPresets={() => layers.show('presets')}
          icon="folder"
          title={t('page_mediaservers')}
        />
      }
    >
      <MediaServers speaker={speaker} speakerName={speakerName} onExit={back} />
    </Sheet>
  );
}

// Settings as a main page: the bars stay below it. Leaving with unsaved edits asks first.
function SettingsPage({
  layers,
  selected,
  onRenamed,
}: {
  readonly layers: Layers;
  readonly selected: SelectedRoom;
  readonly onRenamed: () => void;
}): ReactElement {
  const { t } = useI18n();
  const [dirty, setDirty] = useState(false);
  const discard = useDiscardConfirm(dirty);
  const exit = () => {
    discard.ask(() => {
      setDirty(false);
      layers.hide('settings');
    });
  };
  // A layer: the settings pages inside it go back a step first, and only then is it closed.
  useEscape(true, exit, true);
  return (
    <>
      <SettingsSheet
        rooms={selected.rooms}
        key={layers.settingsFor.visit}
        speakerId={layers.settingsFor.speakerId}
        section={layers.settingsFor.section}
        onRenamed={onRenamed}
        onExit={exit}
        onDirty={setDirty}
        bar={
          <TopBar
            onMenu={() => layers.show('drawer')}
            onPresets={() => layers.show('presets')}
            icon="settings"
            title={t('settings')}
          />
        }
      />
      {discard.sheet}
    </>
  );
}

// Speaker toevoegen, from the side menu: SoundTap onto another SoundTouch. Going to a
// speaker it put SoundTap on selects it, once it is among the rooms.
function AddSpeakerPage({
  layers,
  selected,
}: {
  readonly layers: Layers;
  readonly selected: SelectedRoom;
}): ReactElement {
  const { t } = useI18n();
  const back = () => layers.setAddSpeaker(false);
  useEscape(true, back, true);
  const [toList, setToList] = useState<{ go: () => void } | null>(null);
  const onDeeper = useCallback((go: (() => void) | null) => setToList(go && { go }), []);
  return (
    <Sheet
      label={t('addSpeaker')}
      bar={
        <TopBar
          onMenu={() => layers.show('drawer')}
          onBack={toList ? toList.go : back}
          icon="speakerAdd"
          title={t('addSpeaker')}
        />
      }
    >
      <Suspense fallback={<ListLoading rows={3} />}>
        <AddSpeaker
          rooms={selected.rooms}
          onDeeper={onDeeper}
          onOpen={(p) => {
            const room = selected.rooms.find((r) => isRoom(r, p));
            if (room) selected.select(room.id);
            if (p.untested === true) expectTrial({ ip: p.ip, deviceID: p.id ?? p.deviceID });
            back();
          }}
        />
      </Suspense>
    </Sheet>
  );
}

// The podcasts as a main page; their code loads when they first open.
function PodcastsPage({
  layers,
  playback,
  speaker,
  player,
  revision,
}: Pick<SourcePageProps, 'layers' | 'playback'> & {
  readonly speaker: string;
  readonly player: Player;
  readonly revision: string;
}): ReactElement {
  return (
    <Suspense fallback={<PageLoading layers={layers} />}>
      <Podcasts
        speaker={speaker}
        player={player}
        revision={revision}
        onMenu={() => layers.show('drawer')}
        onPresets={() => layers.show('presets')}
        onBack={() => layers.setPodcasts(false)}
        onPlay={(show, episode) => {
          void playback.playShow(show, episode);
        }}
        onPlaying={() => layers.show('nowPlaying')}
      />
    </Suspense>
  );
}

// A page about a scene. The menu asks it first, before another page takes its place.
function ScenePage({
  place,
  layers: { setScene, askFirst, show },
  ...props
}: Pick<SourcePageProps, 'layers' | 'selected' | 'playback'> & {
  readonly place: ScenePlace;
}): ReactElement {
  return (
    <ScenePages
      {...props}
      place={place}
      onPlace={setScene}
      askFirst={askFirst}
      onMenu={() => show('drawer')}
    />
  );
}

// The main page the sources open: the whole recently played list, the media servers, the
// podcasts, a scene's page, or a search / browse.
export function SourcePage({
  layers,
  selected,
  playback,
  recent,
  onRemoveRecent,
  canHold,
  onRenamed,
}: SourcePageProps): ReactElement | null {
  const { speaker, live } = selected;
  const { search, allRecent, show, setAllRecent, setSearch, holdForPreset } = layers;
  if (layers.open.settings)
    return <SettingsPage layers={layers} selected={selected} onRenamed={onRenamed} />;
  if (layers.addSpeaker) return <AddSpeakerPage layers={layers} selected={selected} />;
  if (layers.scene) return <ScenePage place={layers.scene} {...{ layers, selected, playback }} />;
  if (layers.mediaServers)
    return (
      <MediaServersPage
        layers={layers}
        speaker={speaker}
        speakerName={selected.lead?.name || 'SoundTap'}
      />
    );
  if (layers.podcasts)
    return (
      <PodcastsPage
        {...{ layers, playback, speaker }}
        player={live.player}
        revision={live.podcasts}
      />
    );
  if (allRecent) {
    return (
      <RecentPage
        recent={recent}
        speaker={speaker}
        onPlayRecent={(item) => {
          void playback.playRecent(item);
        }}
        onRemoveRecent={onRemoveRecent}
        onHoldRecent={canHold ? (item) => holdRecent(layers, playback, item) : undefined}
        onBack={() => setAllRecent(false)}
        onPresets={() => show('presets')}
      />
    );
  }
  if (!search) return null;
  return (
    // Keyed by speaker: Spotify's library and answers still on their way belong to one room.
    <SearchSheet
      key={speaker}
      mode={search}
      onMenu={() => show('drawer')}
      onPresets={() => show('presets')}
      speaker={speaker}
      onClose={() => setSearch(null)}
      onPick={(station) => {
        void playback.pick(station, null);
      }}
      onHoldStation={
        canHold
          ? (station) =>
              holdForPreset(stationEntry(station), (slot) => {
                void playback.pick(station, slot);
              })
          : undefined
      }
      onHoldSpotify={
        canHold
          ? (item) =>
              holdForPreset(spotifyEntry(item), (slot) => {
                void playback.storeSpotify(slot, item);
              })
          : undefined
      }
      onPlaySpotify={playback.playSpotify}
      player={live.player}
    />
  );
}
