// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import * as Font from 'expo-font';
import { useEffect, useState } from 'react';
import { hydratePrefs } from '../lib/storage';
import { fontFiles } from '../ui/tokens';

// The app reads its preferences before the first render, as the web reads localStorage.
// Expo Go has no fonts of the app's own build (app.json embeds them), so they are loaded
// here as well, under the names the styles use.
export function useBoot(): boolean {
  const [ready, setReady] = useState(false);
  useEffect(() => {
    void Promise.allSettled([hydratePrefs(), Font.loadAsync(fontFiles)]).finally(() =>
      setReady(true)
    );
  }, []);
  return ready;
}
