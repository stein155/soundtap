// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { renderHook } from '@testing-library/react';
import { describe, expect, it, vi } from 'vitest';
import type { NowPlaying, Player, PlayerStation } from '../lib/types';
import { room } from './testFixtures';
import { useSelectedRoom } from './useSelectedRoom';

const at = vi.hoisted((): { now: unknown; player: unknown } => ({ now: null, player: null }));
vi.mock('./useRooms', async (orig) => ({
  ...(await orig<typeof import('./useRooms')>()),
  useRooms: () => ({
    rooms: [room({ id: 'A', now: { standby: true } })],
    loaded: true,
    patch: vi.fn(),
  }),
}));
vi.mock('./useSpeaker', () => ({
  useSpeaker: () => ({ nowPlaying: at.now, player: at.player, volume: 0 }),
}));

const podcast = { feed: 'https://pod.example/feed', episode: 'e2' };
const episode: PlayerStation = {
  name: 'De Ochtend',
  art: '',
  tuneInId: null,
  track: 'Kerst',
  artist: '',
  podcast,
  source: 'UPNP',
};
const station: PlayerStation = {
  name: 'FIP',
  art: '',
  tuneInId: 's1',
  track: '',
  artist: '',
  source: 'TUNEIN',
};
const shown = (now: NowPlaying, starting: PlayerStation, status: Player['status']) => {
  at.now = now;
  at.player = { status, station: starting };
  return renderHook(() => useSelectedRoom()).result.current.lead?.now;
};

describe('what the selected room shows while something starts', () => {
  it('is an episode, over a list that plays', () => {
    const spotify = { standby: false, source: 'SPOTIFY', canSkip: true, playStatus: 'PLAY_STATE' };
    const now = shown(spotify, episode, 'starting');
    expect(now).toMatchObject({ source: 'UPNP', podcast, canSkip: false });
  });

  it('is a station, over an episode that plays', () => {
    const now = shown({ standby: false, source: 'UPNP', podcast }, station, 'starting');
    expect(now?.source).toBe('TUNEIN');
    expect(now?.podcast).toBeUndefined();
  });

  it('keeps what a source can do once it plays', () => {
    const spotify = { standby: false, source: 'SPOTIFY', canSkip: true };
    const now = shown(spotify, { ...station, source: 'SPOTIFY' }, 'playing');
    expect(now?.canSkip).toBe(true);
  });
});
