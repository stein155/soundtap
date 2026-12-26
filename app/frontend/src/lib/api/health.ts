// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { getJSON } from './http';

// Not in index.ts: only an update reads it, and that loads with the settings, not the first
// page (scripts/bundle-budget.mjs).

// The update waits for this read before it starts: a slow one is not worth waiting long for.
const HEALTH_TIMEOUT_MS = 3000;

// getInstallFailures is how many installs failed on the speaker since soundtapd started
// (GET /api/health's counters), or null when it does not say (an older speaker) or cannot be
// reached.
export async function getInstallFailures(speaker?: string): Promise<number | null> {
  try {
    const h = await getJSON<{ counters?: { installFailures?: unknown } }>(
      '/api/health',
      speaker,
      HEALTH_TIMEOUT_MS
    );
    const n = h.counters?.installFailures;
    return typeof n === 'number' ? n : null;
  } catch {
    return null;
  }
}
