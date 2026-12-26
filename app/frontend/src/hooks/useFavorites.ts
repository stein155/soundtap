// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { useCallback, useEffect, useRef, useState } from 'react';
import { addFavorite, getFavorites, removeFavorite } from '../lib/api';
import { recentItems, type RecentItem } from '../lib/recent';
import type { FavoriteEntry } from '../lib/types';
import { usePageVisible } from './usePageVisible';

// After a failed read the list is read again, as useRecent does.
const RETRY_MS = 15000;

export interface Favorites {
  items: RecentItem[];
  // The speaker has not said yet what its favorite is: none is not known to be there.
  loading: boolean;
  add: (entry: FavoriteEntry) => Promise<void>;
  remove: (item: RecentItem) => Promise<void>;
}

// The selected speaker's favorites, kept with the speaker they belong to as useRecent does,
// and read again when the page is back on screen: one saved on another phone meanwhile.
export function useFavorites(speaker: string, failed: () => void): Favorites {
  // null until the first answer: an empty list is the speaker's answer, not a wait for one.
  const [read, setRead] = useState<{ speaker: string; items: RecentItem[] } | null>(null);
  // Only the newest read may land: an older one holds a list from before a later change,
  // or the list of the speaker selected before this one.
  const newest = useRef(0);
  const selected = useRef<string | null>(null);
  const load = useCallback(async () => {
    if (selected.current !== speaker) return false;
    newest.current += 1;
    const ticket = newest.current;
    const list = await getFavorites(speaker);
    if (selected.current !== speaker || ticket !== newest.current) return false;
    if (list) setRead({ speaker, items: recentItems(list) });
    return !list;
  }, [speaker]);
  // The selection's read: one pending retry per selection. A read that fails, whoever asked
  // for it, is read again after RETRY_MS, and a newer read takes the place of that wait.
  const refresh = useRef<(() => Promise<void>) | undefined>(undefined);
  const visible = usePageVisible();
  useEffect(() => {
    if (!visible) return undefined;
    selected.current = speaker;
    let live = true;
    let id: ReturnType<typeof setTimeout> | undefined;
    const run = async (): Promise<void> => {
      clearTimeout(id);
      await load().then((retry) => {
        if (live && retry)
          id = setTimeout(() => {
            void run();
          }, RETRY_MS);
      });
    };
    refresh.current = run;
    void run();
    return () => {
      live = false;
      selected.current = null;
      clearTimeout(id);
    };
  }, [load, speaker, visible]);
  // After a write, read this speaker's list again. refresh is the selection's read, and the
  // selection may have moved on to another speaker while the write was on the way.
  const reread = async () => {
    if (selected.current === speaker) await refresh.current?.();
  };
  const add = async (entry: FavoriteEntry) => {
    await addFavorite(entry, speaker).catch(failed);
    await reread();
  };
  const remove = async (item: RecentItem) => {
    const location = item.locations.at(0);
    if (location === undefined) return; // nothing on the speaker to point at
    await removeFavorite(item.source, location, speaker).catch(failed);
    await reread();
  };
  const known = read?.speaker === speaker;
  return { items: known ? read.items : [], loading: !known, add, remove };
}
