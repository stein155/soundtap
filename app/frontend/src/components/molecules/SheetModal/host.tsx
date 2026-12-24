// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { useEffect, useLayoutEffect, useRef, type ReactElement } from 'react';
import { createPortal } from 'react-dom';
import type { HostProps } from './hostProps';
import { hideOutside, keepTab } from './layer';
import { scrolled } from './scrolled';
import { trackpad } from './wheel';

// The web page's layer: an element of its own over the page (host.native.tsx is the app's
// window). While it is there the rest of the page is hidden from screen readers, Tab stays
// inside its dialog, and the focus moves in; it comes back to where it was once the layer
// has gone. Escape and the browser's back are useEscape's.
//
// A finger on it: the layer learns whether the list under the finger has scrolled from its
// top (the web reads scrollTop itself), and a pull toward closing is kept from that list, as
// Safari would scroll it along with the layer. Two fingers on a trackpad do the same (wheel.ts).
export function LayerHost({ visible, onShown, children, motion }: HostProps): ReactElement | null {
  const ref = useRef<HTMLDivElement>(null);
  useLayoutEffect(() => {
    const el = ref.current;
    if (!visible || !el) return undefined;
    const unhide = hideOutside(el);
    const before = document.activeElement;
    const dialog = el.querySelector<HTMLElement>('[role="dialog"]');
    if (dialog && !dialog.contains(document.activeElement)) dialog.focus({ preventScroll: true });
    const key = (e: KeyboardEvent) => {
      if (dialog) keepTab(dialog, e);
    };
    // A button that went away with the focus on it left it on the page: Tab goes on in here.
    const lost = (e: KeyboardEvent) => {
      if (dialog && document.activeElement === document.body && motion.onTop()) keepTab(dialog, e);
    };
    let from: { x: number; y: number } | null = null;
    const touchStart = (e: TouchEvent) => {
      const [p] = e.touches;
      from = e.touches.length === 1 && p ? { x: p.clientX, y: p.clientY } : null;
      if (from) motion.report(!scrolled(e.target, el));
    };
    const touchMove = (e: TouchEvent) => {
      const [p] = e.touches;
      if (from && p && e.cancelable && motion.pulling(p.clientX - from.x, p.clientY - from.y))
        e.preventDefault();
    };
    el.addEventListener('keydown', key);
    document.addEventListener('keydown', lost);
    el.addEventListener('touchstart', touchStart, { passive: true });
    el.addEventListener('touchmove', touchMove, { passive: false });
    const leaveTrackpad = trackpad(el, motion);
    return () => {
      el.removeEventListener('keydown', key);
      document.removeEventListener('keydown', lost);
      el.removeEventListener('touchstart', touchStart);
      el.removeEventListener('touchmove', touchMove);
      leaveTrackpad();
      unhide();
      const now = document.activeElement;
      if (
        before instanceof HTMLElement &&
        before.isConnected &&
        (now === null || now === document.body || !now.isConnected || el.contains(now))
      )
        before.focus({ preventScroll: true });
    };
  }, [visible, motion]);
  const shown = useRef(onShown);
  useEffect(() => {
    shown.current = onShown;
  });
  useEffect(() => {
    if (!visible) return undefined;
    const frame = requestAnimationFrame(() => shown.current());
    return () => cancelAnimationFrame(frame);
  }, [visible]);
  if (!visible) return null;
  return createPortal(
    <div ref={ref} className="overlay">
      {children}
    </div>,
    document.body
  );
}
