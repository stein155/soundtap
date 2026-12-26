// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { useCallback, useEffect } from 'react';
import { subscribeHousehold, type HouseholdState } from '../../lib/events';
import {
  forgetStream,
  noteAlarm,
  type Household,
  type HouseholdRef,
  type RoomSetters,
} from './household';
import type { RoomLoaders as Loaders } from './loaders';

// Room state, groups and the device list are polled only while the household stream is
// down, or for a speaker too old to report them over it.
const DEVICES_MS = 10000;
const STATE_MS = 4000;
const GROUPS_MS = 8000;

// A timer's read, one at a time: a tick while the last read is still out is skipped. A read
// slower than its interval (a speaker that answers late) would otherwise be overtaken by the
// next every time and its answer dropped as stale, so none would ever land.
function oneAtATime(read: () => Promise<void>): () => void {
  let out = false;
  return () => {
    if (out) return;
    out = true;
    void read().finally(() => {
      out = false;
    });
  };
}

// Everything at once: the device list first, then what each room plays and the groups.
export function useRefresh(
  householdRef: HouseholdRef,
  { loadDevices, loadState, loadGroups }: Loaders
): () => Promise<void> {
  return useCallback(async () => {
    householdRef.current.wanted = null; // a refused change is read back as it really is
    await loadDevices();
    await Promise.all([loadState(), loadGroups()]);
  }, [householdRef, loadDevices, loadState, loadGroups]);
}

// Hidden: no polling at all. Back on screen: everything at once, then the timers.
export function usePolling(
  householdRef: HouseholdRef,
  visible: boolean,
  refresh: () => Promise<void>,
  { loadDevices, loadState, loadGroups }: Loaders
): void {
  useEffect(() => {
    if (!visible) return undefined;
    void refresh();
    const devices = oneAtATime(loadDevices);
    const a = setInterval(() => {
      const { live, devicesRev, devicesWant } = householdRef.current;
      if (!live || devicesRev === undefined || devicesRev !== devicesWant) devices();
    }, DEVICES_MS);
    const b = setInterval(oneAtATime(loadState), STATE_MS);
    const c = setInterval(oneAtATime(loadGroups), GROUPS_MS);
    const pending = householdRef.current.timers;
    return () => {
      clearInterval(a);
      clearInterval(b);
      clearInterval(c);
      for (const t of pending) clearTimeout(t);
      pending.clear();
    };
  }, [householdRef, visible, refresh, loadDevices, loadState, loadGroups]);
}

// Records what a push of speaker `id` says about groups, and whether they need working out
// again. Also of the room the page follows live: its alarm takes its parked followers out.
function pushedGroup(
  household: Household,
  who: { id?: string | undefined; self: boolean },
  id: string | undefined,
  s: HouseholdState
): boolean {
  const rang = id !== undefined && noteAlarm(household, id, s.now);
  if (who.id === undefined && !who.self) return rang;
  const key = who.id ?? '';
  // From nothing known to following none is no news.
  const leader = s.leader ?? '';
  const moved = (household.pushedLeaders[key] ?? '') !== leader;
  household.pushedLeaders[key] = leader;
  if (s.followers) household.pushedFollowers[key] = s.followers;
  return rang || s.followers !== undefined || moved;
}

// The household stream. Open only while the page is on screen; closing it hands state back
// to the poll, which reconciles everything when the page returns.
export function useHouseholdStream(
  householdRef: HouseholdRef,
  visible: boolean,
  { loadDevices, loadGroups }: Loaders,
  setState: RoomSetters['setState']
): void {
  useEffect(() => {
    if (!visible) return undefined;
    // One record for the whole run; only its fields change.
    const household = householdRef.current;
    const close = subscribeHousehold({
      onOpen: () => {
        household.live = true;
      },
      onError: () => forgetStream(household),
      onState: (who, s) => {
        if (who.self && s.devices !== undefined && s.devices !== household.devicesWant) {
          household.devicesWant = s.devices;
          void loadDevices().then(async () => loadGroups('push'));
        }
        const id = who.id ?? (who.self ? household.devices.find((d) => d.self)?.id : undefined);
        if (pushedGroup(household, who, id, s)) void loadGroups('push');
        if (!id || id === household.skip) return;
        household.pushed.add(id);
        // A poll in flight for this room predates this push.
        household.stateSeq[id] = (household.stateSeq[id] ?? 0) + 1;
        setState((prev) => ({
          ...prev,
          [id]: {
            now: s.now ?? prev[id]?.now ?? null,
            volume: s.volume ?? prev[id]?.volume ?? 0,
          },
        }));
      },
    });
    return () => {
      close();
      forgetStream(household);
    };
  }, [householdRef, visible, loadDevices, loadGroups, setState]);
}
