// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

// The app's side of imageSize.ts: React Native reports the size it decoded.
import type { ImageLoadEvent } from 'react-native';

export type LoadedImage = ImageLoadEvent;

export function imageSize(e: LoadedImage): { width: number; height: number } {
  return { width: e.nativeEvent.source.width, height: e.nativeEvent.source.height };
}
