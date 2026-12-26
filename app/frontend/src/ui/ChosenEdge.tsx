// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import type { ReactElement } from 'react';
import { StyleSheet, View } from 'react-native';
import { contrastEdge } from './tokens';

const s = StyleSheet.create({
  edge: { position: 'absolute', top: 0, right: 0, bottom: 0, left: 0, ...contrastEdge(2) },
});

// The chosen one of a few (a segment, a side, the page in the menu), when a fill or a bar is
// all that marks it: high contrast paints those over, so this outlines it there (tokens) and
// draws nothing elsewhere. A box of its own inside the chosen control, positioned, rather
// than the control's own outline, which its focus ring takes and a click takes away.
export function ChosenEdge({ radius = 0 }: { readonly radius?: number }): ReactElement {
  return <View aria-hidden style={[s.edge, { borderRadius: radius }]} />;
}
