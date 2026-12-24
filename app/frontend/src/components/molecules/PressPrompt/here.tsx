// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { useEffect, type ReactElement } from 'react';
import { StyleSheet, Text } from 'react-native';
import { useI18n } from '../../../lib/i18n';
import { asTextBlock, color, inheritFont, leading, weight } from '../../../ui/tokens';
import { setPressHere, useAsking, useWaits } from './press';

const s = StyleSheet.create({
  // The one thing to do now, while the rest of the sheet waits.
  text: {
    ...asTextBlock,
    ...inheritFont,
    marginTop: 14,
    fontSize: 14,
    lineHeight: leading(14, 1.5),
    ...weight(600),
    color: color.ink,
  },
});

// The request for a key inside the sheet that sent it, which has to say itself how it ended.
// On Android a sheet is a window of its own, over anything the page shows, the prompt included.
export function PressHere({ speaker }: { readonly speaker: string }): ReactElement | null {
  const { t } = useI18n();
  const waits = useWaits();
  const asking = useAsking(speaker);
  useEffect(() => {
    setPressHere(speaker);
    return () => setPressHere(null);
  }, [speaker]);
  if (!waits.some((w) => w.speaker === speaker && w.phase === 'waiting')) return null;
  return (
    <Text role="status" style={s.text}>
      {t(asking)}
    </Text>
  );
}
