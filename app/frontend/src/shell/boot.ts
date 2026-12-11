// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

// What the web page needs before its first render is there by then: main.tsx waits for the
// language, the preferences are localStorage's, the font is the page's own (boot.native.ts
// is the app's).
export function useBoot(): boolean {
  return true;
}
