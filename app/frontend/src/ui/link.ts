// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

// What makes a pressable a link: on the web an <a> that opens a new tab. link.native.ts
// leaves the opening to Tap, through the system.
export function linkProps(href: string): {
  role: 'link';
  href: string;
  hrefAttrs: { target: string; rel: string };
} {
  return { role: 'link', href, hrefAttrs: { target: '_blank', rel: 'noopener noreferrer' } };
}
