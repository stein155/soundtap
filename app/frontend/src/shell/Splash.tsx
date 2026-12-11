// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { useEffect } from 'react';
import { dismissLaunchScreen } from '../lib/launchScreen';

// The web page's side of Splash.native.tsx: index.html draws the launch screen before any
// script has loaded; it fades once the app's first render is on the screen.
export function Splash({ ready }: { readonly ready: boolean }): null {
  useEffect(() => {
    if (ready) dismissLaunchScreen();
  }, [ready]);
  return null;
}
