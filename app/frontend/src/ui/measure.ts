// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

// Where an element is in the window, for what opens next to it (a menu over its button).
// measure.native.ts is the app's.
export type Measured = HTMLElement;

export interface Box {
  x: number;
  y: number;
  width: number;
  height: number;
}

export function measure(el: Measured | null, then: (box: Box) => void): void {
  if (!el) return;
  const r = el.getBoundingClientRect();
  then({ x: r.left, y: r.top, width: r.width, height: r.height });
}
