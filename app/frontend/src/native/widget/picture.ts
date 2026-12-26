// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { ImageManipulator, SaveFormat } from 'expo-image-manipulator';
import { Platform } from 'react-native';
import { pictureAddress } from '../pictureAddress';

// Three pixels to a point (iOS) or dp (Android) on the largest cover a widget has. A widget
// gets its pictures as text and has little memory, so they are made small here; a podcast's
// cover comes thousands of pixels wide.
const SIDE = Platform.OS === 'ios' ? 120 : 168;

// One picture as data; null for one that does not come or that the phone cannot read, such
// as a drawing (SVG). It is read at the widget's size: a full cover would take tens of MB.
export async function loadPicture(url: string): Promise<string | null> {
  const context = ImageManipulator.manipulate(pictureAddress(url), { maxWidth: SIDE });
  try {
    const image = await context.resize({ width: SIDE }).renderAsync();
    try {
      const { base64 } = await image.saveAsync({ format: SaveFormat.PNG, base64: true });
      return base64 === undefined ? null : `data:image/png;base64,${base64}`;
    } finally {
      image.release();
    }
  } catch {
    return null;
  } finally {
    context.release();
  }
}
