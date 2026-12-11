// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import type { ReactElement } from 'react';
import { Animated, StyleSheet, View } from 'react-native';
import { useBounce } from '../../../ui/motion';
import { asInlineFlex, color } from '../../../ui/tokens';

// Heights and delays of the four bars, so they never move in step.
const BARS: [height: `${number}%`, delay: number][] = [
  ['60%', 0],
  ['100%', 150],
  ['40%', 300],
  ['80%', 450],
];

const s = StyleSheet.create({
  bars: {
    ...asInlineFlex,
    flexDirection: 'row',
    alignItems: 'flex-end',
    gap: 3,
    flexShrink: 0,
  },
  bar: { width: 3, borderRadius: 2, backgroundColor: color.accentFill },
});

function Bar({
  height,
  delay,
}: {
  readonly height: `${number}%`;
  readonly delay: number;
}): ReactElement {
  const bounce = useBounce(900, delay);
  return <Animated.View style={[s.bar, { height }, bounce]} />;
}

// Four animated bars: "this is playing right now". `size` is their height in px.
export function EqualizerBars({ size = 10 }: { readonly size?: number }): ReactElement {
  return (
    <View aria-hidden style={[s.bars, { height: size }]}>
      {BARS.map(([height, delay]) => (
        <Bar key={delay} height={height} delay={delay} />
      ))}
    </View>
  );
}
