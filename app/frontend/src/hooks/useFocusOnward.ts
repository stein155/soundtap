// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { useLayoutEffect, type RefObject } from 'react';

const TABBABLE = [
  'a[href]',
  'button:not([disabled])',
  'input:not([disabled]):not([type="hidden"])',
  'select:not([disabled])',
  'textarea:not([disabled])',
  '[tabindex]:not([tabindex="-1"])',
].join(',');

// A card that goes away with focus in it (its OK pressed) hands focus on to the control after
// it, or the one before it at the page's end: else focus falls back to the page's start.
// useFocusOnward.native.ts is the app's, where the screen reader finds its own way.
export function useFocusOnward(card: RefObject<unknown>): void {
  useLayoutEffect(() => {
    const el = card.current;
    if (!(el instanceof HTMLElement)) return undefined;
    // The cleanup runs before the card leaves the page, while its focus is still in it.
    return () => {
      if (!el.contains(document.activeElement)) return;
      const all = [...document.querySelectorAll<HTMLElement>(TABBABLE)].filter(
        (other) => !el.contains(other) && !other.closest('[inert], [aria-hidden="true"]')
      );
      // Outside the card, so following it is all its position says.
      const after = (other: HTMLElement) =>
        el.compareDocumentPosition(other) === Node.DOCUMENT_POSITION_FOLLOWING;
      const next = all.find(after) ?? all.filter((other) => !after(other)).at(-1);
      // Once the card is gone, and only if focus fell to nothing and the control is still on
      // the page: a card that went with its whole page (the speaker went offline) moves nothing.
      queueMicrotask(() => {
        const now = document.activeElement;
        if (next?.isConnected === true && (now === null || now === document.body)) next.focus();
      });
    };
  }, [card]);
}
