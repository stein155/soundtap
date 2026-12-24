// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { radius, radiusSm } from '../../../ui/tokens';

// How big a square of artwork is where it sits, its corners, and its initials' size.
export interface ArtLook {
  readonly size: number | '100%';
  readonly radius: number;
  readonly letters: number;
}

const tile = (size: number | '100%', corner: number, letters: number): ArtLook => ({
  size,
  radius: corner,
  letters,
});

export const artLook = {
  // The player bar's.
  mini: tile(44, radiusSm, 15),
  // The now-playing screen's, as wide as its column.
  nowPlaying: tile('100%', 0, 40),
  // A tile on home's shelves.
  card: tile('100%', radius, 40),
  // A tile on Spotify's ribbons, and an artist's circle.
  ribbon: tile('100%', radius, 28),
  round: tile('100%', 999, 28),
  // A row's: a preset, a recent station, a favourite.
  preset: tile(56, radius, 20),
  row: tile(56, radius, 24),
  favourite: tile(48, radius, 24),
  // An episode's in a list, a followed show's, and the one a show's page starts with.
  episode: tile(52, radius, 18),
  cover: tile('100%', radius, 28),
  show: tile(92, radius, 26),
  // A choice's: what an alarm plays.
  choice: tile(40, radius, 13),
  // What a scene plays, and a preset to put one on.
  slot: tile(44, radius, 15),
} satisfies Record<string, ArtLook>;
