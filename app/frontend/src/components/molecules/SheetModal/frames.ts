// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import type { ViewStyle } from 'react-native';
import { color } from '../../../ui/tokens';

// How a layer is framed beyond its variant: a sheet as tall as what it holds, a taller or
// shorter one, on the card colour, with room under it.
export type SheetFrame =
  | 'actions' // what can be done with an entry: as tall as its rows
  | 'volume' // the volume panel
  | 'speakers' // the speakers and group sheets, which scroll when they hold more
  | 'form' // a form (joining a network), which scrolls when it holds more
  | 'error' // a failure: nearly the page's height
  | 'presets' // the presets: taller than a plain sheet
  | 'player'; // now playing, on its own dark picture

// A layer's top over the page: round, with a shadow on what is behind it.
export const round: ViewStyle = {
  borderTopLeftRadius: 14,
  borderTopRightRadius: 14,
  boxShadow: '0 -10px 30px rgba(0, 0, 0, 0.18)',
};

// The frame's style, worked out from the window and its insets.
export function frameStyle(
  frame: SheetFrame,
  window: { height: number; top: number; bottom: number }
): ViewStyle {
  const below = (px: number) => window.height - Math.max(px, window.top + 8);
  // 'auto', not undefined: an undefined height leaves the variant's own in place.
  const fit: ViewStyle = { height: 'auto', maxHeight: below(56) };
  return {
    actions: { ...round, ...fit, paddingBottom: 28 + window.bottom },
    volume: { ...round, ...fit, paddingBottom: 32 + window.bottom, backgroundColor: color.surface },
    speakers: { ...round, ...fit },
    form: { ...round, ...fit, backgroundColor: color.surface },
    error: { ...round, height: below(12), backgroundColor: color.surface },
    presets: { ...round, height: below(24) },
    player: { backgroundColor: '#8a8480' },
  }[frame];
}
