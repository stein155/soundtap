// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import type { ReactElement } from 'react';

export interface RailArrows {
  readonly wrap: Record<string, never>;
  readonly scroll: Record<string, never>;
  readonly arrows: ReactElement | null;
}

// A finger swipes a row sideways: a phone or a TV has no arrows to show.
export function useRailArrows(): RailArrows {
  return { wrap: {}, scroll: {}, arrows: null };
}
