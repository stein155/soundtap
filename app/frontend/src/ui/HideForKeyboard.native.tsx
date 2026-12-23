// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import type { ReactElement, ReactNode } from 'react';
import { View } from 'react-native';
import { useKeyboard } from './keyboard';

const hide = { display: 'none' } as const;

// The docked bars go while the keyboard is up: above it they took a third of what is left
// for the page. They stay mounted, so they come back as they were.
export function HideForKeyboard({ children }: { readonly children: ReactNode }): ReactElement {
  return <View style={useKeyboard() > 0 && hide}>{children}</View>;
}
