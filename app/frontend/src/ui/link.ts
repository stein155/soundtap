// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

// What makes a pressable a link: on the web an <a> that opens a new tab, or with download,
// saves a file under that name. link.native.ts leaves the opening to Tap, through the system.
export function linkProps(
  href: string,
  download?: string
): {
  role: 'link';
  href: string;
  hrefAttrs: { target?: string; rel?: string; download?: string };
} {
  if (download !== undefined) return { role: 'link', href, hrefAttrs: { download } };
  return { role: 'link', href, hrefAttrs: { target: '_blank', rel: 'noopener noreferrer' } };
}
