// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import type { ReactElement, ReactNode } from 'react';
import { Text } from 'react-native';
import { color, inheritFont } from '../../../ui/tokens';

// The small line above a headline: what the headline is about ("for Kitchen").
export function Eyebrow({ children }: { readonly children: ReactNode }): ReactElement {
  return <Text style={[inheritFont, { color: color.ink2 }]}>{children}</Text>;
}
