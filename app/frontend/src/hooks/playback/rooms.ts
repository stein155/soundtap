// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { useRef } from 'react';
import {
  getPresets,
  pauseKey,
  playPreset,
  selectUserSource,
  setPaused,
  setPower,
  stopPlayback,
} from '../../lib/api';
import { phonePlayer } from '../../lib/playback';
import { firstStation } from '../../lib/station';
import { roomOn, sourceOf, stationOf, type Source } from '../../lib/rooms';
import { speakerArg, type Room } from '../useRooms';
import type { ReportFailure } from '../useErrorReporter';
import type { PlaybackContext } from './context';

// After an action, how long until the speaker's state is read back.
const REREAD_MS = 800;

const SOURCE_NAME: Record<Exclude<Source, 'wifi'>, string> = {
  bluetooth: 'BLUETOOTH',
  aux: 'AUX',
  tv: 'TV',
  hdmi: 'HDMI',
};

// Source picks go out one after another in tap order, so an earlier pick that is slow
// cannot land after a later one and leave the speaker on the older source.
// Wi-Fi joins the same line: its Stop must not overtake an input pick still
// on its way, or that pick lands last and wins.
export function useSourcePicks(
  { live, speaker, lead, leadFailed }: PlaybackContext,
  stop: () => Promise<void>
): (source: Source) => Promise<void> {
  const sourcePicks = useRef<Promise<unknown>>(Promise.resolve());
  const picksWaiting = useRef(0);
  return async (source: Source) => {
    if (!lead) return;
    // Leaving an input for the network sources means stopping the input.
    if (source === 'wifi' && sourceOf(lead.now) === 'wifi' && picksWaiting.current === 0) return;
    picksWaiting.current += 1;
    const pick = sourcePicks.current.then(async () =>
      source === 'wifi' ? stop() : selectUserSource(SOURCE_NAME[source], speaker).catch(leadFailed)
    );
    sourcePicks.current = pick;
    await pick;
    picksWaiting.current -= 1;
    if (source !== 'wifi') live.nudge();
  };
}

// Another room, asked directly. Going to standby shows at once; a refusal puts back what the
// room was doing and says so: the household stream keeps the poll quiet, so nothing else
// would undo it.
async function askRoom(
  {
    room,
    roomsState,
    roomFailed,
  }: {
    room: Room;
    roomsState: PlaybackContext['roomsState'];
    roomFailed: ReturnType<ReportFailure>;
  },
  toStandby: boolean,
  request: () => Promise<unknown>
): Promise<void> {
  if (toStandby) roomsState.patch(room.id, { now: { standby: true } });
  await request().catch((err: unknown) => {
    roomsState.patch(room.id, { now: room.now });
    roomFailed(err);
  });
}

// The transport button on another room's card: asked directly and re-read a moment later.
async function otherRoomTransport(
  room: Room,
  roomsState: PlaybackContext['roomsState'],
  failed: ReportFailure
): Promise<'empty' | undefined> {
  const target = speakerArg(room);
  const roomFailed = failed(room.name);
  const station = stationOf(room.now);
  if (station?.spotify === true) {
    await setPaused(!station.paused, target).catch(roomFailed);
  } else if (phonePlayer(room.now)) {
    await pauseKey(room.now?.playStatus !== 'PAUSE_STATE', target).catch(roomFailed);
  } else if (roomOn(room)) {
    await askRoom({ room, roomsState, roomFailed }, true, async () => stopPlayback(target));
  } else {
    const presets = await getPresets(target);
    const first = presets ? firstStation(presets) : -1;
    if (!presets || first < 0) return 'empty';
    await playPreset(first + 1, true, presets[first], target).catch(roomFailed);
  }
  setTimeout(roomsState.loadState, REREAD_MS);
  return undefined;
}

// The transport button on any room card: pause or resume Spotify or a phone's player on
// Bluetooth, stop what plays, or start the first preset. 'empty' when the room has no
// preset to start, so the page can offer a station instead of the tap doing nothing.
export function roomTransporter(
  { live, lead, roomsState, failed, begin, settle }: PlaybackContext,
  own: { transport: () => Promise<void>; playSlot: (slot: number) => Promise<void> }
): (room: Room) => Promise<'empty' | undefined> {
  return async (room: Room): Promise<'empty' | undefined> => {
    if (room.id === lead?.id) {
      if (roomOn(room)) {
        await own.transport();
        return undefined;
      }
      const first = firstStation(live.presets);
      if (first < 0) return 'empty';
      await own.playSlot(first + 1);
      return undefined;
    }
    // A repeat tap on a room card is ignored until this one has settled.
    const key = `transport:${room.id}`;
    if (!begin(key)) return undefined;
    try {
      return await otherRoomTransport(room, roomsState, failed);
    } finally {
      settle(key);
    }
  };
}

// Any room's power, from its row in the speakers sheet. The selected room goes through its
// own optimistic state; another is asked directly, shown in standby at once when it goes
// off, and re-read a moment later.
export function roomPowerer(
  { lead, roomsState, failed, begin, settle }: PlaybackContext,
  own: { power: (on: boolean) => Promise<void> }
): (room: Room, on: boolean) => Promise<void> {
  return async (room: Room, on: boolean): Promise<void> => {
    if (room.id === lead?.id) {
      await own.power(on);
      return;
    }
    const key = `power:${room.id}`;
    if (!begin(key)) return;
    try {
      await askRoom({ room, roomsState, roomFailed: failed(room.name) }, !on, async () =>
        setPower(on, speakerArg(room))
      );
      setTimeout(roomsState.loadState, REREAD_MS);
    } finally {
      settle(key);
    }
  };
}
