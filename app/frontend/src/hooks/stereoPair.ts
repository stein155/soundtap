// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { useEffect, useState } from 'react';
import { getChannel } from '../lib/api/multiroom';
import { speakerArg, type Room } from './useRooms';

// Whether each grouped speaker plays one channel of a stereo pair, by id, as it answered.
export type Sides = ReadonlyMap<string, boolean>;

// The speakers grouped with this one, either way round.
const linked = (room: Room, rooms: Room[]) =>
  rooms.filter((r) => r.id !== room.id && (r.linkedTo === room.id || room.linkedTo === r.id));

// The speaker this one is grouped with, either way round: a pair is two speakers in one
// group, each playing one channel. With sides (usePairSides), one that answered it plays
// both does not count, as the leader of a pair can lead other speakers too; one that has not
// answered (yet, or that is away) may be half of a pair, and one that answered so goes first.
export function pairPartner(room: Room, rooms: Room[], sides?: Sides): Room | null {
  const maybe = (r: Room) => sides?.get(r.id) !== false;
  if (!maybe(room)) return null;
  const others = linked(room, rooms).filter(maybe);
  return others.find((r) => sides?.get(r.id) === true) ?? others[0] ?? null;
}

// Whether every online speaker grouped with room answered which channel it plays: until
// then, of several, the partner is a guess.
export function pairKnown(room: Room, rooms: Room[], sides: Sides): boolean {
  return linked(room, rooms).every((r) => !r.online || sides.has(r.id));
}

// Which grouped speakers play one channel of a stereo pair, each as soon as it answered. A
// speaker in no group, or offline, is not asked. Asked again when the groups change, or
// again changes.
export function usePairSides(rooms: Room[], again?: unknown): Sides {
  const [sides, setSides] = useState<Sides>(new Map());
  const grouped = rooms
    .filter((r) => r.online && (r.linkedTo !== null || rooms.some((f) => f.linkedTo === r.id)))
    .map((r) => r.id)
    .sort()
    .join('\n');
  useEffect(() => {
    const live = { on: true };
    for (const id of grouped === '' ? [] : grouped.split('\n')) {
      void getChannel(speakerArg({ id })).then((c) => {
        if (live.on) setSides((was) => new Map(was).set(id, c === 'left' || c === 'right'));
      });
    }
    return () => {
      live.on = false;
    };
  }, [grouped, again]);
  return sides;
}

// The speakers this one can pair with: online and not in another group, as leader or as
// follower. One already following this speaker is fine, pairing just takes it over.
export function pairCandidates(room: Room, rooms: Room[]): Room[] {
  const inOtherGroup = (r: Room) =>
    (r.linkedTo !== null && r.linkedTo !== room.id) ||
    rooms.some((f) => f.linkedTo === r.id && f.id !== room.id);
  return rooms.filter((r) => r.online && r.id !== room.id && !inOtherGroup(r));
}
