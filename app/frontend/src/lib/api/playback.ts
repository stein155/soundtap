// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { clean } from '../text';
import { currentLang, makeT } from '../i18n';
import { LIKED_CONTEXT } from '../spotify';
import { contract, getJSON, send } from './http';
import type { NowPlaying, Preset } from '../types';

// Liked Songs has no name of its own: Spotify, and presets saved in another language, name
// it in theirs. It is named in the page's language (useLanguage keeps it).
export const likedName = (uri: unknown, name: string): string =>
  uri === LIKED_CONTEXT ? makeT(currentLang())('spotifyLiked') : name;

// The now-playing fields as they arrive: JSON, each one checked before it is used.
interface RawNowPlaying {
  source?: unknown;
  station?: unknown;
  stationId?: unknown;
  track?: unknown;
  artist?: unknown;
  album?: unknown;
  playStatus?: unknown;
  art?: unknown;
  canSkip?: unknown;
  failed?: unknown;
  failReason?: unknown;
  podcast?: unknown;
  alarm?: unknown;
}

function podcastOf(raw: unknown): NowPlaying['podcast'] {
  if (typeof raw !== 'object' || raw === null) return undefined;
  const { feed, episode }: { feed?: unknown; episode?: unknown } = raw;
  return clean(feed) ? { feed: clean(feed), episode: clean(episode) } : undefined;
}

// Now playing: soundtapd reports {source,track,artist,station,stationId,art,playStatus};
// normalised to the shape the UI reads (standby / stationName / tuneInId). Shared by the
// /api/now fetch and the /api/events push stream (see events.ts).
export function normalizeNowPlaying(np: unknown): NowPlaying | null {
  if (typeof np !== 'object' || np === null) return null;
  const raw: RawNowPlaying = np;
  const source = clean(raw.source);
  if (!source || source === 'STANDBY' || source === 'INVALID_SOURCE') {
    return { standby: true };
  }
  const podcast = podcastOf(raw.podcast);
  return {
    standby: false,
    source,
    stationName: likedName(raw.stationId, clean(raw.station) || clean(raw.track)),
    track: clean(raw.track),
    artist: clean(raw.artist),
    album: clean(raw.album),
    playStatus: clean(raw.playStatus),
    art: clean(raw.art),
    // For an episode or a media server's file the speaker gives the file's address there,
    // which names no station: stored as one, a song played over and over as radio.
    tuneInId: podcast || source === 'UPNP' ? null : clean(raw.stationId) || null,
    canSkip: raw.canSkip === true,
    podcast,
    failed: raw.failed === true,
    ...(raw.failed === true ? { failReason: clean(raw.failReason) } : {}),
    ...(raw.alarm === true ? { alarm: true } : {}),
  };
}

export async function getNowPlaying(speaker?: string): Promise<NowPlaying | null> {
  try {
    return normalizeNowPlaying(await getJSON('/api/now', speaker));
  } catch {
    return null;
  }
}

export async function getVolume(speaker?: string): Promise<number | null> {
  try {
    const v = await getJSON<{ volume?: number; muted?: boolean }>('/api/volume', speaker);
    // The speaker keeps the level while muted; the slider shows the silence.
    if (typeof v.volume !== 'number') return null;
    return v.muted === true ? 0 : v.volume;
  } catch {
    return null;
  }
}

// The level a muted speaker returns to; null when it is not muted. A soundbar's remote can mute
// it without this page knowing the level it had.
export async function getMutedLevel(speaker?: string): Promise<number | null> {
  try {
    const v = await getJSON<{ volume?: number; muted?: boolean }>('/api/volume', speaker);
    return v.muted === true && typeof v.volume === 'number' ? v.volume : null;
  } catch {
    return null;
  }
}

// `group` marks a change made to a whole group: with the household's "volume together"
// setting on, the leader then passes the same step on to the speakers following it. A
// change to one speaker's own slider never does.
export async function setVolume(
  value: number,
  speaker?: string,
  { group = false } = {}
): Promise<unknown> {
  return send('/api/volume', 'POST', group ? { volume: value, group } : { volume: value }, speaker);
}

// Mutes or unmutes the speaker as its remote's mute key does: the level stays, and
// getMutedLevel reads it back while muted, also after a reload.
export async function setMuted(muted: boolean, speaker?: string): Promise<unknown> {
  return send('/api/mute', 'POST', { muted }, speaker);
}

// Select (play) a TuneIn station by id.
export async function selectStation(
  tuneInId: string,
  name: string,
  speaker?: string
): Promise<unknown> {
  return send('/api/play', 'POST', { stationId: tuneInId, name: clean(name) }, speaker);
}

