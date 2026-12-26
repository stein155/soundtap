// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { beforeEach, expect, it, vi } from 'vitest';
import { encodePng, toBase64 } from '../native/png';

// The app reads a photo's pixels through expo-image-manipulator; here that answers with a
// one-pixel picture, or fails while `down` (the speaker restarting, the phone off its Wi-Fi).
const native = vi.hoisted(() => ({ down: false, reads: [] as string[] }));
vi.mock('expo-image-manipulator', () => ({
  SaveFormat: { PNG: 'png' },
  ImageManipulator: {
    manipulate: (uri: string) => {
      native.reads.push(uri);
      return {
        resize: () => ({
          renderAsync: async () => {
            if (native.down) throw new Error('unreachable');
            return {
              saveAsync: async () => ({
                base64: toBase64(
                  encodePng({ width: 1, height: 1, rgba: new Uint8Array([10, 20, 30, 255]) })
                ),
              }),
              release: () => undefined,
            };
          },
          release: () => undefined,
        }),
      };
    },
  },
}));
vi.mock('react-native-svg', () => ({ default: () => null, parse: () => null }));
// The SVG route fetches the picture itself: down too.
vi.stubGlobal('fetch', async () => Promise.reject(new Error('unreachable')));

const { readPixels } = await import('./pixels.native');

beforeEach(() => {
  native.down = false;
  native.reads = [];
});

it('reads a picture again that could not be read before', async () => {
  native.down = true;
  expect(await readPixels('http://192.168.1.20/api/logo?u=a')).toBeNull();
  native.down = false;
  expect(await readPixels('http://192.168.1.20/api/logo?u=a')).not.toBeNull();
});

it('keeps the pictures read last, not every picture since the app started', async () => {
  // A day of music in an app left open: a cover for every track.
  for (let i = 0; i < 500; i++) {
    // eslint-disable-next-line no-await-in-loop -- one track after another
    await readPixels(`https://covers.example.com/${i}.jpg`);
  }
  native.reads = [];
  await readPixels('https://covers.example.com/499.jpg');
  expect(native.reads).toEqual([]);
  await readPixels('https://covers.example.com/0.jpg');
  expect(native.reads).toEqual(['https://covers.example.com/0.jpg']);
});
