// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { useRef, useState } from 'react';

type Skip = (dir: 'previous' | 'next') => Promise<void>;

// How far the speaker's keys move a podcast (internal/podcasts Ahead and Back).
const STEP_MS = { previous: -15_000, next: 30_000 } as const;

// The skips within an episode, for the time under its cover: how far they moved it in all,
// so the time goes along at once, also while it is paused; and `done`, which changes when
// the speaker has done them, to read where it really is.
export interface Moves {
  readonly ms: number;
  readonly done: number;
}

export function useMoves(onSkip: Skip): [Moves, Skip] {
  const [moves, setMoves] = useState<Moves>({ ms: 0, done: 0 });
  const underway = useRef(0);
  const skip: Skip = async (dir) => {
    underway.current += 1;
    setMoves((m) => ({ ...m, ms: m.ms + STEP_MS[dir] }));
    await onSkip(dir);
    underway.current -= 1;
    // With another on its way the speaker would say a place it is about to leave.
    if (underway.current === 0) setMoves((m) => ({ ...m, done: m.done + 1 }));
  };
  return [moves, skip];
}