// Play a preset slot: the speaker plays the station saved on it.
// Falls back to a direct station select if the slot has a known station id but
// the server-side play fails (e.g. native preset only known to the box).
export async function playPreset(
  slot: number,
  _standby: boolean,
  preset?: Preset | null,
  speaker?: string
): Promise<unknown> {
  try {
    return await send(`/api/play/${slot}`, 'POST', undefined, speaker);
  } catch (e) {
    if (preset?.tuneInId) return selectStation(preset.tuneInId, preset.name, speaker);
    throw e;
  }
}

// Plays an episode, or without one goes on where the show was left.
export async function playPodcast(
  feed: string,
  episode?: string,
  speaker?: string
): Promise<unknown> {
  return send('/api/podcasts/play', 'POST', { feed, episode, pick: 'resume' }, speaker);
}

export async function stopPlayback(speaker?: string): Promise<unknown> {
  return send('/api/stop', 'POST', undefined, speaker);
}

// Power off is standby (what Stop does, plus it cancels a sleep timer); power on wakes
// the speaker without choosing anything to play.
export async function setPower(on: boolean, speaker?: string): Promise<unknown> {
  return send('/api/power', 'POST', { on }, speaker);
}

// Sleep timer, kept on the speaker so it still fires with the page closed.
export interface SleepState {
  minutes: number;
  endsAt: string; // RFC 3339, '' when no timer runs
  // How long is left. endsAt is by the speaker's clock, which is not the phone's until the
  // internet has set it. A SoundTap from before this field sends only endsAt.
  secondsLeft?: number;
}

export async function getSleep(speaker?: string): Promise<SleepState | null> {
  try {
    return await getJSON<SleepState>('/api/sleep', speaker);
  } catch {
    return null;
  }
}

export async function setSleep(minutes: number, speaker?: string): Promise<SleepState | null> {
  return contract<SleepState | null>(send('/api/sleep', 'POST', { minutes }, speaker));
}

// Pause and resume exist for Spotify, whose session can hold its place; a radio stream
// has nothing to resume to, so radio only stops.
export async function setPaused(paused: boolean, speaker?: string): Promise<unknown> {
  return send(paused ? '/api/spotify/pause' : '/api/spotify/resume', 'POST', {}, speaker);
}

export type SpotifyRepeat = 'off' | 'context' | 'track';

export interface SpotifyModes {
  shuffle: boolean;
  repeat: SpotifyRepeat;
}

// Shuffle and repeat as the Spotify session has them, whoever set them.
export async function spotifyModes(speaker?: string): Promise<SpotifyModes> {
  const p = await getJSON<Partial<SpotifyModes>>('/api/spotify/player', speaker);
  return { shuffle: p.shuffle ?? false, repeat: p.repeat ?? 'off' };
}

export async function setSpotifyShuffle(on: boolean, speaker?: string): Promise<unknown> {
  return send('/api/spotify/shuffle', 'POST', { on }, speaker);
}

export async function setSpotifyRepeat(mode: SpotifyRepeat, speaker?: string): Promise<unknown> {
  return send('/api/spotify/repeat', 'POST', { mode }, speaker);
}

export interface SpotifyLiked {
  available: boolean; // false for what cannot be liked: an episode, or nothing yet
  liked: boolean;
}

export async function spotifyLiked(speaker?: string): Promise<SpotifyLiked> {
  return getJSON<SpotifyLiked>('/api/spotify/liked', speaker);
}

export async function setSpotifyLiked(on: boolean, speaker?: string): Promise<unknown> {
  return send('/api/spotify/liked', 'POST', { on }, speaker);
}

export interface TrackPosition {
  positionMs: number;
  durationMs: number; // zero: a stream without an end
  seekable: boolean;
}

export async function trackPosition(speaker?: string): Promise<TrackPosition> {
  return getJSON<TrackPosition>('/api/position', speaker);
}

// Next and previous as the speaker's own keys send them: a media server's folder moves on.
export async function skipKey(dir: 'previous' | 'next', speaker?: string): Promise<unknown> {
  const key = dir === 'next' ? 'NEXT_TRACK' : 'PREV_TRACK';
  return send('/api/key', 'POST', { key }, speaker);
}

// Pause and play as the speaker's own keys send them: a phone's player on Bluetooth.
export async function pauseKey(paused: boolean, speaker?: string): Promise<unknown> {
  return send('/api/key', 'POST', { key: paused ? 'PAUSE' : 'PLAY' }, speaker);
}

// Spotify's own previous and next: the session on the speaker moves, not this page.
export async function skipSpotify(dir: 'previous' | 'next', speaker?: string): Promise<unknown> {
  return send(`/api/spotify/${dir}`, 'POST', {}, speaker);
}
