// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

// Spotify playback through the speaker. The speaker owns the Spotify
// session; this module only ever sees SoundTap's own models — never a token.
import { contract, deadline } from './api/http';
import { apiFetch, apiURL } from './base';
import type { TranslateFn } from './i18n';

// Plays a track (uri), a list (context), or a list from one of its tracks. `item` is what
// then plays by name and what a held preset key stores.
export interface PlayItem {
  uri: string;
  name: string;
  artwork?: string | undefined;
}

// The song a list starts at, for the bars to name while it starts.
export interface PlayTrack {
  name: string;
  artist: string;
  artwork?: string | undefined;
}

export type PlaySpotify = (
  uri: string | undefined,
  context: string | undefined,
  item: PlayItem,
  track?: PlayTrack
) => Promise<void>;

export interface SpotifyStatus {
  available: boolean;
  authenticated: boolean;
  connected: boolean;
  reauthRequired: boolean;
  state: string;
}

// The pseudo context for "play my Liked Songs"; the speaker resolves it.
export const LIKED_CONTEXT = 'spotify:collection';

// Recent plays can come back as a Spotify playlist with the English name stored on it.
export function recentSpotifyName(uri: string | null, name: string, t: TranslateFn): string {
  const likedPlaylist = uri?.startsWith('spotify:playlist:') === true && name === 'Liked Songs';
  return uri === LIKED_CONTEXT || likedPlaylist ? t('spotifyLiked') : name;
}

export class SpotifyError extends Error {
  public code: string;
  // The HTTP status of the speaker's answer, which refused() reads (a 4xx: the speaker said no).
  public status: number | undefined;

  public constructor(code: string, status?: number) {
    super(code);
    this.code = code;
    this.status = status;
  }
}

// The speaker gives a Spotify call up to 15 s; without a deadline of its own a hung request
// held the status poll forever and the tab span until a reload.
const SPOTIFY_TIMEOUT_MS = 20000;

async function call<T>(path: string, init?: RequestInit, speaker?: string): Promise<T> {
  const r = await apiFetch(apiURL(path, speaker), {
    ...init,
    signal: init?.signal ?? deadline(SPOTIFY_TIMEOUT_MS),
  });
  if (!r.ok) {
    let code = 'spotify_playback_failed';
    try {
      const body: unknown = await r.json();
      const fields: { error?: unknown } = typeof body === 'object' && body !== null ? body : {};
      if (typeof fields.error === 'string') code = fields.error;
    } catch {
      /* not JSON */
    }
    throw new SpotifyError(code, r.status);
  }
  return contract<T>(r.json());
}

const post = async <T>(path: string, body?: unknown, speaker?: string): Promise<T> =>
  call<T>(
    path,
    {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(body ?? {}),
    },
    speaker
  );

export const spotifyStatus = async (speaker?: string): Promise<SpotifyStatus> =>
  call<SpotifyStatus>('/api/spotify/status', undefined, speaker);
// item is what a held preset key stores while this plays (the same as a preset made here).
export const spotifyPlay = async (
  uri: string | undefined,
  context?: string,
  item?: { uri: string; name: string; artwork?: string | undefined },
  speaker?: string
): Promise<{ status: string }> =>
  post<{ status: string }>(
    '/api/spotify/play',
    {
      uri: uri ?? '',
      context: context ?? '',
      item: item && { uri: item.uri, name: item.name, art: item.artwork ?? '' },
    },
    speaker
  );

// statusView turns the session state into the one thing the sheet should show.
export type SpotifyView = 'ready' | 'pair' | 'reauth' | 'connecting' | 'unavailable';
export function statusView(s: SpotifyStatus | null): SpotifyView {
  if (s?.available !== true) return 'unavailable';
  if (s.connected) return 'ready';
  if (s.reauthRequired) return 'reauth';
  if (s.authenticated) return 'connecting';
  return 'pair';
}

// Whether an account is linked on the speaker, so that what is stored from Spotify (a preset,
// an alarm, a scene) plays when its time comes. A session still coming up counts: the link is
// there and the speaker finishes it by itself.
export const spotifyLinked = (s: SpotifyStatus | null): boolean =>
  ['ready', 'connecting'].includes(statusView(s));
