// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { useEffect, useState, type ReactElement, type ReactNode } from 'react';
import { StyleSheet, Text, View, type ViewStyle } from 'react-native';
import { Picture } from '../../../ui/Picture';
import {
  blurEmptyTint,
  color,
  inheritFont,
  ownLayer,
  pageFilter,
  weight,
} from '../../../ui/tokens';
import { washTint } from './wash';
import type { ArtLook } from './looks';
import { Icon } from '../../atoms/Icon';
import { artColor } from '../../../lib/artColor';
import { initials } from '../../../lib/artwork';
import type { Artwork } from '../../../lib/playback';
import { resetThemeColor, setThemeColor, washColor } from '../../../lib/themeColor';

// A square of artwork: the picture when there is one and it loads, otherwise the name's
// initials on a plain tile. A square picture fills the box; a logo of another shape
// sits on a light plate so a transparent one stays readable. A picture that failed is
// tried again after ART_RETRY_MS, so a network blip does not leave initials for as long
// as the same station plays.
const ART_RETRY_MS = 30_000;

const s = StyleSheet.create({
  box: {
    position: 'relative',
    overflow: 'hidden',
    flexShrink: 0,
    alignItems: 'center',
    justifyContent: 'center',
    aspectRatio: 1,
    backgroundColor: color.logoPlate,
  },
  empty: { backgroundColor: color.surface3 },
  image: { width: '100%', height: '100%', pointerEvents: 'none' },
  plate: { padding: '12%' },
  letters: { ...inheritFont, ...weight(700), color: color.ink2 },
});

// The square itself, sized as its place draws it.
function Square({
  look,
  empty = false,
  children,
}: {
  readonly look: ArtLook;
  readonly empty?: boolean;
  readonly children: ReactNode;
}): ReactElement {
  return (
    <View
      aria-hidden
      style={[
        s.box,
        { width: look.size, borderRadius: look.radius },
        look.size !== '100%' && { height: look.size },
        empty && s.empty,
      ]}
    >
      {children}
    </View>
  );
}

export function Art({
  src,
  name,
  look,
}: {
  readonly src?: string | null | undefined;
  readonly name: string;
  readonly look: ArtLook;
}): ReactElement {
  const [square, setSquare] = useState(true);
  const [failed, setFailed] = useState<string | null>(null);
  useEffect(() => {
    if (!failed) return undefined;
    const retry = setTimeout(() => setFailed(null), ART_RETRY_MS);
    return () => clearTimeout(retry);
  }, [failed]);
  if (!src || failed === src) {
    return (
      <Square look={look} empty>
        <Text style={[s.letters, { fontSize: look.letters, letterSpacing: look.letters * 0.04 }]}>
          {initials(name)}
        </Text>
      </Square>
    );
  }
  return (
    <Square look={look}>
      <Picture
        uri={src}
        fit={square ? 'cover' : 'contain'}
        style={[s.image, !square && s.plate]}
        onSize={(w, h) => setSquare(w > 0 && h > 0 && Math.abs(w / h - 1) < 0.05)}
        onError={() => setFailed(src)}
      />
    </Square>
  );
}

// The artwork blown up and blurred behind a bar or a sheet, for the colour of what plays,
// under a tint of its place's own (lightening by default). With no picture the plain grey
// takes its place; on the dark theme that keeps no tint.
const blur = StyleSheet.create({
  box: {
    position: 'absolute',
    top: 0,
    right: 0,
    bottom: 0,
    left: 0,
    overflow: 'hidden',
    zIndex: 0,
    backgroundColor: color.blurPlate,
  },
  // Its own layer: the blur is drawn once and moved with a sliding sheet, instead of being
  // filtered again on every frame of the slide.
  wide: {
    position: 'absolute',
    top: '-40%',
    left: '-40%',
    width: '180%',
    height: '180%',
    ...pageFilter('blur(28px) saturate(1.1)'),
    transform: ownLayer,
  },
  close: {
    position: 'absolute',
    top: 0,
    left: 0,
    width: '100%',
    height: '100%',
    ...pageFilter('blur(20px)'),
    transform: [{ scale: 1.1 }, ...ownLayer],
  },
  fill: { width: '100%', height: '100%' },
  tint: { position: 'absolute', top: 0, right: 0, bottom: 0, left: 0 },
  empty: { opacity: blurEmptyTint },
});

const LIGHTEN = 'rgba(255, 255, 255, 0.18)';

export function Blur({
  src,
  tint = LIGHTEN,
  close = false,
}: {
  readonly src?: string | null | undefined;
  // What lies over the picture: a colour, or the web's gradients.
  readonly tint?: string | ViewStyle;
  // Blurred less and filling its box, as the now-playing screen's.
  readonly close?: boolean;
}): ReactElement {
  const over = typeof tint === 'string' ? { backgroundColor: tint } : tint;
  return (
    <View aria-hidden style={blur.box}>
      {src ? (
        // The filter sits on a frame of its own: on the picture, react-native-web would draw
        // it twice.
        <View style={close ? blur.close : blur.wide}>
          <Picture uri={src} fit="cover" blur={close ? 20 : 28} style={blur.fill} />
        </View>
      ) : null}
      <View style={[blur.tint, over, !src && blur.empty]} />
    </View>
  );
}

// The now-playing screen's backdrop as in Stockholm: the blurred artwork, darkened and
// washed with its own main colour. The wash stays black until that colour is known, and
// goes back to black when there is no picture (standby, an input): a new picture keeps the
// last colour until its own is known.
const NO_WASH = '0 0 0';

export function WashedBlur({ src }: { readonly src?: string | null }): ReactElement {
  const [wash, setWash] = useState(NO_WASH);
  const [washed, setWashed] = useState(src);
  if (src !== washed) {
    setWashed(src);
    if (!src) setWash(NO_WASH);
  }
  useEffect(() => {
    let stale = false;
    if (src)
      void artColor(src).then((rgb) => {
        if (!stale) setWash(rgb ? rgb.join(' ') : NO_WASH);
      });
    return () => {
      stale = true;
    };
  }, [src]);
  // The phone's own bar above takes the colour at the top of this backdrop while it shows.
  useEffect(() => setThemeColor(washColor(wash)), [wash]);
  useEffect(() => resetThemeColor, []);
  return <Blur src={src} close tint={washTint(wash)} />;
}

// The artwork of what a room plays: a station's logo, or a glyph for an input. `name` is
// what plays, for the initials of a logo that does not load.
// The glyph for a source that has no picture of its own.
const SOURCE_GLYPH = {
  bluetooth: Icon.bluetooth,
  tv: Icon.tv,
  aux: Icon.volume,
  speaker: Icon.volume,
};

export function PlayArt({
  artwork,
  name,
  look,
}: {
  readonly artwork: Artwork;
  readonly name: string;
  readonly look: ArtLook;
}): ReactElement {
  if (artwork.kind === 'station') return <Art src={artwork.src} name={name} look={look} />;
  const Glyph = SOURCE_GLYPH[artwork.kind];
  return (
    <Square look={look} empty>
      <Glyph width="46%" height="46%" style={{ display: 'block', color: color.ink2 }} />
    </Square>
  );
}

export { artLook, type ArtLook } from './looks';
