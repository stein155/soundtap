// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { useCallback, useLayoutEffect, useRef } from 'react';

const RESTORE_FOR_MS = 3000;

// What the memory needs of a scroller: React Native's ScrollView.
export interface Scroller {
  scrollTo: (to: { y: number; animated: boolean }) => void;
}

// The scroll position of a scroller per `key`. On a change of key the new key's saved
// position comes back, or the top for one never seen. A level that is still loading has
// no height to scroll to yet, so the restore waits (briefly) for its rows to come in.
export function useScrollMemory(key: string | undefined): {
  ref: (scroller: Scroller | null) => void;
  onScroll: (e: { nativeEvent: { contentOffset: { y: number } } }) => void;
  onContentSizeChange: (width: number, height: number) => void;
} {
  const scroller = useRef<Scroller | null>(null);
  const saved = useRef(new Map<string, number>());
  const current = useRef(key);
  const at = useRef(0);
  // The position still to reach, and until when: rows that come in later make room for it.
  const pending = useRef<{ y: number; until: number } | null>(null);
  const ref = useCallback((s: Scroller | null) => {
    scroller.current = s;
  }, []);
  const onScroll = useCallback((e: { nativeEvent: { contentOffset: { y: number } } }) => {
    const { y } = e.nativeEvent.contentOffset;
    at.current = y;
    if (pending.current && y >= pending.current.y) pending.current = null;
    if (current.current !== undefined) saved.current.set(current.current, y);
  }, []);
  const onContentSizeChange = useCallback(() => {
    const wait = pending.current;
    if (!wait) return;
    if (Date.now() > wait.until) pending.current = null;
    else scroller.current?.scrollTo({ y: wait.y, animated: false });
  }, []);
  useLayoutEffect(() => {
    if (key === current.current) return;
    current.current = key;
    const y = key === undefined ? 0 : (saved.current.get(key) ?? 0);
    pending.current = y > 0 ? { y, until: Date.now() + RESTORE_FOR_MS } : null;
    scroller.current?.scrollTo({ y, animated: false });
  }, [key]);
  return { ref, onScroll, onContentSizeChange };
}
