// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import type { ReactElement } from 'react';
import { Image } from 'react-native';
import { absolute } from '../lib/origin';
import { imageSize } from './imageSize';
import type { PictureProps } from './pictureProps';

// A picture from the speaker or the web: a station's logo, a cover. On the web an <img>
// (React Native's Image); in the app expo-image (Picture.native.tsx), which also draws SVG
// and keeps what it loaded.
export function Picture({ uri, fit, style, onSize, onError }: PictureProps): ReactElement {
  return (
    <Image
      source={{ uri: absolute(uri) }}
      alt=""
      resizeMode={fit}
      style={style}
      onLoad={(e) => {
        const { width, height } = imageSize(e);
        onSize?.(width, height);
      }}
      onError={onError}
    />
  );
}
