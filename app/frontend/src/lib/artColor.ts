// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

// The main colour of a picture, for the wash over the blurred artwork on the now-playing
// screen, as Stockholm has. Null when the picture may not be read: a server that sends no
// CORS header taints the canvas.
import { mainColor, type RGB } from './mainColor';

export { mainColor, type RGB } from './mainColor';

const SIZE = 16;

export async function artColor(src: string): Promise<RGB | null> {
  return new Promise((resolve) => {
    const img = new Image();
    img.crossOrigin = 'anonymous';
    img.onerror = () => resolve(null);
    img.onload = () => {
      try {
        const canvas = document.createElement('canvas');
        canvas.width = SIZE;
        canvas.height = SIZE;
        const ctx = canvas.getContext('2d');
        ctx?.drawImage(img, 0, 0, SIZE, SIZE);
        resolve(ctx ? mainColor(ctx.getImageData(0, 0, SIZE, SIZE).data) : null);
      } catch {
        resolve(null);
      }
    };
    img.src = src;
  });
}
