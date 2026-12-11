// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { reloadAppAsync } from 'expo';
import { useEffect } from 'react';
import { Appearance, AppState } from 'react-native';
import { isDark } from '../ui/tokens.native';

// The app's colours are the system's scheme as it was when it started (ui/tokens.native.ts
// lays out its styles once), so when the scheme changes the app starts again in the new
// one, as the web follows it live. Only while it is in front: iOS reports the other scheme
// for a moment while it takes the app's pictures for the app switcher.
function stale(): boolean {
  return (Appearance.getColorScheme() === 'dark') !== isDark;
}

function restartIfStale(): void {
  if (AppState.currentState === 'active' && stale()) void reloadAppAsync('colour scheme');
}

export function useThemeMode(): void {
  useEffect(() => {
    const scheme = Appearance.addChangeListener(restartIfStale);
    const state = AppState.addEventListener('change', restartIfStale);
    return () => {
      scheme.remove();
      state.remove();
    };
  }, []);
}
