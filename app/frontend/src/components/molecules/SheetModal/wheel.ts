// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import type { HostProps } from './hostProps';
import { scrolled } from './scrolled';

// A swipe with two fingers on a trackpad, on the web and in the desktop app: the browser
// reports it as a wheel, not as touches, so it never reaches the layer's responder.

// A swipe has no end of its own: it is over once the wheel has been still this long (ms).
// The glide after the fingers let go counts as the same swipe.
const STILL = 150;
// How far (px) a swipe goes before it is the layer's or the list's for good.
const LOCK = 8;

interface Swipe {
  at: number;
  // The layer it began on.
  readonly layer: HTMLElement;
  // Still open whose it is; pulling the layer; or nothing to do with the layer (any more).
  state: 'open' | 'pull' | 'over';
  // How far the fingers have gone, as a touch's dx and dy.
  dx: number;
  dy: number;
}

// One for the page: the glide of a swipe that closed a layer goes on over the one under it,
// and must not close that too.
let swipe: Swipe | null = null;

// A mouse's wheel turns in steps of 120, which the browser makes into other distances; a
// trackpad's are the distance times three. A turn of the wheel at the top of a list is no
// swipe.
function byMouse(e: WheelEvent): boolean {
  if (e.deltaMode !== WheelEvent.DOM_DELTA_PIXEL) return true;
  const steps = 'wheelDeltaY' in e && typeof e.wheelDeltaY === 'number' ? e.wheelDeltaY : 0;
  return steps !== 0 && steps % 120 === 0 && Math.abs(steps) !== Math.abs(e.deltaY) * 3;
}

// Whose the swipe is, after this much of it. As a touch, it is the layer's only when it
// began with the list at its top.
function claim(s: Swipe, motion: HostProps['motion']): Swipe['state'] {
  if (Math.hypot(s.dx, s.dy) < LOCK) return 'open';
  return motion.pulling(s.dx, s.dy) ? 'pull' : 'over';
}

// Lets a trackpad pull the layer away; returns how to stop.
export function trackpad(layer: HTMLElement, motion: HostProps['motion']): () => void {
  let still: ReturnType<typeof setTimeout> | undefined;
  const wheel = (e: WheelEvent) => {
    const now = e.timeStamp;
    if (!swipe || now - swipe.at > STILL) {
      // Ctrl with a wheel is a pinch.
      const no = e.ctrlKey || byMouse(e);
      swipe = { at: now, layer, state: no ? 'over' : 'open', dx: 0, dy: 0 };
      motion.report(!scrolled(e.target, layer));
    }
    const s = swipe;
    s.at = now;
    if (s.layer !== layer || s.state === 'over') return;
    // The page follows the fingers: what scrolls it up is a pull down.
    s.dx -= e.deltaX;
    s.dy -= e.deltaY;
    if (s.state === 'open') s.state = claim(s, motion);
    if (s.state !== 'pull') return;
    // Nor does the list bounce, or the browser go back a page.
    e.preventDefault();
    clearTimeout(still);
    if (motion.tow(s.dx, s.dy)) {
      s.state = 'over';
      return;
    }
    still = setTimeout(motion.settle, STILL);
  };
  layer.addEventListener('wheel', wheel, { passive: false });
  return () => {
    clearTimeout(still);
    layer.removeEventListener('wheel', wheel);
  };
}
