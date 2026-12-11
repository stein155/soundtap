// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

// A menu's keys on the web: the arrows, Home and End move between its items, Tab leaves
// it. The app's menus take a screen reader's swipes instead (menuKeys.native.ts).
import type { KeyboardEvent } from 'react';

const ITEMS = '[role="menuitemradio"], [role="menuitem"]';

const items = (menu: HTMLElement): HTMLElement[] =>
  Array.from(menu.querySelectorAll<HTMLElement>(ITEMS));

export function menuKeyProps(onLeave: () => void): {
  onKeyDown: (e: KeyboardEvent<HTMLElement>) => void;
} {
  return {
    onKeyDown: (e) => {
      if (e.key === 'Tab') {
        onLeave();
        return;
      }
      const all = items(e.currentTarget);
      const at = all.findIndex((el) => el === document.activeElement);
      const next = {
        ArrowDown: (at + 1) % all.length,
        ArrowUp: (at - 1 + all.length) % all.length,
        Home: 0,
        End: all.length - 1,
      }[e.key];
      if (next === undefined) return;
      e.preventDefault();
      all[next]?.focus();
    },
  };
}

// Puts the focus on the menu's checked item, or its first.
export function focusChecked(menu: HTMLElement | null): void {
  if (!menu) return;
  const checked = menu.querySelector<HTMLElement>('[aria-checked="true"]');
  (checked ?? items(menu).at(0))?.focus();
}

// Puts the focus back on the button in el (the menu's trigger).
export function focusButton(el: HTMLElement | null): void {
  el?.querySelector<HTMLElement>('[role="button"], button')?.focus();
}
