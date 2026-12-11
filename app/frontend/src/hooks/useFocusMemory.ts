// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { useEffect, useRef, useEffectEvent, type RefObject } from 'react';

// What a React Native scroller is in the browser: its scrolling element.
const nodeOf = (v: unknown): HTMLElement | null => {
  if (v instanceof HTMLElement) return v;
  if (typeof v !== 'object' || v === null || !('getScrollableNode' in v)) return null;
  const get: unknown = v.getScrollableNode;
  const node: unknown = typeof get === 'function' ? get.call(v) : null;
  return node instanceof HTMLElement ? node : null;
};

// Moving to another level of a page removes the row that had the focus, which drops it to
// the body: a keyboard or screen reader then starts over at the top of the app. A page
// takes the focus as it opens; going deeper lands on the page; going back lands on the row
// that opened that level. useFocusMemory.native.ts is the app's: a screen reader there
// moves on its own.
export function useFocusMemory(
  open: boolean,
  key: string | undefined,
  page: RefObject<unknown>,
  body: RefObject<unknown>
): void {
  const rows = useRef(new Map<string | undefined, string>());
  useEffect(() => {
    nodeOf(page.current)?.focus({ preventScroll: true });
  }, [page]);
  const restore = useEffectEvent(() => {
    const active = document.activeElement;
    const own = nodeOf(page.current);
    if (!open || (active !== document.body && active !== own)) return;
    const name = rows.current.get(key);
    const candidates =
      nodeOf(body.current)?.querySelectorAll<HTMLElement>('button, a, [tabindex]') ?? [];
    const row = name ? [...candidates].find((el) => el.textContent === name) : undefined;
    (row ?? own)?.focus({ preventScroll: true });
  });
  useEffect(() => restore(), [key]);
  // The row last focused in the body, by its text, for each level.
  useEffect(() => {
    const el = nodeOf(body.current);
    if (!el) return undefined;
    const remember = (e: FocusEvent): void => {
      const text = e.target instanceof HTMLElement ? e.target.textContent : '';
      if (text) rows.current.set(key, text);
    };
    el.addEventListener('focusin', remember);
    return () => el.removeEventListener('focusin', remember);
  }, [body, key]);
}
