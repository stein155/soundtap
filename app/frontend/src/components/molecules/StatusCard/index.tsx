// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import type { ReactNode, ReactElement } from 'react';
import { StyleSheet, Text, View } from 'react-native';
import { Spinner } from '../../atoms/Spinner';
import { asDiv, color, currentColour, inheritFont, leading, radius } from '../../../ui/tokens';

// The design's notice card: white, a fine edge, the icon in ink at the top of the text.
const s = StyleSheet.create({
  card: {
    ...asDiv,
    flexDirection: 'row',
    alignItems: 'flex-start',
    gap: 12,
    paddingVertical: 14,
    paddingHorizontal: 16,
    borderRadius: radius,
    backgroundColor: color.surface,
    boxShadow: `0 0 0 1px ${color.border}`,
    // The icon draws in ink, as the text (its currentColor on the web; the app's icons
    // are ink by default).
    ...currentColour(color.ink),
  },
  // Its own box, which a long sentence does not squeeze (a flex item, so no line gap
  // under the drawing).
  icon: { ...asDiv, flexShrink: 0 },
  text: {
    ...inheritFont,
    flexShrink: 1,
    fontSize: 14,
    lineHeight: leading(14, 1.5),
    color: color.ink,
  },
});

// A one-line state in a card: an icon (or a spinner while busy) and a sentence, like
// "No devices paired", "Searching your network…", "You're up to date".
export function StatusCard({
  icon,
  busy = false,
  children,
}: {
  readonly icon?: ReactNode;
  readonly busy?: boolean;
  readonly children?: ReactNode;
}): ReactElement {
  return (
    <View aria-busy={busy || undefined} style={s.card}>
      {busy ? <Spinner /> : <View style={s.icon}>{icon}</View>}
      {Boolean(children) && <Text style={s.text}>{children}</Text>}
    </View>
  );
}
