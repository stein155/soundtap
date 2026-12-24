// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import type { ReactNode, ReactElement } from 'react';
import { StyleSheet, Text } from 'react-native';
import { usePageBox } from '../../../ui/pageSlot';
import { placed } from '../../../ui/placed';
import { asTextBlock, color, inheritFont, leading } from '../../../ui/tokens';

const s = StyleSheet.create({
  hint: {
    ...asTextBlock,
    ...inheritFont,
    marginTop: 12,
    fontSize: 12,
    lineHeight: leading(12, 1.5),
    color: color.ink3,
  },
  onPage: { marginTop: 0 },
  followed: { marginBottom: 14 },
  error: { color: color.danger },
});

// A one-line explanation under a control, or an error when `error`.
export function Hint({
  children,
  error,
  role,
  followed = false,
}: {
  readonly children: ReactNode;
  readonly error?: boolean | undefined;
  readonly role?: 'status' | 'alert';
  // Something comes after it: room before it, so the hint reads with what is above.
  readonly followed?: boolean;
}): ReactElement {
  // Straight on a row's own page it keeps the page's own spacing, not a margin on top.
  const { own, onY } = usePageBox('hint');
  return (
    <Text
      role={role}
      {...placed(onY)}
      style={[s.hint, followed && !own && s.followed, own && s.onPage, error === true && s.error]}
    >
      {children}
    </Text>
  );
}
