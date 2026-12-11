// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import type { ReactElement } from 'react';
import { Drawing } from '../../../../ui/Drawing';

const SIGNAL_BARS: Record<string, number> = { poor: 1, fair: 2, good: 3, excellent: 4 };

// Signal strength as lit and dimmed arcs, so a network reads at a glance.
export function SignalGlyph({
  signal,
  size = 19,
  strokeWidth = 1.7,
  color,
}: {
  readonly signal: string;
  // A row's glyph draws it a size larger and a touch bolder.
  readonly size?: number;
  readonly strokeWidth?: number;
  // Its colour where it is not the text's around it.
  readonly color?: string | undefined;
}): ReactElement {
  const level = SIGNAL_BARS[signal] ?? 0;
  const opacity = (bar: number) => (level >= bar ? 1 : 0.22);
  return (
    <Drawing>
      <svg
        width={size}
        height={size}
        viewBox="0 0 24 24"
        fill="none"
        stroke="currentColor"
        strokeWidth={strokeWidth}
        strokeLinecap="round"
        strokeLinejoin="round"
        aria-hidden="true"
        style={color === undefined ? undefined : { display: 'block', color }}
      >
        <path d="M2.5 8.5a15 15 0 0 1 19 0" opacity={opacity(4)} />
        <path d="M5.5 12a10.5 10.5 0 0 1 13 0" opacity={opacity(3)} />
        <path d="M8.5 15.5a6 6 0 0 1 7 0" opacity={opacity(2)} />
        <circle cx="12" cy="19" r="1" fill="currentColor" stroke="none" opacity={opacity(1)} />
      </svg>
    </Drawing>
  );
}
