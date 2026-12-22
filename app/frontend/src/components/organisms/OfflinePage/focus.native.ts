// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { useEffect, useRef, type ComponentRef } from 'react';
import { AccessibilityInfo, type View } from 'react-native';

type Host = ComponentRef<typeof View>;

// The app's useCardFocus (focus.ts): a screen reader moves to the card when it shows.
export function useCardFocus(open: boolean): (el: Host | null) => void {
  const card = useRef<Host | null>(null);
  useEffect(() => {
    if (open && card.current) AccessibilityInfo.sendAccessibilityEvent(card.current, 'focus');
  }, [open]);
  return (el) => {
    card.current = el;
  };
}
