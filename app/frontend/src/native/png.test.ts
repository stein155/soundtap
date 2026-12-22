// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { describe, expect, it } from 'vitest';
import { decodePng, encodePng, fromBase64, toBase64 } from './png';

describe('png', () => {
  it('reads back the pixels it wrote', () => {
    const rgba = Uint8Array.from({ length: 2 * 3 * 4 }, (_, i) => (i * 37) % 256);
    const pixels = { width: 2, height: 3, rgba };
    expect(decodePng(fromBase64(toBase64(encodePng(pixels))))).toEqual(pixels);
  });

  it('reads nothing that is not a PNG', () => {
    expect(decodePng(new Uint8Array([1, 2, 3]))).toBeNull();
  });
});
