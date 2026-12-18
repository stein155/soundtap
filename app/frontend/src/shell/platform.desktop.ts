// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { DesktopEventSource, desktopFetch } from '../desktop/http';

// On macOS the page draws under the window's title bar (titleBarStyle Overlay, tauri.conf.json):
// the top inset keeps it clear of the window's buttons, as the safe area does on a phone, and
// that strip drags the window.
const MAC_TITLE_BAR_PX = 28;

function underTitleBar(): void {
  if (!navigator.userAgent.includes('Mac')) return;
  document.documentElement.style.setProperty('--inset-top', `${MAC_TITLE_BAR_PX}px`);
  const strip = document.createElement('div');
  strip.setAttribute('aria-hidden', 'true');
  strip.dataset['tauriDragRegion'] = '';
  Object.assign(strip.style, {
    position: 'fixed',
    inset: '0 0 auto 0',
    height: `${MAC_TITLE_BAR_PX}px`,
    zIndex: '2147483647',
  });
  document.body.append(strip);
}

// The desktop app reaches speakers from Rust (desktop/http.ts): lib/ calls the globals, as
// in a browser, so they are replaced before anything is fetched.
export function installPlatform(): void {
  Object.assign(globalThis, { fetch: desktopFetch, EventSource: DesktopEventSource });
  underTitleBar();
}
