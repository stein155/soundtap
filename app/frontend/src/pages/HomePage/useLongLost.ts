// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { useEffect, useState } from 'react';

// How long the speaker may be out of reach before the page says so in full: a restart or a
// short Wi-Fi gap stays a banner, a speaker that is really gone gets its own page.
export const LONG_LOST_MS = 15000;

// When the speaker went out of reach, once it has been for LONG_LOST_MS on end; null again
// as soon as it answers.
export function useLostSince(unreachable: boolean, after = LONG_LOST_MS): number | null {
  const [since, setSince] = useState<number | null>(null);
  useEffect(() => {
    if (!unreachable) return undefined;
    const timer = setTimeout(() => setSince(Date.now() - after), after);
    // Back in reach: the next loss starts counting from nothing.
    return () => {
      clearTimeout(timer);
      setSince(null);
    };
  }, [unreachable, after]);
  return unreachable ? since : null;
}

// Whether the speaker has been unreachable for LONG_LOST_MS on end; false again as soon as
// it answers.
export function useLongLost(unreachable: boolean, after = LONG_LOST_MS): boolean {
  return useLostSince(unreachable, after) !== null;
}
