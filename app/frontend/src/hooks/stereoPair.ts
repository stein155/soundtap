// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import type { Room } from './useRooms';

// The speaker this one is grouped with, either way round: a pair is two speakers in one
// group, each playing one channel.
export function pairPartner(room: Room, rooms: Room[]): Room | null {
  return (
    rooms.find((r) => r.id !== room.id && (r.linkedTo === room.id || room.linkedTo === r.id)) ??
    null
  );
}

// The speakers this one can pair with: online and not in another group, as leader or as
// follower. One already following this speaker is fine, pairing just takes it over.
export function pairCandidates(room: Room, rooms: Room[]): Room[] {
  const inOtherGroup = (r: Room) =>
    (r.linkedTo !== null && r.linkedTo !== room.id) ||
    rooms.some((f) => f.linkedTo === r.id && f.id !== room.id);
  return rooms.filter((r) => r.online && r.id !== room.id && !inOtherGroup(r));
}
