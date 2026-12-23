// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { ImageManipulator, SaveFormat } from 'expo-image-manipulator';
import { pictureAddress } from '../pictureAddress';

// Three pixels to a point on the largest cover a widget has. iOS gives a widget little memory
// and hands it its pictures as text, so they are made small here.
const SIDE = 120;

// One picture as data; null for one that does not come or is a drawing (SVG).
export async function loadPicture(url: string): Promise<string | null> {
  const context = ImageManipulator.manipulate(pictureAddress(url));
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
