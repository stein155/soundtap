// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { useEffect } from 'react';
import { AccessibilityInfo } from 'react-native';

// The app's side of announce.ts: a page there comes without a word, so the screen reader is
// told its name.
export function useAnnounce(text: string): void {
  useEffect(() => AccessibilityInfo.announceForAccessibility(text), [text]);
}
