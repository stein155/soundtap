// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

// Key handling on an element, which only the web has: keys.native.ts gives nothing.
import type { KeyboardEvent } from 'react';

export function keyProps(onKeyDown: ((e: KeyboardEvent<HTMLElement>) => void) | undefined): {
  onKeyDown?: (e: KeyboardEvent<HTMLElement>) => void;
} {
  return onKeyDown === undefined ? {} : { onKeyDown };
}
