// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { StatusBar } from 'expo-status-bar';
import { useSyncExternalStore, type ReactElement } from 'react';
import { hasLayerColor, onLayerColor } from '../lib/themeColor.native';
import { isDark } from '../ui/tokens';

// The phone's status bar in the scheme's ink, or in white over now playing's dark backdrop.
export function SystemBars(): ReactElement {
  const onLayer = useSyncExternalStore(onLayerColor, hasLayerColor);
  return <StatusBar style={isDark || onLayer ? 'light' : 'dark'} />;
}
