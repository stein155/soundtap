// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { createContext, useContext } from 'react';
import { dragRegion, hasWindowControls } from '../shell/chrome';

// Whether a bar sits at the top of the window (AppShell's page), where the desktop app's
// bars are the window's title bar too (shell/chrome.ts). A layer over the page sets it back.
export const WindowTop = createContext(false);

export const useWindowTop = (): boolean => useContext(WindowTop);

// What a bar at the window's top takes from that: the handle that moves the window, and
// whether the window's buttons go at its end.
export function useTitleBar(): { drag: object; buttons: boolean } {
  const top = useWindowTop();
  return { drag: top ? dragRegion : {}, buttons: top && hasWindowControls };
}
