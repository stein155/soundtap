// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { describe, it, expect, vi, afterEach } from 'vitest';
import {
  statusView,
  spotifyLinked,
  idOf,
  spotifyPlay,
  spotifyStatus,
  SpotifyError,
  LIKED_CONTEXT,
  playingTrack,
} from './spotify';
import { must } from '../test/must';
import { refused } from './failure';

const status = (over: Partial<Parameters<typeof statusView>[0] & object>) => ({
  available: true,
  authenticated: false,
  connected: false,
  reauthRequired: false,
  state: 'unpaired',
  ...over,
});

describe('statusView', () => {
  it('maps every session state to one view', () => {
    expect(statusView(null)).toBe('unavailable');
    expect(statusView(status({ available: false, state: 'unavailable' }))).toBe('unavailable');
    expect(statusView(status({}))).toBe('pair');
    expect(statusView(status({ authenticated: true, state: 'reconnecting' }))).toBe('connecting');
    expect(statusView(status({ reauthRequired: true, state: 'auth_required' }))).toBe('reauth');
    expect(statusView(status({ authenticated: true, connected: true }))).toBe('ready');
  });
});

describe('spotifyLinked', () => {
  it('counts a session that is still coming up, and no speaker that asks to link', () => {
    expect(spotifyLinked(status({ authenticated: true, connected: true }))).toBe(true);
    expect(spotifyLinked(status({ authenticated: true, state: 'reconnecting' }))).toBe(true);
    expect(spotifyLinked(status({}))).toBe(false);
    expect(spotifyLinked(status({ reauthRequired: true, state: 'auth_required' }))).toBe(false);
    expect(spotifyLinked(null)).toBe(false);
  });
});

describe('api', () => {
  afterEach(() => vi.restoreAllMocks());

  it('takes the id out of a URI', () => {
    expect(idOf('spotify:album:2noRn2Aes5aoNVsU6iWThc')).toBe('2noRn2Aes5aoNVsU6iWThc');
  });

  it('posts a track inside its context', async () => {
    const fetchMock = vi
      .spyOn(globalThis, 'fetch')
      .mockResolvedValue(new Response('{"status":"ok"}', { status: 200 }));
    await spotifyPlay('spotify:track:x', LIKED_CONTEXT);
    const [url, init] = must(fetchMock.mock.calls[0], 'a fetch');
    expect(String(url)).toContain('/api/spotify/play');
    expect(JSON.parse(String(init?.body))).toEqual({
      uri: 'spotify:track:x',
      context: LIKED_CONTEXT,
    });
  });

  it('surfaces the speaker error code', async () => {
    vi.spyOn(globalThis, 'fetch').mockResolvedValue(
      new Response('{"error":"spotify_not_authenticated"}', { status: 409 })
    );
    await expect(spotifyStatus()).rejects.toEqual(
      new SpotifyError('spotify_not_authenticated', 409)
    );
  });

  // A speaker without the route says no (404): asking it again cannot help, unlike a 502 from
  // the speaker passing the call on to one that is away. Before, both looked alike.
  it('tells a refusal from a speaker that could not be reached', async () => {
    vi.spyOn(globalThis, 'fetch')
      .mockResolvedValueOnce(new Response('{"error":"not_found"}', { status: 404 }))
      .mockResolvedValueOnce(new Response('{"error":"unreachable"}', { status: 502 }));
    expect(refused(await spotifyStatus().catch((e: unknown) => e))).toBe(true);
    expect(refused(await spotifyStatus().catch((e: unknown) => e))).toBe(false);
  });

  // Every call carries a deadline, so a hung request can't stall the status poll.
  it('gives every request a deadline', async () => {
    const fetchMock = vi
      .spyOn(globalThis, 'fetch')
      .mockResolvedValue(new Response('{"status":"ok"}', { status: 200 }));
    await spotifyStatus();
    expect(fetchMock.mock.calls[0]?.[1]?.signal).toBeInstanceOf(AbortSignal);
  });
});

describe('playingTrack', () => {
  const by = (name: string) => [{ uri: `spotify:artist:${name}`, name }];
  const page = {
    context: 'spotify:playlist:1',
    title: 'Mix',
    tracks: [
      { uri: 'spotify:track:1', name: 'Hello', artists: by('A'), durationMs: 0 },
      { uri: 'spotify:track:2', name: 'Hello', artists: by('B'), durationMs: 0 },
    ],
  };
  const on = (over: object) => ({
    name: 'Mix',
    art: '',
    tuneInId: 'spotify:playlist:1',
    track: 'Hello',
    artist: 'B',
    ...over,
  });

  it('finds the song by name and artist, in the list that plays', () => {
    expect(playingTrack(page, on({}))).toBe(1);
    expect(playingTrack(page, on({ artist: 'C' }))).toBe(0);
    expect(playingTrack(page, on({ tuneInId: 'spotify:playlist:2' }))).toBe(-1);
    expect(playingTrack(page, on({ track: '' }))).toBe(-1);
    expect(playingTrack(page, null)).toBe(-1);
  });

  it('goes by the name of the list while it starts', () => {
    expect(playingTrack(page, on({ tuneInId: null }))).toBe(1);
    expect(playingTrack(page, on({ tuneInId: null, name: 'Other' }))).toBe(-1);
  });
});
