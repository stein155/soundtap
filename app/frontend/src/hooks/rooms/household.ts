// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { useEffect, useRef, type Dispatch, type RefObject, type SetStateAction } from 'react';
import type { NowPlaying, SpeakerDevice } from '../../lib/types';

// The room of a speaker that has no list of devices to name itself from (rooms/loaders.ts).
export const UNLISTED = 'self';

// The API argument that addresses a room: its speaker's id, also for the one that serves the
// page. Which speaker answers to soundtap.local can change while the page is open, and an
// address without an id would then reach another one.
export const speakerArg = (room: { id: string }): string => (room.id === UNLISTED ? '' : room.id);

export type RoomStates = Partial<Record<string, { now: NowPlaying | null; volume: number }>>;
// follower id -> leader id
export type Leaders = Record<string, string>;

// What the pollers and the household stream share. They run on timers and callbacks, so
// they read it through one ref rather than from a render.
export interface Household {
  // The latest device list, and the room the page already follows live.
  devices: SpeakerDevice[];
  skip: string | null;
  // Polls overlap (a slow speaker takes up to the request deadline, longer than a poll):
  // only the newest one may land, or a late old answer overwrites a fresh one. Counted per
  // speaker, so a push or a read about one room does not drop the answer about another.
  // Changed in place, never replaced: a poll in flight holds this record.
  stateSeq: Record<string, number>;
  groupsSeq: number;
  devicesSeq: number;
  // The grouping this page just asked for, shown until the hold runs out. A read in between
  // can still have the old group, even after one that had the new one: a push from before
  // the change arrives late, and would drop the room again.
  wanted: { leaders: Leaders; until: number } | null;
  timers: Set<ReturnType<typeof setTimeout>>;
  // While the household stream is open it carries every room's state and the poll stays
  // quiet; it takes over again whenever the stream drops.
  live: boolean;
  // The rooms it has reported on since it opened: a peer whose own event feed fails is
  // never in here, and keeps being polled.
  pushed: Set<string>;
  // What the stream last said: who follows each speaker (keyed by id; '' is the one that
  // serves the page, from one too old to say its own id) and the revision of its device list.
  pushedFollowers: Record<string, string[]>;
  // And the address of the speaker each one follows, keyed the same way; '' for none.
  pushedLeaders: Record<string, string>;
  // The speakers, by id, that last said they play what their ringing alarm started. An alarm
  // wakes its own room only: a follower parked in its group's standby stays out of it.
  alarms: Set<string>;
  // `devicesWant` is the newest revision announced, `devicesRev` the one a read confirmed.
  devicesRev: string | undefined;
  devicesWant: string | undefined;
  // Whether `devices` is a list this page read, not the rooms kept from its last visit.
  devicesRead: boolean;
}

export type HouseholdRef = RefObject<Household>;

export interface RoomSetters {
  setDevices: Dispatch<SetStateAction<SpeakerDevice[]>>;
  setLoaded: Dispatch<SetStateAction<boolean>>;
  setState: Dispatch<SetStateAction<RoomStates>>;
  setLeaders: Dispatch<SetStateAction<Leaders>>;
}

// The shared record, kept up to date with the device list and the skipped room.
export function useHousehold(devices: SpeakerDevice[], skip: string | null): HouseholdRef {
  const householdRef = useRef<Household>({
    devices,
    skip,
    stateSeq: {},
    groupsSeq: 0,
    devicesSeq: 0,
    wanted: null,
    timers: new Set(),
    live: false,
    pushed: new Set(),
    pushedFollowers: {},
    pushedLeaders: {},
    alarms: new Set(),
    devicesRev: undefined,
    devicesWant: undefined,
    devicesRead: false,
  });
  useEffect(() => {
    householdRef.current.devices = devices;
    householdRef.current.skip = skip;
  }, [devices, skip]);
  return householdRef;
}

// The stream is gone: what it said no longer counts.
export function forgetStream(household: Household): void {
  household.live = false;
  household.pushed.clear();
  household.pushedFollowers = {};
  household.pushedLeaders = {};
  // The selected room's alarm is only ever pushed: kept, it would outlast the alarm's end.
  household.alarms.clear();
  household.devicesRev = undefined;
  household.devicesWant = undefined;
}

// Records whether speaker id plays what its alarm started, from what it plays now; true when
// that changed, so the groups are worked out again. A read that failed says nothing.
export function noteAlarm(
  household: Household,
  id: string,
  now: NowPlaying | null | undefined
): boolean {
  if (!now) return false;
  const ringing = now.alarm === true;
  if (household.alarms.has(id) === ringing) return false;
  if (ringing) household.alarms.add(id);
  else household.alarms.delete(id);
  return true;
}
