// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2027 SoundTap contributors

import { statusOf } from '../failure';
import type { SpotifySetup } from '../types';
import { contract, getJSON, send } from './http';

const SETUP = '/api/spotify/setup';

// Where a speaker is in setting up Spotify's own player. 'old': its SoundTap is older than
// the setup (404); null: it did not answer.
export async function getSpotifySetup(speaker?: string): Promise<SpotifySetup | 'old' | null> {
  try {
    return await getJSON<SpotifySetup>(SETUP, speaker);
  } catch (err) {
    return statusOf(err) === 404 ? 'old' : null;
  }
}

// Hands the owner's key to a speaker, which then downloads the player when it has none.
export const setSpotifyKey = async (key: string, speaker?: string): Promise<SpotifySetup> =>
  contract<SpotifySetup>(send(SETUP, 'POST', { key }, speaker));

// A key the speaker takes: printable characters without spaces, up to 4096 (soloist.ErrKey).
// Spotify checks the key itself only when the player logs in.
export const keyLooksRight = (key: string): boolean => /^[\x21-\x7e]{8,4096}$/u.test(key.trim());
