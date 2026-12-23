// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { describe, it, expect } from 'vitest';
import { derivePlayer, pendingOutcome, type Pending } from './speakerPlayer';
import type { NowPlaying } from './types';

const reading = (track: string): NowPlaying => ({
  standby: false,
  source: 'SPOTIFY',
  playStatus: 'PLAY_STATE',
  stationName: 'Road trip',
  track,
});

// Tapped "Two" while "One" of the same list played.
const pending: Pending = {
  name: 'Road trip',
  tuneInId: null,
  logo: '',
  since: 0,
  prevName: 'Road trip',
  track: 'Two',
  artist: 'Band',
  prevTrack: 'One',
};

describe('another song of the list that plays', () => {
  it('holds the tapped song until the speaker leaves the one before it', () => {
    expect(pendingOutcome(reading('One'), pending, 1000).clear).toBe(false);
    const player = derivePlayer(pending, reading('One'), [], null);
    expect(player.status).toBe('starting');
    expect(player.station?.track).toBe('Two');
  });

  it('lets go once the tapped song plays, or a song Spotify names differently', () => {
    expect(pendingOutcome(reading('Two'), pending, 1000).clear).toBe(true);
    expect(pendingOutcome(reading('Two - Remastered'), pending, 1000).clear).toBe(true);
  });

  it('still goes by the name alone where no song was asked for', () => {
    const list = { ...pending, track: undefined };
    expect(pendingOutcome(reading('One'), list, 1000).clear).toBe(true);
  });
});
