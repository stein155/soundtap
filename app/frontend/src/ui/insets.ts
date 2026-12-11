// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { useSyncExternalStore } from 'react';

// The screen's insets in a home-screen app that draws under the status bar and the home
// indicator, in px: the browser's env(safe-area-inset-*), read off an element that is
// padded by them. insets.native.ts is the app's.
interface Insets {
  top: number;
  bottom: number;
}

const none: Insets = { top: 0, bottom: 0 };
let probe: HTMLElement | null = null;
let last = none;

function read(): Insets {
  if (typeof document === 'undefined') return none;
  if (!probe) {
    probe = document.createElement('div');
    probe.setAttribute('aria-hidden', 'true');
    // Padded by a rule of the stylesheet (theme/GlobalStyle.ts), not inline: the insets
    // are the stylesheet's, as everything else that keeps clear of them.
    probe.className = 'inset-probe';
    document.body.append(probe);
  }
  const style = getComputedStyle(probe);
  const px = (v: string) => {
    const n = Number.parseFloat(v);
    return Number.isNaN(n) ? 0 : n;
  };
  const top = px(style.paddingTop);
  const bottom = px(style.paddingBottom);
  if (top !== last.top || bottom !== last.bottom) last = { top, bottom };
  return last;
}

const subscribe = (changed: () => void): (() => void) => {
  window.addEventListener('resize', changed);
  return () => window.removeEventListener('resize', changed);
};

export function useInsets(): Insets {
  return useSyncExternalStore(subscribe, read, () => none);
}
