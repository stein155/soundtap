// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import type { ReactElement, ReactNode } from 'react';
import { Animated, StyleSheet, Text, View } from 'react-native';
import { ModelArt } from '../ModelArt';
import { useDrawingDisc } from '../ModelArt/disc';
import { Drawing } from '../../../ui/Drawing';
import { useSpin } from '../../../ui/motion';
import { paragraph } from '../../../ui/roles';
import { asDiv, asTextBlock, color, inheritFont, leading, weight } from '../../../ui/tokens';

const SIZE = 200;
const R = 84;
const ROUND = 2 * Math.PI * R;
// The arc that turns while nothing tells how far it is: a quarter of the ring.
const ARC = ROUND / 4;

const s = StyleSheet.create({
  hero: { ...asDiv, alignItems: 'center' },
  ring: { ...asDiv, position: 'relative', width: SIZE, height: SIZE },
  // The drawing starts at the top: the ring is turned a quarter back.
  track: {
    position: 'absolute',
    top: 0,
    right: 0,
    bottom: 0,
    left: 0,
    transform: [{ rotate: '-90deg' }],
  },
  turning: { position: 'absolute', top: 0, right: 0, bottom: 0, left: 0 },
  disc: {
    position: 'absolute',
    top: 30,
    right: 30,
    bottom: 30,
    left: 30,
    padding: 26,
    borderRadius: 999,
    backgroundColor: color.surface2,
  },
  art: { width: '100%', height: '100%' },
  eyebrow: {
    ...asTextBlock,
    ...inheritFont,
    ...weight(600),
    marginTop: 22,
    fontSize: 12,
    letterSpacing: 12 * 0.14,
    textTransform: 'uppercase',
    textAlign: 'center',
    color: color.ink3,
  },
  percent: {
    ...asTextBlock,
    ...inheritFont,
    ...weight(600),
    marginTop: 10,
    fontSize: 44,
    letterSpacing: 44 * -0.02,
    fontVariant: ['tabular-nums'],
    textAlign: 'center',
    color: color.ink,
  },
  status: {
    ...asTextBlock,
    ...inheritFont,
    ...weight(600),
    marginTop: 2,
    fontSize: 16,
    textAlign: 'center',
    color: color.ink,
  },
  // Without a figure the status line comes right under the eyebrow.
  statusAlone: { marginTop: 10 },
  note: {
    ...asTextBlock,
    ...inheritFont,
    // About 30 characters, as on the other pages' notes.
    maxWidth: 228,
    marginTop: 14,
    fontSize: 14,
    lineHeight: leading(14, 1.5),
    textAlign: 'center',
    color: color.ink3,
  },
});

// The ring itself: filled as far as the work is, or a quarter that keeps turning while
// nothing says how far (no number is made up).
function Ring({ percent }: { readonly percent: number | null }): ReactElement {
  const spin = useSpin(1600);
  const known = percent !== null;
  const left = known ? ROUND * (1 - Math.min(100, Math.max(0, percent)) / 100) : ROUND - ARC;
  return (
    <Animated.View style={[s.turning, !known && spin]}>
      <View style={s.track}>
        <Drawing>
          <svg viewBox={`0 0 ${SIZE} ${SIZE}`} width="100%" height="100%" fill="none">
            <circle cx={SIZE / 2} cy={SIZE / 2} r={R} stroke={color.sectionBar} strokeWidth="6" />
            <circle
              cx={SIZE / 2}
              cy={SIZE / 2}
              r={R}
              stroke={color.ink}
              strokeWidth="6"
              strokeLinecap="round"
              strokeDasharray={`${ROUND} ${ROUND}`}
              strokeDashoffset={left}
            />
          </svg>
        </Drawing>
      </View>
    </Animated.View>
  );
}

// How far an install or an update is, as the design's "Installeren" and "Bijwerken" draw
// it (26B, 30A): the speaker on its grey disc inside a ring, which speaker it is, the figure,
// one line of what happens now, and the note under it ("Leave it plugged in").
export function ProgressRing({
  model,
  percent,
  eyebrow,
  status,
  label,
  children,
}: {
  readonly model?: string | undefined;
  // 0 to 100, or null while nothing tells how far it is.
  readonly percent: number | null;
  readonly eyebrow: string;
  readonly status: string;
  // What the progress bar is called for a screen reader.
  readonly label: string;
  // The note under the status line.
  readonly children?: ReactNode;
}): ReactElement {
  const lift = useDrawingDisc();
  const shown = percent === null ? null : Math.round(percent);
  return (
    <View style={s.hero}>
      <View
        role="progressbar"
        aria-label={label}
        aria-valuemin={0}
        aria-valuemax={100}
        aria-valuenow={shown ?? undefined}
        style={s.ring}
      >
        <Ring percent={percent} />
        <View aria-hidden style={[s.disc, lift]}>
          <View style={s.art}>
            <ModelArt model={model} />
          </View>
        </View>
      </View>
      <Text {...paragraph} style={s.eyebrow}>
        {eyebrow}
      </Text>
      {shown !== null && (
        <Text aria-hidden style={s.percent}>
          {`${shown}%`}
        </Text>
      )}
      <Text role="status" style={[s.status, shown === null && s.statusAlone]}>
        {status}
      </Text>
      {children !== undefined && (
        <Text {...paragraph} style={s.note}>
          {children}
        </Text>
      )}
    </View>
  );
}
