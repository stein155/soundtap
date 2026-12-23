// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

// The app's side of artColor.ts: the same 16 by 16 pixels the web draws on its canvas, from
// the picture made small (ui/pixels.native.tsx), and the same main colour of them.
import { pictureAddress } from '../native/pictureAddress';
import { fitInto } from '../ui/blur';
import { readPixels } from '../ui/pixels';
import { mainColor, type RGB } from './mainColor';

export { mainColor, type RGB } from './mainColor';

const SIZE = 16;

export async function artColor(src: string): Promise<RGB | null> {
  const pixels = await readPixels(pictureAddress(src));
  return pixels ? mainColor(fitInto(pixels, SIZE, SIZE, 'fill').rgba) : null;
}
