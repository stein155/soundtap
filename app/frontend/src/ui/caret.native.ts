// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { Platform } from 'react-native';
import { color } from './tokens';

// The app's side of caret.ts: Android's cursor and iOS's tint (cursor and selection) in the
// ink, not the system's accent colour.
export const caret: { cursorColor?: string; selectionColor?: string } =
  Platform.OS === 'ios' ? { selectionColor: color.ink } : { cursorColor: color.ink };
