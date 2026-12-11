// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import type { RefObject } from 'react';

// Keyboard focus between a page's levels is the web's (useFocusMemory.ts); a screen reader
// in the app moves on its own.
export function useFocusMemory(
  _open: boolean,
  _key: string | undefined,
  _page: RefObject<unknown>,
  _body: RefObject<unknown>
): void {
  // nothing to restore
}
