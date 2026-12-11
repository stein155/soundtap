// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { useEffect, useState } from 'react';

// The dark theme follows the system's scheme, live (hooks/useThemeMode.ts): what has to
// draw differently on it, rather than take another colour token, asks here.
const QUERY = '(prefers-color-scheme: dark)';

export function useDarkScheme(): boolean {
  const [dark, setDark] = useState(() => window.matchMedia(QUERY).matches);
  useEffect(() => {
    const media = window.matchMedia(QUERY);
    const changed = (): void => {
      setDark(media.matches);
    };
    media.addEventListener('change', changed);
    return () => {
      media.removeEventListener('change', changed);
    };
  }, []);
  return dark;
}
