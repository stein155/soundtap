// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import type { ReactElement, ReactNode } from 'react';
import { StyleSheet, Text } from 'react-native';
import { asTextBlock, color, weight } from '../../../ui/tokens';

// Small uppercase section label, as in the Stockholm settings.
const s = StyleSheet.create({
  heading: {
    ...asTextBlock,
    marginTop: 0,
    paddingBottom: 8,
    ...weight(700),
    fontSize: 12,
    letterSpacing: 0.5,
    textTransform: 'uppercase',
    color: color.ink3,
  },
  spaced: { marginTop: 22 },
});

// A small uppercase heading between groups of a form. `spaced` sets it apart from the
// group above it.
export function FormSection({
  children,
  spaced,
}: {
  readonly children: ReactNode;
  readonly spaced?: boolean;
}): ReactElement {
  return (
    <Text role="heading" aria-level={3} style={[s.heading, spaced === true && s.spaced]}>
      {children}
    </Text>
  );
}
