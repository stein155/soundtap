// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import type { ReactElement, ReactNode } from 'react';
import { Platform, StyleSheet, View } from 'react-native';
import { useAboveDock } from '../../../ui/aboveDock';
import { Flush } from '../../../ui/flush';
import { mark } from '../../../ui/mark';
import { asDiv, bleed, color, gutter, pullBottom, safeBottom, sticky } from '../../../ui/tokens';

// Sticks to the bottom of the sheet's scrolling body: a white bar with a hairline above,
// clear of the phone's home indicator. The negative margins undo the body's own gutter and
// bottom padding; the sheet's body is a column down to it, so marginTop auto puts it at
// the bottom of a short page (see Sheet's Body).
const s = StyleSheet.create({
  bar: {
    ...asDiv,
    ...sticky(pullBottom(32)),
    zIndex: 2,
    marginTop: 'auto',
    marginHorizontal: bleed,
    marginBottom: pullBottom(32),
    paddingTop: 12,
    paddingHorizontal: gutter,
    paddingBottom: safeBottom(28),
    backgroundColor: color.surface,
    boxShadow: `0 -1px 0 ${color.border}`,
  },
  // Above the docked bars, which keep clear of the home indicator themselves. The page scrolls
  // in a box without padding of its own there, so on a long page the bar sticks to its edge.
  docked: { ...sticky(0), marginBottom: -32, paddingBottom: 28 },
  // In the app: what comes before the bar keeps 18 points from it once the page is long,
  // as the web's [data-sheet-body] :has(+ [data-save-bar]) rule keeps it (theme/marks.ts).
  // The app has no selectors, so the bar stands in a clear box that holds that distance
  // above it and takes over its margins; the bar keeps its look.
  lead: {
    marginTop: 'auto',
    marginHorizontal: bleed,
    marginBottom: pullBottom(32),
    paddingTop: 18,
  },
  leadDocked: { marginBottom: -32 },
  inLead: { marginTop: 0, marginHorizontal: 0, marginBottom: 0 },
  // Two actions side by side (Skip and Next), each half the width.
  row: { flexDirection: 'row', gap: 10 },
});

// The white bar at the bottom of a settings page that holds its Save, or another page's
// own action (pair, connect), `gap` apart. `row` sets two actions side by side.
export function Frame({
  gap,
  row = false,
  children,
}: {
  readonly gap?: number;
  readonly row?: boolean;
  readonly children: ReactNode;
}): ReactElement {
  const docked = useAboveDock();
  const web = Platform.OS === 'web';
  const bar = (
    <View
      {...mark('save-bar')}
      style={[
        s.bar,
        docked && s.docked,
        !web && s.inLead,
        row && s.row,
        gap !== undefined && { gap },
      ]}
    >
      <Flush.Provider value>{children}</Flush.Provider>
    </View>
  );
  if (web) return bar;
  return <View style={[s.lead, docked && s.leadDocked]}>{bar}</View>;
}
