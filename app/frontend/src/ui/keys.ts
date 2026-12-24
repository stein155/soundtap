// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

// Key handling on an element, which only the web has: keys.native.ts gives nothing.
import type { KeyboardEvent } from 'react';

const STEPS: Partial<Record<string, number>> = { ArrowUp: 1, ArrowDown: -1 };

// Up and down on a number: the arrow keys here, a screen reader's own
// swipes in the app.
export function stepProps(step: (by: number) => void): {
  role: 'spinbutton';
  onKeyDown?: (e: KeyboardEvent<HTMLElement>) => void;
} {
  return {
    role: 'spinbutton',
    onKeyDown: (e) => {
      const by = STEPS[e.key];
      if (by === undefined) return;
      e.preventDefault();
      step(by);
    },
  };
}

export function keyProps(onKeyDown: ((e: KeyboardEvent<HTMLElement>) => void) | undefined): {
  onKeyDown?: (e: KeyboardEvent<HTMLElement>) => void;
} {
  return onKeyDown === undefined ? {} : { onKeyDown };
}
