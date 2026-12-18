// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { DesktopEventSource, desktopFetch } from '../desktop/http';

// The desktop app reaches speakers from Rust (desktop/http.ts): lib/ calls the globals, as
// in a browser, so they are replaced before anything is fetched.
export function installPlatform(): void {
  Object.assign(globalThis, { fetch: desktopFetch, EventSource: DesktopEventSource });
}
