// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { useWindowDimensions } from 'react-native';

// The web UI's desktop breakpoint (theme/media.ts): a screen with room for the wide column.
// Width alone would also catch a phone held sideways (844×390).
export function useDesktop(): boolean {
  const { width, height } = useWindowDimensions();
  return width >= 720 && height >= 600;
}
