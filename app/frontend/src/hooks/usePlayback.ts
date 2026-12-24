// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { useEffect, useEffectEvent, useState } from 'react';
import { storePreset } from '../lib/api';
import { failText } from '../lib/playback';
import { isStreamUrl } from '../lib/station';
import { statusOf } from '../lib/failure';
import type { Scene, Station } from '../lib/types';
import type { RecentItem } from '../lib/recent';
import type { Source } from '../lib/rooms';
import type { Room } from './useRooms';
import { useI18n } from '../lib/i18n';
import type { Block, Notify, ReportFailure } from './useErrorReporter';
import type { SelectedRoom } from './useSelectedRoom';
import type { PlaySpotify } from './useSpotifyLibrary';
import { useSettling, type PlaybackContext } from './playback/context';
import { presetStores, type PresetStores } from './playback/presets';
import { sceneStarter, type SceneRef } from './playback/scenes';
import { roomPowerer, roomTransporter, useSourcePicks } from './playback/rooms';
import { useEpisodeSkips } from './playback/skips';
import { starters, type PlayShow } from './playback/starters';
import { transports } from './playback/transport';

export interface Playback {
  playSlot: (slot: number) => Promise<void>;
  pick: (station: Station, slot: number | null) => Promise<void>;
  playRecent: (item: RecentItem) => Promise<void>;
  playShow: PlayShow;
  playSpotify: PlaySpotify;
  transport: () => Promise<void>;
  skip: (dir: 'previous' | 'next') => Promise<void>;
  // An episode goes on from another place: its buffering is no start.
  skipping: boolean;
  canStore: boolean;
  storeCurrent: (slot: number) => Promise<void>;
  storePodcast: PresetStores['storePodcast'];
  storeSpotify: (
    slot: number,
    item: { uri: string; name: string; artwork?: string | undefined }
  ) => Promise<void>;
  playScene: (scene: SceneRef) => Promise<void>;
  // The id of the scene on its way, from Home or a preset; '' when none is.
  startingScene: string;
  // Rejects when the speaker refuses: the scene's page says why.
  storeScene: (slot: number, scene: Scene) => Promise<void>;
  setSource: (source: Source) => Promise<void>;
  power: (on: boolean) => Promise<void>;
  roomTransport: (room: Room) => Promise<'empty' | undefined>;
  roomPower: (room: Room, on: boolean) => Promise<void>;
}

// Everything that starts, stops or changes what a room plays. The selected room goes
// through useSpeaker's optimistic state, so a tap shows at once; any other room is
// asked directly and re-read a moment later. A request that fails says so (`failed`)
// and the speaker's real state is read back.
export function usePlayback(
  { live, speaker, lead, roomsState }: SelectedRoom,
  failed: ReportFailure,
  notify?: Notify,
  block?: Block
): Playback {
  const { t } = useI18n();
  const leadFailed = failed(lead?.name || '');

  // The request went through but the speaker could not play what it was given.
  const { gaveUp } = live;
  const reportGaveUp = useEffectEvent(() => {
    const podcast = gaveUp?.podcast && (failText(live.nowPlaying, t) ?? t('podFailOther'));
    block?.(podcast ?? t('playGaveUp'));
  });
  useEffect(() => {
    if (gaveUp) reportGaveUp(); // once per failure: a new language must not replay it
  }, [gaveUp]);

  const { begin, settle } = useSettling(live);
  const c: PlaybackContext = {
    live,
    speaker,
    lead,
    roomsState,
    failed,
    leadFailed,
    notify,
    block,
    t,
    begin,
    settle,
  };
  const [startingScene, setStartingScene] = useState('');
  const playScene = sceneStarter(c, setStartingScene, block);
  const { playSlot, playStation, playRecent, playShow, playSpotify } = starters(c, playScene);
  const { stop, transport, skip: send, power } = transports(c);
  const { skipping, skip } = useEpisodeSkips(live.player, send);
  const setSource = useSourcePicks(c, stop);
  const roomTransport = roomTransporter(c, { transport, playSlot });
  const roomPower = roomPowerer(c, { power });

  // A station played, or stored when held onto a slot. Storing does not also play: that cut
  // off whatever the room was playing.
  const pick = async (station: Station, slot: number | null) => {
    if (!station.tuneInId) return;
    if (slot === null) {
      await playStation(station);
      return;
    }
    await storePreset(slot, station, speaker).catch((err: unknown) =>
      // The speaker refused the address itself: say so, not "refused that".
      statusOf(err) === 400 && isStreamUrl(station.tuneInId)
        ? notify?.(t('customHelpInvalid'))
        : leadFailed(err)
    );
    await live.refreshPresets();
  };

  return {
    playSlot,
    pick,
    playRecent,
    playShow,
    playSpotify,
    transport,
    skip,
    skipping,
    playScene,
    startingScene,
    ...presetStores(c),
    setSource,
    power,
    roomTransport,
    roomPower,
  };
}
