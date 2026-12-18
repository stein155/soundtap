// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import type { ReactNode } from 'react';
import type { StyleProp, ViewStyle } from 'react-native';

// How a TV shows a remote's focus (tvFocus.native.tsx). The web page has no TV: its
// buttons keep the keyboard's ring.
export type TVFocus = 'row' | 'tile' | 'round';

export interface TVFocusLook {
  // Whether the app runs on a TV, where this look takes the ring's place.
  readonly on: boolean;
  // Whether the focus shows: on the button, in the top layer.
  readonly lit: boolean;
  readonly props: object;
  readonly style: StyleProp<ViewStyle>;
  // Drawn under the button's own content.
  readonly glow: ReactNode;
}
