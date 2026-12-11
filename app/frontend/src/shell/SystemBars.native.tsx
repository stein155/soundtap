// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { StatusBar } from 'expo-status-bar';
import type { ReactElement } from 'react';
import { isDark } from '../ui/tokens';

// The phone's status bar in the scheme's ink.
export function SystemBars(): ReactElement {
  return <StatusBar style={isDark ? 'light' : 'dark'} />;
}
