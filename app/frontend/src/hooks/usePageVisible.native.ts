// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { useSyncExternalStore } from 'react';
import { AppState } from 'react-native';

const subscribe = (onChange: () => void) => {
  const sub = AppState.addEventListener('change', onChange);
  return () => sub.remove();
};
const visible = () => AppState.currentState !== 'background';

// Whether the app is in front (usePageVisible.ts): pollers and the live stream stop while it
// is in the background, and catch up the moment it is back.
export function usePageVisible(): boolean {
  return useSyncExternalStore(subscribe, visible, () => true);
}
