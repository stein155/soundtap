// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import type { VersionInfo } from './types';

// "SoundTap 0.1.0"; "SoundTap Core 0.1.0 · app 0.1.1" while another soundtapd runs (an
// override). Falls back to the raw version for a soundtapd that does not report them.
export function versionLabel(v: VersionInfo | null | undefined): string {
  if (!v) return '';
  if (v.os && v.os === v.app) return `SoundTap ${v.os}`;
  const parts = [v.os && `SoundTap Core ${v.os}`, v.app && `app ${v.app}`].filter(Boolean);
  return parts.length > 0 ? parts.join(' · ') : v.version || '';
}

// "0.1.0" or "0.1.0 · app 0.1.1": the same, short, where the line already says it is SoundTap (the
// version a newer one would replace).
export function shortVersionLabel(v: VersionInfo | null | undefined): string {
  if (!v) return '';
  if (v.os && v.os === v.app) return v.os;
  const parts = [v.os, v.app && `app ${v.app}`].filter(Boolean);
  return parts.length > 0 ? parts.join(' · ') : v.version || '';
}
