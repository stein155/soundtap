// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { useState, type ReactElement } from 'react';
import { Animated, StyleSheet, Text } from 'react-native';
import { Picture } from '../../../ui/Picture';
import { useCrossfade } from '../../../ui/motion';
import { color, noWrap, weight } from '../../../ui/tokens';

interface Props {
  readonly src: string | null;
  // The lettermark shown until (and unless) the image loads.
  readonly initials: string;
  // The lettermark's size relative to its 14px base, for larger artwork squares.
  readonly scale?: number;
}

const s = StyleSheet.create({
  mark: { maxWidth: '100%' },
  letters: {
    ...noWrap,
    maxWidth: '100%',
    textAlign: 'center',
    ...weight(700),
    fontSize: 14,
    lineHeight: 14,
    color: color.ink2,
  },
  // Laid over the lettermark in the (relatively positioned) artwork square. A square logo
  // (TuneIn's usually are) fills the tile; any other shape sits whole on the tile's own
  // plain background. The blurred wash of its colours behind it was too loud
  // (2026-10-25).
  frame: {
    position: 'absolute',
    top: 0,
    right: 0,
    bottom: 0,
    left: 0,
    borderRadius: 'inherit',
    overflow: 'hidden',
  },
  inset: { padding: '12%' },
  image: { width: '100%', height: '100%' },
});

// A station's logo: the lettermark, with the image laid over it once it has loaded.
// The lettermark hides then, because many logos are transparent and it would show
// through. A broken image leaves the lettermark.
export function StationLogo({ src, initials, scale = 1 }: Props): ReactElement {
  const [state, setState] = useState<'loading' | 'loaded' | 'error'>('loading');
  const [square, setSquare] = useState(false);
  // A new image starts over.
  const [shownSrc, setShownSrc] = useState(src);
  if (src !== shownSrc) {
    setShownSrc(src);
    setState('loading');
  }
  const showImage = !!src && state !== 'error';
  const fade = useCrossfade(showImage && state === 'loaded');
  return (
    <>
      <Animated.View aria-hidden style={[s.mark, fade.going]}>
        <Text style={[s.letters, { transform: [{ scale }] }]}>{initials}</Text>
      </Animated.View>
      {showImage && (
        <Animated.View style={[s.frame, !square && s.inset, fade.coming]}>
          <Picture
            uri={src}
            fit={square ? 'cover' : 'contain'}
            style={s.image}
            onSize={(w, h) => {
              setSquare(w > 0 && h > 0 && Math.abs(w / h - 1) < 0.05);
              setState('loaded');
            }}
            onError={() => {
              setState('error');
            }}
          />
        </Animated.View>
      )}
    </>
  );
}
