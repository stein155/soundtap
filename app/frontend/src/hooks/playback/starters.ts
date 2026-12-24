// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { playPodcast, playPreset, selectStation } from '../../lib/api';
import { isScene } from '../../lib/scenes';
import { spotifyPlay } from '../../lib/spotify';
import { feedOf, PODCAST, startFailure, type ShowRef } from '../../lib/podcastRef';
import type { RecentItem } from '../../lib/recent';
import type { PlayTarget, Preset } from '../../lib/types';
import type { PlaySpotify } from '../useSpotifyLibrary';
import type { PlaybackContext } from './context';
import type { SceneRef } from './scenes';

export interface Playable {
  tuneInId: string;
  name: string;
  logo?: string;
}

export type PlayShow = (show: ShowRef, episode?: { id: string; title: string }) => Promise<void>;

type Mine = ReturnType<PlaybackContext['live']['playOptimistic']>;

export interface Starters {
  playSlot: (slot: number) => Promise<void>;
  playStation: (station: Playable) => Promise<void>;
  playRecent: (item: RecentItem) => Promise<void>;
  // An episode, or without one the show from where it was left.
  playShow: PlayShow;
  // Rejects when the speaker refuses: the library says why on its own page.
  playSpotify: PlaySpotify;
}

// An episode as the speaker says it plays, one not chosen yet too.
const playedAs = (feed: string, episode = ''): Pick<PlayTarget, 'source' | 'podcast'> => ({
  source: 'UPNP',
  podcast: { feed, episode },
});

// A preset on its way: a show on it plays as an episode.
const presetTarget = (preset: Preset): PlayTarget =>
  preset.source === PODCAST ? { ...preset, ...playedAs(feedOf(preset.location)) } : preset;

// Starting an episode: like a station, shown at once, and a repeat ignored until settled.
const showStarter =
  (
    { live, speaker, begin, settle, block, t }: PlaybackContext,
    playFailed: (mine: Mine) => (err?: unknown) => void
  ): PlayShow =>
  async (show, episode) => {
    const key = `${speaker}|podcast:${show.feed}|${episode?.id ?? ''}`;
    if (!begin(key)) return;
    const mine = live.playOptimistic({
      name: show.name,
      logo: show.art,
      track: episode?.title,
      ...playedAs(show.feed, episode?.id),
    });
    live.nudge();
    await playPodcast(show.feed, episode?.id, speaker).catch((err: unknown) => {
      // The podcast's own server, or an episode it took away: not the speaker's doing.
      const why = startFailure(err);
      if (why === null || !block) {
        playFailed(mine)(err);
        return;
      }
      live.cancelPending(mine);
      block(t(why));
    });
    settle(key);
  };

// Starting something on the selected room: shown as playing at once, a repeat tap ignored
// until the request has settled.
export function starters(
  c: PlaybackContext,
  playScene: (scene: SceneRef) => Promise<void>
): Starters {
  const { live, speaker, lead, failed, begin, settle } = c;
  // A failed request withdraws the target it set, not a newer tap's.
  const playFailed = (mine: Mine) => (err?: unknown) => {
    live.cancelPending(mine);
    failed(lead?.name || '', 'actionFailed', true)(err);
  };

  const playSlot = async (slot: number) => {
    const preset = live.presets[slot - 1];
    // Not by its key: the page names the speakers a scene goes without.
    if (preset && isScene(preset)) {
      await playScene({ id: preset.location, name: preset.name });
      return;
    }
    const key = `${speaker}|preset:${slot}`;
    if (!preset || !begin(key)) return;
    const wasPlaying = live.player.status === 'playing';
    const mine = live.playOptimistic(presetTarget(preset));
    live.nudge();
    await playPreset(slot, !wasPlaying, preset, speaker).catch(playFailed(mine));
    settle(key);
  };

  const playStation = async (station: Playable) => {
    const key = `${speaker}|station:${station.tuneInId}`;
    if (!begin(key)) return;
    const mine = live.playOptimistic({ ...station, source: 'TUNEIN' });
    live.nudge();
    await selectStation(station.tuneInId, station.name, speaker).catch(playFailed(mine));
    settle(key);
  };

  // Like a station: shown as starting at once, and a repeat is ignored until settled.
  const playSpotify: PlaySpotify = async (uri, context, item, track) => {
    const key = `${speaker}|spotify:${uri ?? context ?? item.uri}`;
    if (!begin(key)) return;
    const mine = live.playOptimistic({
      name: item.name,
      logo: track?.artwork ?? item.artwork,
      track: track?.name,
      artist: track?.artist,
      source: 'SPOTIFY',
    });
    live.nudge();
    try {
      await spotifyPlay(uri, context, item, speaker);
    } catch (err) {
      live.cancelPending(mine);
      throw err;
    } finally {
      settle(key);
    }
  };

  const playShow = showStarter(c, playFailed);

  const playRecent = async (item: RecentItem) => {
    if (item.feed) {
      await playShow({ feed: item.feed, name: item.name, art: item.art });
      return;
    }
    if (item.tuneInId) {
      await playStation({ tuneInId: item.tuneInId, name: item.name, logo: item.art });
      return;
    }
    if (item.spotifyUri) {
      // A track plays on its own; a list (or Liked Songs) is the context.
      const { spotifyUri: uri, name, art: artwork } = item;
      const [track, list] = uri.startsWith('spotify:track:') ? [uri] : [undefined, uri];
      await playSpotify(track, list, { uri, name, artwork }).catch(
        failed(lead?.name || '', 'actionFailed', true)
      );
    }
  };

  return { playSlot, playStation, playRecent, playShow, playSpotify };
}
