// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { Platform } from 'react-native';

// iOS's number pad has the region's decimal sign and nothing else: in most of Europe that is a
// comma, so no address could be typed on it. This one has the dot, and a port's colon.
export const addressKeys =
  Platform.OS === 'ios'
    ? { keyboardType: 'numbers-and-punctuation' as const }
    : { inputMode: 'decimal' as const };
