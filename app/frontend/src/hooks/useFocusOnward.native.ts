// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import type { RefObject } from 'react';

// The app's screen reader moves on by itself when a card goes away (useFocusOnward.ts is the
// web's).
export function useFocusOnward(_card: RefObject<unknown>): void {
  // nothing to move
}
