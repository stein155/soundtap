// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { createContext, useContext } from 'react';

// Tells a sheet whether its list is at its top: only then does a finger pulling down move
// the sheet instead of the list (SheetModal.native; the web reads scrollTop itself).
export const SheetScroll = createContext<(atTop: boolean) => void>(() => undefined);

// For a sheet's scroller: report its offset, onScroll={(e) => at(e.nativeEvent.contentOffset.y)}.
export function useSheetScroll(): (y: number) => void {
  const report = useContext(SheetScroll);
  return (y) => report(y <= 0);
}
