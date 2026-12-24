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
  // Rejects when the speaker refuses: the page that asks what starts says why.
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

  // Store what is playing on a preset: a station or a Spotify list, or a podcast, whose
  // page asks first what a press starts (PlayerLayers).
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

  const storeCurrent = async (slot: number) => {
    // Only what canStore offers: a speaker in standby plays nothing to store.
    const entry = canStore ? playingEntry(live.player.station) : null;
    if (!entry) return;
    const { location, name, art } = entry;
    // A Spotify list goes in as Spotify: sent as a TuneIn id the speaker refused it.
    await replace(slot, location, async () =>
      entry.source === 'SPOTIFY'
        ? storeSpotifyPreset(slot, { uri: location, name, logo: art }, speaker)
        : storePreset(slot, { tuneInId: location, name, logo: '' }, speaker)
    ).catch(async (err: unknown) => {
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
