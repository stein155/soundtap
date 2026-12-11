// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { useSafeAreaInsets } from 'react-native-safe-area-context';

// The phone's insets: the status bar above, the home indicator below (insets.ts is the web's).
export function useInsets(): { top: number; bottom: number } {
  const { top, bottom } = useSafeAreaInsets();
  return { top, bottom };
}
