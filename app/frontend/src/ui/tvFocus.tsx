// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import type { ComponentProps, ReactElement } from 'react';
import { Pressable } from 'react-native';

import type { TVFocus, TVFocusLook } from './tvFocusTypes';

export type { TVFocus, TVFocusLook } from './tvFocusTypes';

// The web page has no TV: its buttons keep the keyboard's ring (tvFocus.native.tsx).
export function FocusPressable(props: ComponentProps<typeof Pressable>): ReactElement {
  return <Pressable {...props} />;
}

// A layer's dim: a TV skips it (tvFocus.native.tsx).
export const tvSkip = (): object => ({});

export function useTVFocus(
  _given: TVFocus | undefined,
  _preferred: boolean | undefined,
  _focused: boolean,
  _own: unknown
): TVFocusLook {
  return { on: false, lit: false, props: {}, style: undefined, glow: null };
}
