// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { Suspense, useState, type ReactElement } from 'react';
import { NowPlayingSheet } from '../../components/organisms/NowPlayingSheet';
import { PodcastPreset } from '../../components/organisms/Podcasts/loadPodcasts';
import { PresetsSheet } from '../../components/organisms/PresetsSheet';
import { SpeakersSheet } from '../../components/organisms/SpeakersSheet';
import { GroupSheet } from '../../components/organisms/GroupSheet';
import type { RecentItem } from '../../lib/recent';
import type { useFavorites } from '../../hooks/useFavorites';
import type { useGrouping } from '../../hooks/useGrouping';
import type { Playback } from '../../hooks/usePlayback';
import type { useRoomVolume } from '../../hooks/useRoomVolume';
import type { SelectedRoom } from '../../hooks/useSelectedRoom';
import type { useSleepTimer } from '../../hooks/useSleepTimer';
import type { Room } from '../../hooks/useRooms';
import { playingEntry } from '../../lib/favorites';
import { PODCAST } from '../../lib/podcastRef';
import type { Layers } from './useLayers';

interface PlayerLayersProps {
  readonly layers: Layers;
  readonly selected: SelectedRoom;
  readonly playback: Playback;
  readonly grouping: ReturnType<typeof useGrouping>;
  readonly volume: ReturnType<typeof useRoomVolume>;
  readonly sleep: ReturnType<typeof useSleepTimer>;
  readonly favorites: ReturnType<typeof useFavorites>;
  readonly starting: boolean;
  readonly onMute: (room: Room) => void;
}

// The favorites under the presets: add what is held or plays, play one, remove one.
const favoriteActions = (
  favorites: PlayerLayersProps['favorites'],
  playback: PlayerLayersProps['playback'],
  entry: () => ReturnType<typeof playingEntry> | undefined
) => ({
  items: favorites.items,
  loading: favorites.loading,
  onAdd: () => {
    const e = entry();
    if (e) void favorites.add(e);
  },
  canAdd: entry() !== null,
  onPlay: (item: RecentItem) => {
    void playback.playRecent(item);
  },
  onRemove: (item: RecentItem) => {
    void favorites.remove(item);
  },
});

// The presets sheet, with a station held to be stored and the favorites under it.
function PlayerPresets({
  layers,
  selected,
  playback,
  favorites,
}: Pick<PlayerLayersProps, 'layers' | 'selected' | 'playback' | 'favorites'>): ReactElement {
  const { open, hide, saving, setSaving, setPodcastPreset } = layers;
  const { speaker, live, rooms, lead } = selected;
  const { station } = live.player;
  return (
    <PresetsSheet
      open={open.presets}
      onClose={() => {
        hide('presets');
        setSaving(null);
      }}
      presets={live.presets}
      player={live.player}
      loading={live.loading}
      speaker={speaker}
      canStore={playback.canStore}
      startingScene={playback.startingScene}
      onPlay={(slot) => {
        void playback.playSlot(slot);
      }}
      saving={saving?.entry.name ?? null}
      onSave={(slot) => saving?.store(slot)}
      onStore={(slot) => {
        // Of a podcast the show goes on the preset, and its page asks what a press starts.
        if (station?.podcast)
          setPodcastPreset({
            slot,
            show: { feed: station.podcast.feed, name: station.name, art: '' },
          });
        else void playback.storeCurrent(slot);
      }}
      favorites={
        saving?.entry.source === PODCAST
          ? null
          : favoriteActions(favorites, playback, () => saving?.entry ?? playingEntry(station))
      }
      others={rooms.filter((r) => r.id !== lead?.id)}
    />
  );
}

// What a show on its way to a preset starts. Loaded when first asked for, and kept from then
// on: it fades away after its show is gone.
function PodcastOnPreset({
  layers: { podcastPreset, setPodcastPreset },
  selected: { speaker, live },
  playback,
}: Pick<PlayerLayersProps, 'layers' | 'selected' | 'playback'>): ReactElement | null {
  const [asked, setAsked] = useState(false);
  if (podcastPreset && !asked) setAsked(true);
  if (!asked) return null;
  return (
    <Suspense fallback={null}>
      <PodcastPreset
        preset={podcastPreset}
        speaker={speaker}
        presets={live.presets}
        onStore={playback.storePodcast}
        onClose={() => setPodcastPreset(null)}
      />
    </Suspense>
  );
}

// The layers of the selected room's player: its presets, its card and now playing.
export function PlayerLayers({
  layers,
  selected,
  playback,
  grouping,
  volume,
  sleep,
  favorites,
  starting,
  onMute,
}: PlayerLayersProps): ReactElement | null {
  const { open, show, hide, showSettings, openSearch } = layers;
  const { lead, members } = selected;
  if (!lead) return null;
  const group = [lead, ...members];

  // The transport of a room that plays nothing starts its first preset; with no preset
  // to start it offers a station instead of doing nothing.
  const start = () => {
    void playback.roomTransport(lead).then((result) => {
      if (result === 'empty') openSearch({});
    });
  };

  return (
    <>
      <PlayerPresets
        layers={layers}
        selected={selected}
        playback={playback}
        favorites={favorites}
      />
      <PodcastOnPreset {...{ layers, selected, playback }} />
      <SpeakersSheet
        open={open.speakers}
        onClose={() => hide('speakers')}
        selected={selected}
        playback={playback}
        onSettings={(room, section) => showSettings(room.id, section)}
        onGroup={() => show('group')}
      />
      <GroupSheet
        open={open.group}
        onClose={() => hide('group')}
        selected={selected}
        grouping={grouping}
        volume={volume}
      />
      <NowPlayingSheet
        open={open.nowPlaying}
        onClose={() => hide('nowPlaying')}
        lead={lead}
        members={members}
        starting={starting}
        sleepTimer={sleep.timer}
        onTransport={() => {
          void playback.transport();
        }}
        onSkip={playback.skip}
        onStart={start}
        onSleep={(minutes) => {
          void sleep.start(minutes);
        }}
        onVolume={group.length > 1 ? volume.setGroupVolume : (v) => volume.setRoomVolume(lead, v)}
        onMute={group.length > 1 ? undefined : () => onMute(lead)}
        onPresets={() => show('presets')}
        onSpeaker={() => show('speakers')}
        onGroup={() => show('group')}
      />
    </>
  );
}
