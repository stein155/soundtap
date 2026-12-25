// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import type { RefObject } from 'react';

// Not handled in the app yet: where a screen reader goes when a card goes away is its own
// (useFocusOnward.ts is the web's).
export function useFocusOnward(_card: RefObject<unknown>): void {
  // nothing to move
}
