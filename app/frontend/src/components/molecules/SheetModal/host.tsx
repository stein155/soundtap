// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { useEffect, useLayoutEffect, useRef, type ReactElement } from 'react';
import { createPortal } from 'react-dom';
import type { HostProps } from './hostProps';
import { hideOutside, keepTab } from './layer';

// The web page's layer: an element of its own over the page (host.native.tsx is the app's
// window). While it is there the rest of the page is hidden from screen readers, Tab stays
// inside its dialog, and the focus moves in; it comes back to where it was once the layer
// has gone. Escape and the browser's back are useEscape's.
export function LayerHost({ visible, onShown, children }: HostProps): ReactElement | null {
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
    el.addEventListener('keydown', key);
    return () => {
      el.removeEventListener('keydown', key);
      unhide();
      const now = document.activeElement;
      if (
        before instanceof HTMLElement &&
        before.isConnected &&
        (now === null || now === document.body || !now.isConnected || el.contains(now))
      )
        before.focus({ preventScroll: true });
    };
  }, [visible]);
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
