// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { useWindowDimensions } from 'react-native';
import { isTV } from './tv';

// Where the menu is (choice 33): a drawer behind the menu button on a phone, a rail of icons
// beside the page in a wider window (the desktop breakpoint, theme/media.ts), and a sidebar
// open for good where there is room for it beside the wide column (wide). A TV has the rail
// (design: TV · Home): a remote reaches it with a press to the left.
export type NavMode = 'drawer' | 'rail' | 'sidebar';
export type FixedNav = Exclude<NavMode, 'drawer'>;

// How wide the menu beside the page is (design: UiWide*, UiRail*).
export const NAV_WIDTH: Record<FixedNav, number> = { rail: 72, sidebar: 264 };

export const RAIL_MIN_WIDTH = 720;
export const SIDEBAR_MIN_WIDTH = 1100;
const MIN_HEIGHT = 600;

export function navMode(width: number, height: number): NavMode {
  if (isTV()) return 'rail';
  if (width < RAIL_MIN_WIDTH || height < MIN_HEIGHT) return 'drawer';
  return width >= SIDEBAR_MIN_WIDTH ? 'sidebar' : 'rail';
}

export function useNav(): NavMode {
  const { width, height } = useWindowDimensions();
  return navMode(width, height);
}
