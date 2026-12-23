// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { Image } from 'expo-image';
import { useEffect, useState, type ReactElement } from 'react';
import { StyleSheet, View } from 'react-native';
import { pictureAddress } from '../native/pictureAddress';
import { encodePng, toBase64 } from '../native/png';
import { fitInto, gaussian } from './blur';
import { readPixels } from './pixels';
import type { PictureProps } from './pictureProps';

// The app's Picture (Picture.tsx): expo-image draws SVG logos too and keeps what it loaded.
// A blurred one is worked out on its pixels, as the web's filter blurs it.
// The picture fills a frame that takes the place's style (its size, a logo's plate).
const s = StyleSheet.create({
  fill: { flex: 1 },
});

// A blurred picture is worked out this many pixels wide and scaled up to its frame: a
// blur keeps no detail a bigger one would show.
const BLUR_WIDTH = 64;

// What has been drawn before is in expo-image's cache: it shows at once, as a cached picture
// on the web does, instead of fading in from nothing on every page it is on.
const seen = new Set<string>();
const FADE_MS = 150;

// Blurred pictures already worked out, by picture, fit and blur, with the box each was
// worked out for: a backdrop that comes back (the player sliding in again, a speaker switched
// back) is there at once instead of grey until it is worked out again.
interface Kept {
  readonly png: string;
  readonly w: number;
  readonly h: number;
}
const blurred = new Map<string, Kept>();
const KEEP = 24;

function keep(key: string, kept: Kept): void {
  blurred.delete(key);
  blurred.set(key, kept);
  const oldest = blurred.keys().next();
  if (blurred.size > KEEP && oldest.done !== true) blurred.delete(oldest.value);
}

// The picture blurred as the web's filter blurs it (blur.ts), as a PNG to draw, and whether
// it was just worked out (and so fades in). Until the next is ready the last one stays: a
// new picture fades over the old instead of over grey. null when there is none yet.
function useBlurred(uri: string, fit: PictureProps['fit'], blur: number, box: Box | null) {
  const key = `${fit}|${blur}|${uri}`;
  const [shown, setShown] = useState<{ png: string; fresh: boolean } | null>(() => {
    const kept = blurred.get(key);
    return kept ? { png: kept.png, fresh: false } : null;
  });
  const w = box ? BLUR_WIDTH : 0;
  const h = box ? Math.max(1, Math.round((BLUR_WIDTH * box.h) / box.w)) : 0;
  const sigma = box ? (blur * BLUR_WIDTH) / box.w : 0;
  // Another picture: the one worked out before for it shows at once, set while rendering as
  // state that follows a prop is.
  const [shownKey, setShownKey] = useState(key);
  if (shownKey !== key) {
    setShownKey(key);
    const kept = blurred.get(key);
    if (kept && kept.png !== shown?.png) setShown({ png: kept.png, fresh: false });
  }
  useEffect(() => {
    const kept = blurred.get(key);
    if (w === 0 || (kept?.w === w && kept.h === h)) return undefined;
    let stale = false;
    void readPixels(uri).then((pixels) => {
      if (stale || !pixels) return;
      const fitted = fitInto(pixels, w, h, fit === 'cover' ? 'cover' : 'fill');
      const png = `data:image/png;base64,${toBase64(encodePng(gaussian(fitted, sigma)))}`;
      keep(key, { png, w, h });
      setShown({ png, fresh: !kept });
    });
    return () => {
      stale = true;
    };
  }, [key, uri, fit, w, h, sigma]);
  return shown;
}

interface Box {
  w: number;
  h: number;
}

function Blurred({ uri, fit, style, blur }: PictureProps & { readonly blur: number }) {
  const [box, setBox] = useState<Box | null>(null);
  const shown = useBlurred(uri, fit, blur, box);
  return (
    <View
      style={style}
      onLayout={(e) => setBox({ w: e.nativeEvent.layout.width, h: e.nativeEvent.layout.height })}
    >
      {shown && (
        <Image
          source={{ uri: shown.png }}
          contentFit="fill"
          transition={shown.fresh ? FADE_MS : 0}
          style={s.fill}
        />
      )}
    </View>
  );
}

// How long a picture fades in, settled once per picture: its own load marks it as seen, and
// Android left a picture invisible whose fade changed while it ran.
function useFade(uri: string): number {
  const fadeOf = () => ({ uri, ms: seen.has(uri) ? 0 : FADE_MS });
  const [fade, setFade] = useState(fadeOf);
  if (fade.uri !== uri) setFade(fadeOf);
  return fade.ms;
}

export function Picture(props: PictureProps): ReactElement {
  const { uri, fit, style, blur, onSize, onError } = props;
  const source = { uri: pictureAddress(uri) };
  const fade = useFade(source.uri);
  if (blur !== undefined) return <Blurred {...props} uri={source.uri} blur={blur} />;
  return (
    <View style={style}>
      <Image
        source={source}
        contentFit={fit}
        cachePolicy="memory-disk"
        transition={fade}
        style={s.fill}
        onLoad={(e) => {
          seen.add(source.uri);
          onSize?.(e.source.width, e.source.height);
        }}
        onError={onError}
      />
    </View>
  );
}
