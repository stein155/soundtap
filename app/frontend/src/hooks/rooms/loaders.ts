// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { useCallback } from 'react';
import { getDevices, getMultiroom, getNowPlaying, getSettings, getVolume } from '../../lib/api';
import { byName } from '../../lib/rooms';
import type { SpeakerDevice } from '../../lib/types';
import {
  UNLISTED,
  noteAlarm,
  speakerArg,
  type HouseholdRef,
  type Leaders,
  type RoomSetters,
  type RoomStates,
} from './household';

// Where a groups read comes from. While the stream is open a speaker it reported on is not
// asked. `ask` reads every snapserver anyway, to confirm a change made here before the push
// about it arrives; `push` recomputes from what the stream said and asks nobody; a speaker
// it said nothing about keeps its last group until the next poll.
export type GroupsFrom = 'poll' | 'ask' | 'push';

// Whether two follower -> leader maps agree on the speakers that are online.
function sameGroups(a: Leaders, b: Leaders, known: Set<string>) {
  return [...known].every((id) => (a[id] ?? null) === (b[id] ?? null));
}

// The speaker that served the page when it has no discovery registry (an older
// soundtapd): it still has to show up as one room, named as its settings say.
async function selfWithoutRegistry(): Promise<SpeakerDevice> {
  const settings = await getSettings('');
  return {
    id: UNLISTED,
    name: settings?.name || '',
    ip: '',
    model: settings?.model || '',
    online: true,
    self: true,
  };
}

// Every speaker in the household by name, so a card never jumps when discovery answers in a
// different order or another speaker serves the page.
// `known` is the last list: a registry read that fails (a timeout) keeps it, so the other
// rooms do not vanish for a poll. So does a list without the speaker that answered it,
// which could not read its own state, once this page has read one (`read`): taken for one
// without a registry, it became a room without an id, reached and named through whichever
// speaker answers soundtap.local next. Before that, the speaker is taken for an older one
// without a registry.
async function discoverSpeakers(
  known: SpeakerDevice[],
  read: boolean
): Promise<SpeakerDevice[] | null> {
  const list = await getDevices().catch(() => null);
  if (list?.some((d) => d.self) === true) return list.sort(byName);
  if (list ? read : known.length > 0) return null;
  return [await selfWithoutRegistry(), ...(list ?? [])].sort(byName);
}

// What the stream said about each speaker, keyed by id ('' for the one that serves the page,
// from one too old to say its own id): who follows it, and whom it follows.
export interface Pushed {
  followers: Record<string, string[]>;
  leaders: Record<string, string>;
}

// What the stream said about `d`, if anything.
function pushedFor<T>(said: Record<string, T> | undefined, d: SpeakerDevice): T | undefined {
  return said?.[d.id] ?? (d.self ? said?.[''] : undefined);
}

// One speaker's word: who follows it (undefined when the read failed), and the id of the
// speaker it follows itself.
async function readSpeaker(
  d: SpeakerDevice,
  list: SpeakerDevice[],
  from: GroupsFrom,
  pushed: Pushed | null
) {
  const said = pushedFor(pushed?.followers, d);
  const host = pushedFor(pushed?.leaders, d);
  const rows = said || from === 'push' ? undefined : await getMultiroom(speakerArg(d));
  const leader =
    host === undefined
      ? rows?.find((r) => r.current)?.leaderDeviceId
      : list.find((l) => host !== '' && l.ip === host)?.id;
  const followers = said ?? rows?.filter((r) => r.connected).map((r) => r.deviceId);
  return { followers, leader };
}

// Who follows whom among `list`, from each leader's snapserver and each speaker's own word
// on whom it follows, or, where given, from what the stream said (`pushed`). A follower kept
// in its group's standby is not connected to its leader's snapserver: only its own word keeps
// it in the group, and not while that leader plays its alarm (`alarms`), which wakes its own
// room only. `unread` are the speakers whose read failed.
async function readGroups(
  list: SpeakerDevice[],
  from: GroupsFrom,
  pushed: Pushed | null,
  alarms: ReadonlySet<string>
) {
  const known = new Set(list.map((d) => d.id));
  const next: Leaders = {};
  const own: Leaders = {};
  const unread = new Set<string>();
  await Promise.all(
    list.map(async (d) => {
      const { followers, leader } = await readSpeaker(d, list, from, pushed);
      if (leader && leader !== d.id && known.has(leader)) own[d.id] = leader;
      // The read failed. That says nothing about who follows this speaker, so what was
      // last confirmed for it stays.
      if (!followers) {
        unread.add(d.id);
        return;
      }
      for (const f of followers) if (f && f !== d.id && known.has(f)) next[f] = d.id;
    })
  );
  // A leader's snapserver says who plays along now; a follower's own word only fills in.
  for (const [f, l] of Object.entries(own)) if (!(f in next) && !alarms.has(l)) next[f] = l;
  // A speaker that follows cannot also lead; if two answers disagree (a follower that
  // just moved), the one that is itself followed keeps its own stream.
  // Decided in key order: a leader dropped earlier no longer counts as followed.
  const dropped = new Set<string>();
  for (const [id, leader] of Object.entries(next))
    if (next[leader] && !dropped.has(leader)) dropped.add(id);
  const groups: Leaders = Object.fromEntries(
    Object.entries(next).filter(([id]) => !dropped.has(id))
  );
  return { next: groups, unread, known };
}

