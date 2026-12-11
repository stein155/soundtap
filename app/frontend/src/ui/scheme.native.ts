// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { isDark } from './tokens.native';

// The app takes the phone's scheme once, at start (ui/tokens.native.ts).
export function useDarkScheme(): boolean {
  return isDark;
}
