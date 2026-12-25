// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { useRef, type ReactElement, type ReactNode } from 'react';
import { StyleSheet, View } from 'react-native';
import { useFocusOnward } from '../../../hooks/useFocusOnward';
import { PageBoxesContext, usePageBox } from '../../../ui/pageSlot';
import { placed } from '../../../ui/placed';
import { asDiv, color, radius } from '../../../ui/tokens';

const s = StyleSheet.create({
  notice: {
    ...asDiv,
    flexDirection: 'column',
    gap: 12,
    paddingVertical: 14,
    paddingHorizontal: 16,
    borderRadius: radius,
    backgroundColor: color.surface2,
  },
});

// What a speaker asks of its owner at the top of its pages (a crash to report, whether SoundTap
// works on it): a grey card with the question and its buttons.
export function NoticeCard({
  label,
  children,
}: {
  // The card's accessible name.
  readonly label: string;
  readonly children: ReactNode;
}): ReactElement {
  const { own, margin, onY } = usePageBox('card');
  // Its OK or Dismiss takes the card away: focus goes on to what follows it.
  const card = useRef<unknown>(null);
  useFocusOnward(card);
  return (
    <View
      ref={(el) => {
        card.current = el;
      }}
      role="region"
      {...placed(onY)}
      aria-label={label}
      style={[s.notice, own && { marginTop: margin }]}
    >
      <PageBoxesContext.Provider value={null}>{children}</PageBoxesContext.Provider>
    </View>
  );
}
