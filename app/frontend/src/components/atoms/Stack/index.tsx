// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import type { ReactElement, ReactNode } from 'react';
import { View } from 'react-native';
import { asDiv } from '../../../ui/tokens';

// Children in a column with an even gap; `offset` is the space above it.
export function Stack({
  gap = 0,
  offset = 0,
  children,
}: {
  readonly gap?: number;
  readonly offset?: number;
  readonly children: ReactNode;
}): ReactElement {
  return (
    <View style={[asDiv, { flexDirection: 'column', gap, marginTop: offset }]}>{children}</View>
  );
}
