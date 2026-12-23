// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

// The levels a page went through to the one it shows, by key, and which way the last step
// went: 1 deeper, -1 back to a level it came from, 0 none yet (motion's usePush).
export interface Trail {
  readonly keys: readonly (string | undefined)[];
  readonly way: 1 | 0 | -1;
}

export const startTrail = (key: string | undefined): Trail => ({ keys: [key], way: 0 });

export function step(trail: Trail, key: string | undefined): Trail {
  const seen = trail.keys.indexOf(key);
  if (seen < 0) return { keys: [...trail.keys, key], way: 1 };
  return { keys: trail.keys.slice(0, seen + 1), way: -1 };
}
