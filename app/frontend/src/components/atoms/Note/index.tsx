// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import type { ReactNode, ReactElement } from 'react';
import { StyleSheet, Text } from 'react-native';
import { mark } from '../../../ui/mark';
import { usePageBox } from '../../../ui/pageSlot';
import { placed } from '../../../ui/placed';
import { paragraph } from '../../../ui/roles';
import { asTextBlock, color, inheritFont, leading, noteIntro, pretty } from '../../../ui/tokens';

const s = StyleSheet.create({
  note: {
    ...asTextBlock,
    ...inheritFont,
    ...pretty,
    marginBottom: 14,
    fontSize: 13,
    lineHeight: leading(13, 1.5),
    color: color.ink2,
  },
});

// Running text above a group of controls, explaining what they do. `intro`: it opens its
// page and says what the page is for, right under the bar that holds the page's title.
export function Note({
  children,
  intro = false,
}: {
  readonly children: ReactNode;
  readonly intro?: boolean;
}): ReactElement {
  const { onY } = usePageBox('note');
  return (
    <Text {...paragraph} {...mark('note')} {...placed(onY)} style={[s.note, intro && noteIntro]}>
      {children}
    </Text>
  );
}
