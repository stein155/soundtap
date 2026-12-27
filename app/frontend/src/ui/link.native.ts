// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

// The app's side of link.ts: React Native has no <a>; Tap opens the link itself.
export function linkProps(_href: string, _download?: string): { role: 'link' } {
  return { role: 'link' };
}
