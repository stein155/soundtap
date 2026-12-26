// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { useSyncExternalStore } from 'react';

// The window's size as the page's CSS media queries see it (theme/media.ts): the layout
// viewport (viewport.native.ts is the app's window). react-native-web's useWindowDimensions
// follows the visual viewport instead, which an on-screen keyboard shortens: on a tablet held
// sideways the keyboard took the height under the desktop breakpoint, so the page went to the
// phone's layout and closed the search being typed in.
const measure = () => {
  const { clientWidth, clientHeight } = document.documentElement;
  return `${clientWidth} ${clientHeight}`;
};

// One string, so a size that did not change is the same snapshot. Measured on a resize only:
// read on every render, it could make the browser lay the page out in the middle of one.
let size = '';
const subscribe = (changed: () => void) => {
  size = measure(); // a resize while nothing listened
  const resized = () => {
    size = measure();
    changed();
  };
  window.addEventListener('resize', resized);
  return () => window.removeEventListener('resize', resized);
};
const snapshot = () => (size === '' ? (size = measure()) : size);

export function useViewport(): { width: number; height: number } {
  const [width = 0, height = 0] = useSyncExternalStore(subscribe, snapshot).split(' ').map(Number);
  return { width, height };
}
