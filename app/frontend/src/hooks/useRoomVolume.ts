// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { useEffect, useRef, type RefObject } from 'react';
import { getVolume, setVolume } from '../lib/api';
import { createLatestSender } from '../lib/latestSender';
import { answeredLevel } from './speaker/volume';
import type { ReportFailure } from './useErrorReporter';
import { speakerArg, type Room } from './useRooms';
import type { SelectedRoom } from './useSelectedRoom';

const clampVolume = (v: number) => Math.max(0, Math.min(100, Math.round(v)));

// How long after its last move a group drag still measures from where it started.
const DRAG_MS = 1500;

export interface RoomVolume {
  setRoomVolume: (room: Room, volume: number) => void;
  showRoomVolume: (room: Room, volume: number) => void;
  setGroupVolume: (volume: number) => void;
  volumeStamp: (id: string) => number;
}

// One room's coalescing sender. The speaker may hold the level under its owner's maximum
// volume (ADR 0156), and then pushes nothing when its level stays as it was: the row shows the
// level it answers it set, unless the row has moved on since (`asked` no longer holds it).
function roomSender(
  speaker: string,
  { id }: Room,
  rows: { asked: Map<string, number>; patch: Patch },
  onFail: () => void
): (volume: number) => void {
  const { asked, patch } = rows;
  return createLatestSender(async (volume: number) => {
    const set = answeredLevel(await setVolume(volume, speaker));
    if (set === null || set === volume || asked.get(id) !== volume) return;
    asked.delete(id);
    patch(id, { volume: set });
  }, onFail);
}

// How long after a synced group drag's last step its followers are read back. The leader steps
// them one after another, so the last step can land a moment after the drag's.
const READ_BACK_MS = 3000;

type RoomsState = SelectedRoom['roomsState'];
type Patch = RoomsState['patch'];
type Rows = Pick<RoomsState, 'patch' | 'readMark'>;

// A follower drawn at a synced drag's step, read back: drawn at the level it holds instead,
// unless the page has moved it since (`asked` no longer holds the level drawn) or a push or
// poll has written it while the read was out.
async function readBack(room: Room, drawn: number, asked: Map<string, number>, rows: Rows) {
  const fresh = rows.readMark(room.id);
  const held = await getVolume(speakerArg(room));
  if (held === null || !fresh() || asked.get(room.id) !== drawn) return;
  asked.delete(room.id);
  if (held !== drawn) rows.patch(room.id, { volume: held });
}

// With volume sync on the leader steps its followers itself, and a follower its own maximum
// volume holds (ADR 0156) stays where it is and pushes nothing. Draws each follower at the
// step, and once its drag rests reads back each one still drawn so. Each room has its own
// timer, so a drag on another group does not cancel the read-back of this one.
function useFollowerDraw(asked: RefObject<Map<string, number>>, rows: Rows) {
  const timers = useRef(new Map<string, ReturnType<typeof setTimeout>>());
  useEffect(() => {
    const pending = timers.current;
    return () => {
      for (const t of pending.values()) clearTimeout(t);
    };
  }, []);
  return (drawn: readonly (readonly [Room, number])[]) => {
    for (const [room, level] of drawn) {
      asked.current.set(room.id, level);
      rows.patch(room.id, { volume: level });
      clearTimeout(timers.current.get(room.id));
      const t = setTimeout(() => {
        timers.current.delete(room.id);
        void readBack(room, level, asked.current, rows);
      }, READ_BACK_MS);
      timers.current.set(room.id, t);
    }
  };
}

// Volume for any room, and for the selected group as a whole. The selected room goes
// through useSpeaker (it holds the slider steady against stale reads); every other room
// gets its own coalescing sender, so a drag does not flood it through the proxy.
//
// `syncVolume` is the household setting under which the leader passes a group change on
// to its followers itself; the group slider then only moves the leader, marked as a
// group change, and the followers are shown moving with it (useFollowerDraw). The leader
// is sent its level unclamped: at 0 or 100 it stays put, but the followers still take the
// whole step.
export function useRoomVolume(
  { lead, members, live, roomsState, rooms }: SelectedRoom,
  syncVolume: boolean,
  failed?: ReportFailure
): RoomVolume {
  const senders = useRef(new Map<string, (volume: number) => void>());
  // Every member's level and the group mean when the current drag began, and which
  // group that was: a drag never carries over to another group.
  const drag = useRef<{
    at: number;
    group: string;
    mean: number;
    base: Map<string, number>;
  } | null>(null);
  // Counts every volume change per room, so a reply that was asked for before a newer
  // change (the unmute level) can tell it is stale.
  const changes = useRef(new Map<string, number>());
  const touch = (id: string) => changes.current.set(id, (changes.current.get(id) ?? 0) + 1);
  const volumeStamp = (id: string) => changes.current.get(id) ?? 0;
  // A change from elsewhere (a remote, another phone) counts as well: `rooms` holds
  // what the feed and the polls last reported, the selected room's live level included.
  const heard = useRef(new Map<string, number>());
  // The level last asked of each other room, while it shows that level: the answer to it may
  // take its place (below).
  const asked = useRef(new Map<string, number>());
  const drawFollowers = useFollowerDraw(asked, roomsState);
  useEffect(() => {
    for (const { id, volume } of rooms) {
      const before = heard.current.get(id);
      if (before !== undefined && before !== volume) touch(id);
      heard.current.set(id, volume);
    }
  });
  const senderFor = (speaker: string, room: Room) => {
    const onFail = () => failed?.(room.name)();
    const send =
      senders.current.get(speaker) ??
      roomSender(speaker, room, { asked: asked.current, patch: roomsState.patch }, onFail);
    senders.current.set(speaker, send);
    return send;
  };

  const setRoomVolume = (room: Room, volume: number) => {
    touch(room.id);
    if (room.id === lead?.id) {
      live.changeVolume(volume);
      return;
    }
    asked.current.set(room.id, volume);
    roomsState.patch(room.id, { volume });
    senderFor(speakerArg(room), room)(volume);
  };

  // Shows a room at a level it reached without a volume write (a mute), sending nothing.
  const showRoomVolume = (room: Room, volume: number) => {
    touch(room.id);
    if (room.id === lead?.id) {
      live.showVolume(volume);
      return;
    }
    asked.current.delete(room.id);
    roomsState.patch(room.id, { volume });
  };

  // Moves every speaker of the group by the same step, so their balance stays. The step
  // is measured from the levels at the start of the drag, so a member clamped at an end
  // of the slider comes back to its own level on the way back.
  const setGroupVolume = (volume: number) => {
    if (!lead) return;
    const group = [lead, ...members];
    const now = Date.now();
    const key = group.map((r) => r.id).join(' ');
    if (drag.current?.group !== key || now - drag.current.at > DRAG_MS) {
      drag.current = {
        at: now,
        group: key,
        mean: group.reduce((sum, r) => sum + r.volume, 0) / group.length,
        base: new Map(group.map((r) => [r.id, r.volume])),
      };
    }
    const { mean, base } = drag.current;
    drag.current.at = now;
    const step = volume - mean;
    const from = (r: Room) => base.get(r.id) ?? r.volume;
    if (syncVolume) {
      for (const room of group) touch(room.id);
      live.changeVolume(Math.round(from(lead) + step), { group: true });
      drawFollowers(members.map((m) => [m, clampVolume(from(m) + step)] as const));
      return;
    }
    for (const room of group) setRoomVolume(room, clampVolume(from(room) + step));
  };

  return { setRoomVolume, showRoomVolume, setGroupVolume, volumeStamp };
}
