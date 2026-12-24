// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import type { SelectedRoom } from '../../../hooks/useSelectedRoom';
import { playingEntry } from '../../../lib/favorites';
import { podcastEntry } from '../../../lib/podcasts';
import type { AlarmItem, Scene } from '../../../lib/types';

// How loud a speaker starts whose own volume is not known.
const VOLUME = 20;
const loud = (volume: number | null | undefined): number =>
  volume !== null && volume !== undefined && volume > 0 ? volume : VOLUME;

// A speaker as the editor shows it: on when it takes part, away when it does not answer.
export type Part = Scene['rooms'][number] & { readonly on: boolean; readonly away: boolean };

// What plays now, for a scene to play; of a podcast the show, not the one episode.
function playing({ station }: SelectedRoom['live']['player']): AlarmItem | null {
  if (!station?.podcast) return playingEntry(station);
  return podcastEntry({ feed: station.podcast.feed, name: station.name, art: '' }, 'new');
}

// A new scene: what plays now, where it plays and as loud as it does. Its id is '' until the
// speaker gives it one.
export function newScene({
  lead,
  members,
  live,
}: Pick<SelectedRoom, 'lead' | 'members' | 'live'>): Omit<Scene, 'item'> & {
  item: AlarmItem | null;
} {
  const rooms = lead ? [lead, ...members] : [];
  return {
    id: '',
    name: '',
    item: playing(live.player),
    rooms: rooms.map(({ id, name, volume }) => ({ id, name, volume: loud(volume) })),
  };
}

// Every speaker there is, and the ones the scene names that are not around, each with what was
// changed about it here.
export function partsOf(
  rooms: SelectedRoom['rooms'],
  stored: Scene['rooms'],
  changed: Readonly<Record<string, Pick<Part, 'on' | 'volume'>>>
): Part[] {
  const known = rooms.map(({ id, name, volume, online }): Part => {
    const own = stored.find((room) => room.id === id);
    return { id, name, on: own !== undefined, away: !online, volume: own?.volume ?? loud(volume) };
  });
  const gone = stored
    .filter(({ id }) => rooms.every((room) => room.id !== id))
    .map((room): Part => ({ ...room, on: true, away: true }));
  return [...known, ...gone].map((part) => ({ ...part, ...changed[part.id] }));
}
