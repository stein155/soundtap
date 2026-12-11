// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { useRef } from 'react';
import { useDialogFocus } from '../../../hooks/useDialogFocus';

// The card takes the focus while it shows, and gives it back when it goes: what is under
// it waits for the speaker. Returns the ref for the card's frame (react-native-web's View is
// its element). focus.native.ts moves the screen reader's focus instead.
export function useCardFocus(open: boolean): (el: unknown) => void {
  const card = useRef<HTMLElement | null>(null);
  useDialogFocus(card, open);
  return (el) => {
    card.current = el instanceof HTMLElement ? el : null;
  };
}
