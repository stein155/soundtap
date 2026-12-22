// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

// The size of an image that loaded, from React Native's onLoad. react-native-web passes the
// browser's load event, whose target is the image. The app's Picture.native.tsx needs none.
export interface LoadedImage {
  readonly nativeEvent: { readonly target?: { naturalWidth: number; naturalHeight: number } };
}

export function imageSize(e: LoadedImage): { width: number; height: number } {
  const image = e.nativeEvent.target;
  return { width: image?.naturalWidth ?? 0, height: image?.naturalHeight ?? 0 };
}
