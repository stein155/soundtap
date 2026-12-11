// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import type { VersionInfo } from '../lib/types';
import { useReleases } from './useReleases';

// Whether a newer stable release is out for this speaker, for the Updates row's summary and
// the Update badge; undefined while that is not known yet, which is not "no": the row showed
// the version for a moment before its New badge. The speaker caches its release list, so
// opening settings does not hit GitHub each time.
export function useUpdateAvailable(
  speaker: string,
  version: VersionInfo | null
): boolean | undefined {
  const updatable = version?.updateMode === 'firmware' && version.updatable;
  const releases = useReleases(speaker, version, updatable);
  if (!updatable) return false;
  return releases === undefined ? undefined : !!releases?.core?.latest;
}