// The read groups, with what was last confirmed for a speaker whose read failed.
function withUnread(prev: Leaders, read: Awaited<ReturnType<typeof readGroups>>): Leaders {
  const out = { ...read.next };
  // A follower whose own word was not read either may be one kept in its group's standby.
  for (const [f, l] of Object.entries(prev))
    if ((read.unread.has(l) || read.unread.has(f)) && read.known.has(f) && !(f in out)) out[f] = l;
  return out;
}

export interface RoomLoaders {
  loadDevices: () => Promise<void>;
  loadState: () => Promise<void>;
  loadGroups: (from?: GroupsFrom) => Promise<void>;
}

// The three reads behind the rooms: the device list, each room's state, and the groups.
export function useRoomLoaders(householdRef: HouseholdRef, set: RoomSetters): RoomLoaders {
  const { setDevices, setLoaded, setState, setLeaders } = set;

  const loadDevices = useCallback(async () => {
    householdRef.current.devicesSeq += 1;
    const seq = householdRef.current.devicesSeq;
    const want = householdRef.current.devicesWant;
    const { devices, devicesRead } = householdRef.current;
    const list = await discoverSpeakers(devices, devicesRead);
    // A failed read keeps the last list and the revision unconfirmed, so the poll retries.
    if (!list) return;
    if (seq !== householdRef.current.devicesSeq) return; // a newer read is on its way
    // Now, not after the render: refresh() polls state right after this resolves,
    // and with the old list the first poll asked nobody.
    householdRef.current.devices = list;
    householdRef.current.devicesRead = true;
    householdRef.current.devicesRev = want;
    setDevices(list);
    setLoaded(true);
  }, [householdRef, setDevices, setLoaded]);

  const loadGroups = useCallback(
    async (from: GroupsFrom = 'poll') => {
      householdRef.current.groupsSeq += 1;
      const seq = householdRef.current.groupsSeq;
      // A lone speaker can lead nobody: skip the round trip.
      const online = householdRef.current.devices.filter((d) => d.online);
      const list = online.length < 2 ? [] : online;
      const { live, pushedFollowers, pushedLeaders } = householdRef.current;
      const pushed =
        live && from !== 'ask' ? { followers: pushedFollowers, leaders: pushedLeaders } : null;
      const read = await readGroups(list, from, pushed, householdRef.current.alarms);
      if (seq !== householdRef.current.groupsSeq) return;
      setLeaders((prev) => {
        const out = withUnread(prev, read);
        const want = householdRef.current.wanted;
        if (!want) return out;
        if (Date.now() >= want.until) {
          householdRef.current.wanted = null;
          return out;
        }
        return sameGroups(out, want.leaders, read.known) ? out : want.leaders;
      });
    },
    [householdRef, setLeaders]
  );

  // Each online speaker's now-playing and volume, landing per speaker as it answers.
  const loadState = useCallback(async () => {
    const { live, pushed, skip, stateSeq } = householdRef.current;
    const list = householdRef.current.devices.filter(
      (d) => d.online && d.id !== skip && !(live && pushed.has(d.id))
    );
    await Promise.all(
      list.map(async (d) => {
        const { id } = d;
        const seq = (stateSeq[id] ?? 0) + 1;
        stateSeq[id] = seq;
        const speaker = speakerArg(d);
        const [now, volume] = await Promise.all([getNowPlaying(speaker), getVolume(speaker)]);
        if (seq !== stateSeq[id]) return;
        // A leader's alarm takes its parked followers out of the group, and its end back in.
        if (noteAlarm(householdRef.current, id, now)) void loadGroups();
        // A reading that failed keeps the last known one rather than showing 0 or idle.
        setState((prev: RoomStates) => ({
          ...prev,
          [id]: { now: now ?? prev[id]?.now ?? null, volume: volume ?? prev[id]?.volume ?? 0 },
        }));
      })
    );
  }, [householdRef, setState, loadGroups]);

  return { loadDevices, loadState, loadGroups };
}
