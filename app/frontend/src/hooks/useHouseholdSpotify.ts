// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2027 SoundTap contributors

import { useEffect, useEffectEvent, useState } from 'react';
import { getSpotifySetup, setSpotifyKey } from '../lib/api';
import type { SpotifySetup } from '../lib/types';
import { usePageVisible } from './usePageVisible';
import { speakerArg, type Room } from './useRooms';

// How often the speakers' setups are read while the page shows: often enough that a speaker
// chosen in the Spotify app turns linked while the owner looks.
const POLL_MS = 2000;

// What a speaker's setup says to the pages: its state, 'old' for a SoundTap without the
// setup, or null for no answer.
export type Answer = SpotifySetup | 'old' | null;
export type Setups = Partial<Record<string, Answer>>;

export interface HouseholdSpotify {
  // Every speaker the household lists, online or not, in its order.
  rooms: Room[];
  // Each online speaker's setup once it has answered; 'old' or null when it could not.
  setups: Setups;
  // Whether every online speaker has answered at least once.
  loaded: boolean;
  // Hands the key to each of targets at once, and returns the ones that did not take it.
  install: (key: string, targets: Room[]) => Promise<Room[]>;
}

// Whether a speaker has a key: it is set up, whatever its player is doing now.
export const hasKey = (setup: Answer | undefined): boolean =>
  typeof setup === 'object' && setup !== null && setup.state !== 'noKey';

// The setup itself, when the speaker gave one.
export const setupOf = (answer: Answer | undefined): SpotifySetup | null =>
  typeof answer === 'object' ? answer : null;

// Spotify's own player on every speaker of the household. Each speaker keeps its own key
// and downloads its own player; the owner pastes the key once and it goes to all of them.
export function useHouseholdSpotify(rooms: Room[]): HouseholdSpotify {
  const online = rooms.filter((r) => r.online);
  const key = online.map((r) => r.id).join(',');
  const [setups, setSetups] = useState<Setups>({});
  const visible = usePageVisible();

  const read = useEffectEvent(async () =>
    Promise.all(online.map(async (r) => [r.id, await getSpotifySetup(speakerArg(r))] as const))
  );
  // The poll restarts when the online set changes (`key`), not on every new rooms array.
  useEffect(() => {
    if (!visible) return undefined;
    let live = true;
    const poll = async () => {
      const answers = await read();
      if (live) setSetups(Object.fromEntries(answers));
    };
    void poll();
    const id = setInterval(() => {
      void poll();
    }, POLL_MS);
    return () => {
      live = false;
      clearInterval(id);
    };
  }, [key, visible]);

  const install = async (apiKey: string, targets: Room[]): Promise<Room[]> => {
    const results = await Promise.all(
      targets.map(async (r) =>
        setSpotifyKey(apiKey.trim(), speakerArg(r)).then(
          (setup) => {
            setSetups((now) => ({ ...now, [r.id]: setup }));
            return null;
          },
          () => r
        )
      )
    );
    return results.filter((r): r is Room => r !== null);
  };

  return { rooms, setups, loaded: online.every((r) => r.id in setups), install };
}
