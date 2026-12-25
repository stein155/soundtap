// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import {
  getPresets,
  storePodcastPreset,
  storePreset,
  storeScenePreset,
  storeSpotifyPreset,
} from '../../lib/api';
import { playingEntry } from '../../lib/favorites';
import { feedOf, PODCAST } from '../../lib/podcastRef';
import { playsOf, storing } from '../../lib/presets';
import type { FavoriteEntry, Preset, Scene } from '../../lib/types';
import type { PlaybackContext } from './context';

export interface PresetStores {
  storeSpotify: (
    slot: number,
    item: { uri: string; name: string; artwork?: string | undefined }
  ) => Promise<void>;
  canStore: boolean;
  storeCurrent: (slot: number) => Promise<void>;
  // A show picked from a list, with what a press starts. Rejects when the speaker refuses:
  // the page that asks what starts says why.
  storePodcast: (slot: number, entry: FavoriteEntry) => Promise<void>;
  // Rejects when the speaker refuses: the scene's page says why.
  storeScene: (slot: number, scene: Scene) => Promise<void>;
}

// Storing on a preset: a Spotify item held onto a slot, or with Undo what is playing,
// a podcast or a scene.
export function presetStores({
  live,
  speaker,
  notify,
  t,
  leadFailed,
}: PlaybackContext): PresetStores {
  const storeSpotify = async (
    slot: number,
    item: { uri: string; name: string; artwork?: string | undefined }
  ) => {
    await storeSpotifyPreset(slot, { ...item, logo: item.artwork }, speaker).catch(leadFailed);
    await live.refreshPresets();
  };

  // Store what is playing on a preset: a station, a Spotify list or a podcast's show.
  const { status, station } = live.player;
  const canStore = status === 'playing' && !!(station?.podcast?.feed ?? station?.tuneInId);
  // Puts a preset back as it was, for "Undo". Only kinds the page can store.
  // `now` is what the edit left in the slot (a station id, null for empty): if the slot
  // holds something else by the time Undo is tapped, someone changed it and it stays.
  const restore = (slot: number, prev: Preset | null, now: string | null) => {
    if (!prev) return undefined;
    const put = storing(slot, prev, speaker);
    if (!put) return undefined;
    const undo = async () => {
      const cur = (await getPresets(speaker))?.[slot - 1] ?? null;
      if (playsOf(cur) === now) await put().catch(leadFailed);
      else notify?.(t('presetChanged', { slot }));
      await live.refreshPresets();
    };
    return () => {
      void undo();
    };
  };

  // It replaces at once; say so (iOS has no vibration), with a way back.
  const replace = async (slot: number, now: string, store: () => Promise<unknown>) => {
    const prev = live.presets[slot - 1] ?? null;
    await store();
    notify?.(t('presetStored', { slot }), restore(slot, prev, now));
    await live.refreshPresets();
  };

  // Of a podcast the show goes on the preset: a press goes on where the listener was, or
  // starts what the first preset this show is on already starts. A held key on the speaker
  // stores what the show was started with, which the speaker does not tell the page: the
  // same, but for a show started by an alarm or a scene, or one on two presets.
  const playingShow = (): FavoriteEntry | null => {
    const feed = station?.podcast?.feed;
    if (!feed) return null;
    const on = live.presets.find((p) => p?.source === PODCAST && feedOf(p.location) === feed);
    const location = on?.location ?? `resume:${feed}`;
    return { source: PODCAST, name: station.name, location, art: station.art };
  };

  const storeCurrent = async (slot: number) => {
    // Only what canStore offers: a speaker in standby plays nothing to store.
    const entry = canStore ? (playingShow() ?? playingEntry(station)) : null;
    if (!entry) return;
    const { source, location, name, art } = entry;
    const store = async () => {
      if (source === PODCAST)
        return storePodcastPreset(slot, { name, location, logo: art }, speaker);
      // A Spotify list goes in as Spotify: sent as a TuneIn id the speaker refused it.
      if (source === 'SPOTIFY')
        return storeSpotifyPreset(slot, { uri: location, name, logo: art }, speaker);
      return storePreset(slot, { tuneInId: location, name, logo: '' }, speaker);
    };
    await replace(slot, location, store).catch(async (err: unknown) => {
      leadFailed(err);
      await live.refreshPresets();
    });
  };

  const storePodcast = async (slot: number, { name, location, art }: FavoriteEntry) =>
    replace(slot, location, async () =>
      storePodcastPreset(slot, { name, location, logo: art }, speaker)
    );

  const storeScene = async (slot: number, scene: Scene) =>
    replace(slot, scene.id, async () => storeScenePreset(slot, scene, speaker));

  return { storeSpotify, canStore, storeCurrent, storePodcast, storeScene };
}
