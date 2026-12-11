// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { useEffect, useRef, type ComponentRef } from 'react';
import { AccessibilityInfo, findNodeHandle, type View } from 'react-native';

type Host = ComponentRef<typeof View>;

// The app's useCardFocus (focus.ts): a screen reader moves to the card when it shows.
export function useCardFocus(open: boolean): (el: Host | null) => void {
  const card = useRef<Host | null>(null);
  useEffect(() => {
    if (!open || !card.current) return;
    const node = findNodeHandle(card.current);
    if (typeof node === 'number') AccessibilityInfo.setAccessibilityFocus(node);
  }, [open]);
  return (el) => {
    card.current = el;
  };
}
